package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/jpeg"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	proctorStaleAfter           = 45 * time.Second
	proctorVideoMediaStaleAfter = 35 * time.Second
	proctorMinIntervalSec       = 5
	proctorMaxIntervalSec       = 300
	proctorMaxImageBytes        = 2 << 20
	proctorMaxDimension         = 1920
	proctorJPEGQuality          = 55
	proctorRetentionMinDays     = 1
	proctorRetentionMaxDays     = 365
	proctorRetentionKey         = "proctor_retention_days"
)

func (s *Server) proctorRoot() string {
	if s.cfg != nil && strings.TrimSpace(s.cfg.ProctoringDir) != "" {
		return s.cfg.ProctoringDir
	}
	return "data/proctoring"
}

func (s *Server) proctorRetentionDefault() int {
	if s.cfg != nil && s.cfg.ProctoringRetentionDays > 0 {
		return s.cfg.ProctoringRetentionDays
	}
	return 3
}

func (s *Server) proctorRetentionDays() int {
	if d := s.proctorRetention.Load(); d > 0 {
		return int(d)
	}
	return s.proctorRetentionDefault()
}

func (s *Server) proctorRetentionState() map[string]any {
	return map[string]any{
		"days":        s.proctorRetentionDays(),
		"defaultDays": s.proctorRetentionDefault(),
		"saved":       s.proctorRetention.Load() > 0,
		"minDays":     proctorRetentionMinDays,
		"maxDays":     proctorRetentionMaxDays,
	}
}

func (s *Server) loadProctorRetention(ctx context.Context) error {
	var raw []byte
	err := s.db.QueryRow(ctx, "SELECT value FROM settings WHERE key = $1", proctorRetentionKey).Scan(&raw)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		s.proctorRetention.Store(0)
		return nil
	case err != nil:
		return err
	}
	var days int
	if err := json.Unmarshal(raw, &days); err != nil || days < proctorRetentionMinDays || days > proctorRetentionMaxDays {
		slog.Warn("ignoring saved proctor retention", "value", string(raw), "err", err)
		s.proctorRetention.Store(0)
		return nil
	}
	s.proctorRetention.Store(int64(days))
	return nil
}

func (s *Server) ensureProctorDir() error {
	return os.MkdirAll(s.proctorRoot(), 0o700)
}

func (s *Server) proctorContestDir(contestID int64) string {
	return filepath.Join(s.proctorRoot(), strconv.FormatInt(contestID, 10))
}

// proctorFullPath maps a path stored in the database to a file under the
// proctoring directory, refusing anything that would escape it.
func (s *Server) proctorFullPath(rel string) (string, bool) {
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", false
	}
	return filepath.Join(s.proctorRoot(), filepath.FromSlash(clean)), true
}

func (s *Server) removeProctorContestFiles(contestID int64) error {
	err := os.RemoveAll(s.proctorContestDir(contestID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Server) clearAllProctorFiles() error {
	root := filepath.Clean(s.proctorRoot())
	if root == "." || root == string(filepath.Separator) {
		return errors.New("unsafe proctoring root")
	}
	// The proctoring root can be a Docker volume mount point itself: it cannot
	// be removed, so clear its entries and keep the mount point in place.
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return os.MkdirAll(root, 0o700)
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) purgeProctorContest(ctx context.Context, contestID int64) error {
	// Remove files first: if that fails, the database rows stay so the next
	// cleanup pass retries instead of losing track of orphaned snapshots.
	if err := s.removeProctorContestFiles(contestID); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, "DELETE FROM proctor_sessions WHERE contest_id = $1", contestID)
	return err
}

// purgeExpiredProctoring deletes snapshots, events and sessions of contests
// that ended more than ProctoringRetentionDays ago.
func (s *Server) purgeExpiredProctoring(ctx context.Context) error {
	rows, err := s.db.Query(ctx,
		`SELECT c.id FROM contests c
		 WHERE c.ends_at < now() - ($1 * interval '1 day')
		   AND EXISTS (SELECT 1 FROM proctor_sessions ps WHERE ps.contest_id = c.id)`,
		s.proctorRetentionDays())
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.purgeProctorContest(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// sweepStaleProctorSessions closes sessions whose heartbeat stopped. A
// session that went silent during a running contest becomes an organizer
// alert; after the contest it is closed quietly.
func (s *Server) sweepStaleProctorSessions(ctx context.Context) error {
	_, err := s.db.Exec(ctx,
		`WITH stale AS (
		   UPDATE proctor_sessions ps
		   SET ended_at = now(),
		       pending_chunks = 0,
		       stop_count = ps.stop_count + CASE WHEN c.starts_at <= now() AND c.ends_at >= now() THEN 1 ELSE 0 END
		   FROM contests c
		   WHERE c.id = ps.contest_id AND ps.ended_at IS NULL
		     AND ps.last_seen_at < now() - ($1 * interval '1 second')
		   RETURNING ps.id, ps.contest_id, ps.user_id
		 )
		 INSERT INTO proctor_events (session_id, contest_id, user_id, kind, detail)
		 SELECT st.id, st.contest_id, st.user_id,
		        CASE WHEN c.starts_at <= now() AND c.ends_at >= now() THEN 'screen_stopped' ELSE 'session_ended' END,
		        CASE WHEN c.starts_at <= now() AND c.ends_at >= now() THEN 'heartbeat_lost' ELSE 'contest_finished' END
		 FROM stale st JOIN contests c ON c.id = st.contest_id`,
		int(proctorStaleAfter.Seconds()))
	return err
}

func (s *Server) hasFreshProctorSession(ctx context.Context, contestID, userID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx,
		`SELECT EXISTS (
		   SELECT 1 FROM proctor_sessions ps JOIN contests c ON c.id = ps.contest_id
		   WHERE ps.contest_id = $1 AND ps.user_id = $2 AND ps.ended_at IS NULL
		     AND ps.last_seen_at > now() - ($3 * interval '1 second')
		     AND ps.media_at IS NOT NULL
		     AND ps.media_at > now() - CASE
		           WHEN c.proctoring_mode IN ('video', 'live') THEN ($4 * interval '1 second')
		           ELSE GREATEST($3, 2 * c.proctoring_interval_sec + 10) * interval '1 second'
		         END)`,
		contestID, userID, int(proctorStaleAfter.Seconds()), int(proctorVideoMediaStaleAfter.Seconds())).Scan(&ok)
	return ok, err
}

type proctorContest struct {
	ID          int64
	Title       string
	Published   bool
	StartsAt    time.Time
	EndsAt      time.Time
	Enabled     bool
	Mode        string
	IntervalSec int
	Quality     string
}

func (s *Server) loadProctorContest(ctx context.Context, id int64) (*proctorContest, error) {
	c := &proctorContest{}
	err := s.db.QueryRow(ctx,
		`SELECT id, title, is_published, starts_at, ends_at, proctoring_enabled, proctoring_mode, proctoring_interval_sec, proctoring_quality
		 FROM contests WHERE id = $1`, id).
		Scan(&c.ID, &c.Title, &c.Published, &c.StartsAt, &c.EndsAt, &c.Enabled, &c.Mode, &c.IntervalSec, &c.Quality)
	return c, err
}

func (s *Server) proctorContestForUser(w http.ResponseWriter, r *http.Request, u *User) (*proctorContest, bool) {
	c, err := s.loadProctorContest(r.Context(), pathID(r, "id"))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !c.Published) {
		fail(w, http.StatusNotFound, "not_found")
		return nil, false
	}
	if err != nil {
		internal(w, r, err)
		return nil, false
	}
	if !c.Enabled {
		fail(w, http.StatusConflict, "proctoring_disabled")
		return nil, false
	}
	return c, true
}

func requireProctorRunning(w http.ResponseWriter, c *proctorContest) bool {
	now := time.Now()
	if now.Before(c.StartsAt) {
		fail(w, http.StatusForbidden, "contest_not_started")
		return false
	}
	if now.After(c.EndsAt) {
		fail(w, http.StatusForbidden, "contest_finished")
		return false
	}
	return true
}

func (s *Server) handleProctorStart(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != RoleParticipant {
		fail(w, http.StatusForbidden, "participants_only")
		return
	}
	var q struct {
		Consent bool `json:"consent"`
	}
	if !decodeLimit(w, r, &q, 1024) {
		return
	}
	if !q.Consent {
		fail(w, http.StatusBadRequest, "proctoring_consent_required")
		return
	}
	c, ok := s.proctorContestForUser(w, r, u)
	if !ok || !requireProctorRunning(w, c) {
		return
	}
	finished, err := s.participationFinished(r.Context(), c.ID, u.ID)
	if err != nil {
		internal(w, r, err)
		return
	}
	if finished {
		fail(w, http.StatusForbidden, "participation_finished")
		return
	}
	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)

	var id int64
	var stopCount int
	for attempt := 0; attempt < 2; attempt++ {
		var endedAt *time.Time
		var stale bool
		err = tx.QueryRow(ctx,
			`SELECT id, ended_at, stop_count, last_seen_at < now() - ($3 * interval '1 second')
			 FROM proctor_sessions WHERE contest_id = $1 AND user_id = $2 FOR UPDATE`,
			c.ID, u.ID, int(proctorStaleAfter.Seconds())).Scan(&id, &endedAt, &stopCount, &stale)
		if errors.Is(err, pgx.ErrNoRows) {
			// ON CONFLICT DO NOTHING makes two simultaneous start requests
			// (for example a heartbeat and a snapshot both recovering the
			// session) share one session instead of failing on the unique key.
			err = tx.QueryRow(ctx,
				`INSERT INTO proctor_sessions (contest_id, user_id) VALUES ($1, $2)
				 ON CONFLICT (contest_id, user_id) DO NOTHING RETURNING id`,
				c.ID, u.ID).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				// The other transaction inserted the session first: read it now.
				continue
			}
			if err == nil {
				_, err = tx.Exec(ctx,
					"INSERT INTO proctor_events (session_id, contest_id, user_id, kind) VALUES ($1, $2, $3, 'screen_started')",
					id, c.ID, u.ID)
			}
			stopCount = 0
			break
		}
		if err != nil {
			break
		}
		switch {
		case endedAt == nil && stale:
			// The previous capture went silent without a stop request. Record it
			// as a stop before reviving the session so an organizer still sees it.
			// Media verification starts over: the new session must prove capture again.
			if _, err = tx.Exec(ctx,
				"UPDATE proctor_sessions SET stop_count = stop_count + 1, last_seen_at = now(), media_at = NULL WHERE id = $1", id); err == nil {
				if _, err = tx.Exec(ctx,
					"INSERT INTO proctor_events (session_id, contest_id, user_id, kind, detail) VALUES ($1, $2, $3, 'screen_stopped', 'heartbeat_lost')",
					id, c.ID, u.ID); err == nil {
					_, err = tx.Exec(ctx,
						"INSERT INTO proctor_events (session_id, contest_id, user_id, kind) VALUES ($1, $2, $3, 'screen_resumed')",
						id, c.ID, u.ID)
				}
			}
			stopCount++
		case endedAt == nil:
			// A fresh consent/start never keeps an old verification: tasks stay
			// locked until media arrives for this capture session.
			_, err = tx.Exec(ctx, "UPDATE proctor_sessions SET last_seen_at = now(), media_at = NULL WHERE id = $1", id)
		default:
			if _, err = tx.Exec(ctx, "UPDATE proctor_sessions SET ended_at = NULL, last_seen_at = now(), media_at = NULL WHERE id = $1", id); err == nil {
				_, err = tx.Exec(ctx,
					"INSERT INTO proctor_events (session_id, contest_id, user_id, kind) VALUES ($1, $2, $3, 'screen_resumed')",
					id, c.ID, u.ID)
			}
		}
		break
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	out := map[string]any{
		"sessionId": id, "active": true, "mode": c.Mode, "intervalSec": c.IntervalSec, "stopCount": stopCount,
		"staleAfterSec": int(proctorStaleAfter.Seconds()), "now": time.Now(),
	}
	if c.Mode == "video" || c.Mode == "live" {
		out["video"] = s.proctorVideoPresetFor(c.Quality)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleProctorStop(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != RoleParticipant {
		fail(w, http.StatusForbidden, "participants_only")
		return
	}
	var q struct {
		Reason string `json:"reason"`
	}
	if !decodeLimit(w, r, &q, 1024) {
		return
	}
	reason := strings.TrimSpace(q.Reason)
	switch reason {
	case "screen_stopped", "page_left", "wrong_surface", "contest_finished":
	default:
		reason = "screen_stopped"
	}
	c, err := s.loadProctorContest(r.Context(), pathID(r, "id"))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !c.Published) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	// Whether the stop is an alert is decided by the server clock, not by the
	// reason sent by the client: a participant cannot hide a stop during the
	// contest by claiming it ended.
	now := time.Now()
	notify := c.Enabled && !now.Before(c.StartsAt) && !now.After(c.EndsAt)
	if notify && reason == "contest_finished" {
		reason = "screen_stopped"
	}
	increment := 0
	kind := "session_ended"
	if notify {
		increment = 1
		kind = "screen_stopped"
	}
	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)

	var id int64
	err = tx.QueryRow(ctx,
		`UPDATE proctor_sessions SET ended_at = now(), last_seen_at = now(), stop_count = stop_count + $3
		 WHERE contest_id = $1 AND user_id = $2 AND ended_at IS NULL RETURNING id`,
		c.ID, u.ID, increment).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "active": false, "now": time.Now()})
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx,
		"INSERT INTO proctor_events (session_id, contest_id, user_id, kind, detail) VALUES ($1, $2, $3, $4, $5)",
		id, c.ID, u.ID, kind, reason); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "active": false, "sessionId": id, "now": time.Now()})
}

func (s *Server) handleProctorHeartbeat(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != RoleParticipant {
		fail(w, http.StatusForbidden, "participants_only")
		return
	}
	var q struct {
		PendingChunks int `json:"pendingChunks"`
	}
	if !decodeLimit(w, r, &q, 1024) {
		return
	}
	if q.PendingChunks < 0 {
		q.PendingChunks = 0
	}
	if q.PendingChunks > 100000 {
		q.PendingChunks = 100000
	}
	c, ok := s.proctorContestForUser(w, r, u)
	if !ok || !requireProctorRunning(w, c) {
		return
	}
	if !s.limiter.allow("proctor-hb:"+itoa(u.ID), 2*time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	tag, err := s.db.Exec(r.Context(),
		`UPDATE proctor_sessions SET last_seen_at = now(), pending_chunks = $3
		 WHERE contest_id = $1 AND user_id = $2 AND ended_at IS NULL`, c.ID, u.ID, q.PendingChunks)
	if err != nil {
		internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		fail(w, http.StatusConflict, "proctor_inactive")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "active": true, "now": time.Now()})
}

// decodeProctorSnapshot validates a JPEG data URL and re-encodes the image:
// this proves it is a real image, strips metadata and bounds its size.
func decodeProctorSnapshot(v string) (out []byte, width, height int, ok bool) {
	const prefix = "data:image/jpeg;base64,"
	if !strings.HasPrefix(v, prefix) {
		return nil, 0, 0, false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(v, prefix))
	if err != nil || len(raw) == 0 || len(raw) > proctorMaxImageBytes {
		return nil, 0, 0, false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 16 || cfg.Height < 16 || cfg.Width > proctorMaxDimension || cfg.Height > proctorMaxDimension {
		return nil, 0, 0, false
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, false
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: proctorJPEGQuality}); err != nil {
		return nil, 0, 0, false
	}
	if buf.Len() == 0 || buf.Len() > proctorMaxImageBytes {
		return nil, 0, 0, false
	}
	return buf.Bytes(), cfg.Width, cfg.Height, true
}

func (s *Server) handleProctorSnapshot(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != RoleParticipant {
		fail(w, http.StatusForbidden, "participants_only")
		return
	}
	var q struct {
		Image string `json:"image"`
	}
	if !decodeLimit(w, r, &q, 4<<20) {
		return
	}
	c, ok := s.proctorContestForUser(w, r, u)
	if !ok || !requireProctorRunning(w, c) {
		return
	}
	if c.Mode != "snapshots" {
		fail(w, http.StatusConflict, "proctoring_snapshots_disabled")
		return
	}
	if !s.limiter.allow("proctor-snap:"+itoa(u.ID), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	img, width, height, ok := decodeProctorSnapshot(q.Image)
	if !ok {
		fail(w, http.StatusBadRequest, "invalid_proctoring_image")
		return
	}
	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)

	var sessionID int64
	err = tx.QueryRow(ctx,
		`SELECT id FROM proctor_sessions
		 WHERE contest_id = $1 AND user_id = $2 AND ended_at IS NULL FOR UPDATE`,
		c.ID, u.ID).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusConflict, "proctor_inactive")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}

	sum := sha256.Sum256(img)
	var lastID int64
	var lastHash []byte
	var oldEnough bool
	err = tx.QueryRow(ctx,
		`SELECT id, sha256, created_at < now() - ($2::double precision * interval '1 second')
		 FROM proctor_snapshots WHERE session_id = $1 ORDER BY id DESC LIMIT 1`,
		sessionID, float64(c.IntervalSec)*0.5).Scan(&lastID, &lastHash, &oldEnough)
	if err == nil && !oldEnough {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if err == nil && bytes.Equal(lastHash, sum[:]) {
		if _, err := tx.Exec(ctx, "UPDATE proctor_sessions SET last_seen_at = now(), media_at = now() WHERE id = $1", sessionID); err != nil {
			internal(w, r, err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			internal(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": lastID, "duplicate": true, "now": time.Now()})
		return
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		internal(w, r, err)
		return
	}

	var snapshotID int64
	err = tx.QueryRow(ctx,
		`INSERT INTO proctor_snapshots (session_id, contest_id, user_id, width, height, bytes, sha256, path)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, '') RETURNING id`,
		sessionID, c.ID, u.ID, width, height, len(img), sum[:]).Scan(&snapshotID)
	if err != nil {
		internal(w, r, err)
		return
	}
	rel := path.Join(strconv.FormatInt(c.ID, 10), strconv.FormatInt(u.ID, 10),
		strconv.FormatInt(sessionID, 10), strconv.FormatInt(snapshotID, 10)+".jpg")
	full, ok := s.proctorFullPath(rel)
	if !ok {
		internal(w, r, errors.New("invalid proctoring snapshot path"))
		return
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		internal(w, r, err)
		return
	}
	if err := os.WriteFile(full, img, 0o600); err != nil {
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx, "UPDATE proctor_snapshots SET path = $2 WHERE id = $1", snapshotID, rel); err != nil {
		_ = os.Remove(full)
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx, "UPDATE proctor_sessions SET last_seen_at = now(), media_at = now() WHERE id = $1", sessionID); err != nil {
		_ = os.Remove(full)
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		_ = os.Remove(full)
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": snapshotID, "duplicate": false, "now": time.Now()})
}

// --- staff views ---

type proctorSessionDTO struct {
	ID             int64      `json:"id"`
	ContestID      int64      `json:"contestId,omitempty"`
	UserID         int64      `json:"userId"`
	UserName       string     `json:"userName"`
	Group          string     `json:"group"`
	StartedAt      time.Time  `json:"startedAt"`
	LastSeenAt     time.Time  `json:"lastSeenAt"`
	EndedAt        *time.Time `json:"endedAt"`
	StopCount      int        `json:"stopCount"`
	Status         string     `json:"status"` // active | stopped | offline
	Online         bool       `json:"online"`
	SnapshotCount  int        `json:"snapshotCount"`
	SnapshotBytes  int64      `json:"snapshotBytes"`
	VideoCount     int        `json:"videoCount"`
	VideoBytes     int64      `json:"videoBytes"`
	LastSnapshotID *int64     `json:"lastSnapshotId,omitempty"`
	LastSnapshotAt *time.Time `json:"lastSnapshotAt"`
	ThumbnailURL   string     `json:"thumbnailUrl,omitempty"`
	UnackAlerts    int        `json:"unackAlerts"`
	Flags          []string   `json:"flags"`
}

func finalizeProctorSession(s *proctorSessionDTO, now time.Time) {
	s.Online = s.EndedAt == nil && !s.LastSeenAt.IsZero() && now.Sub(s.LastSeenAt) <= proctorStaleAfter
	switch {
	case s.EndedAt != nil:
		s.Status = "stopped"
	case s.Online:
		s.Status = "active"
	default:
		s.Status = "offline"
	}
	s.Flags = []string{}
	if s.StopCount > 0 {
		s.Flags = append(s.Flags, "screen_stopped")
	}
}

func (s *Server) handleProctorOverview(w http.ResponseWriter, r *http.Request, _ *User) {
	ctx := r.Context()
	id := pathID(r, "id")
	c, err := s.loadProctorContest(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	rows, err := s.db.Query(ctx,
		`SELECT ps.id, ps.contest_id, ps.user_id, trim(u.last_name || ' ' || u.first_name || ' ' || u.middle_name), u.study_group,
		        ps.started_at, ps.last_seen_at, ps.ended_at, ps.stop_count,
		        (SELECT count(*) FROM proctor_snapshots sn WHERE sn.session_id = ps.id),
		        COALESCE((SELECT sum(sn.bytes) FROM proctor_snapshots sn WHERE sn.session_id = ps.id), 0),
		        CASE WHEN EXISTS (SELECT 1 FROM proctor_videos v WHERE v.session_id = ps.id AND v.bytes > 0) THEN 1 ELSE 0 END,
		        COALESCE((SELECT sum(v.bytes) FROM proctor_videos v WHERE v.session_id = ps.id AND v.bytes > 0), 0),
		        (SELECT sn.id FROM proctor_snapshots sn WHERE sn.session_id = ps.id ORDER BY sn.id DESC LIMIT 1),
		        (SELECT sn.created_at FROM proctor_snapshots sn WHERE sn.session_id = ps.id ORDER BY sn.id DESC LIMIT 1),
		        (SELECT count(*) FROM proctor_events e WHERE e.session_id = ps.id AND e.kind = 'screen_stopped' AND e.acknowledged_at IS NULL)
		 FROM proctor_sessions ps JOIN users u ON u.id = ps.user_id
		 WHERE ps.contest_id = $1 ORDER BY ps.started_at DESC, ps.id DESC`, id)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	now := time.Now()
	list := []proctorSessionDTO{}
	unackAlerts := 0
	totalSnapshots := 0
	totalSnapshotBytes := int64(0)
	totalVideos := 0
	totalVideoBytes := int64(0)
	for rows.Next() {
		var row proctorSessionDTO
		if err := rows.Scan(&row.ID, &row.ContestID, &row.UserID, &row.UserName, &row.Group,
			&row.StartedAt, &row.LastSeenAt, &row.EndedAt, &row.StopCount,
			&row.SnapshotCount, &row.SnapshotBytes, &row.VideoCount, &row.VideoBytes,
			&row.LastSnapshotID, &row.LastSnapshotAt, &row.UnackAlerts); err != nil {
			internal(w, r, err)
			return
		}
		finalizeProctorSession(&row, now)
		unackAlerts += row.UnackAlerts
		totalSnapshots += row.SnapshotCount
		totalSnapshotBytes += row.SnapshotBytes
		totalVideos += row.VideoCount
		totalVideoBytes += row.VideoBytes
		list = append(list, row)
	}
	if err := rows.Err(); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"contest": map[string]any{
			"id": id, "title": c.Title, "proctoringEnabled": c.Enabled,
			"proctoringMode": c.Mode, "proctoringIntervalSec": c.IntervalSec,
			"proctoringQuality": c.Quality,
		},
		"sessions": list, "unackAlerts": unackAlerts, "storage": map[string]any{
			"snapshots": totalSnapshots, "snapshotBytes": totalSnapshotBytes,
			"videos": totalVideos, "videoBytes": totalVideoBytes,
			"bytes": totalSnapshotBytes + totalVideoBytes,
		}, "staleAfterSec": int(proctorStaleAfter.Seconds()), "now": now,
	})
}

type proctorEventDTO struct {
	ID             int64      `json:"id"`
	Kind           string     `json:"kind"`
	Detail         string     `json:"detail,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
}

type proctorSnapshotDTO struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	Bytes     int       `json:"bytes"`
	URL       string    `json:"url"`
}

func (s *Server) handleProctorSession(w http.ResponseWriter, r *http.Request, _ *User) {
	ctx := r.Context()
	contestID, sessionID := pathID(r, "id"), pathID(r, "sessionId")
	var row proctorSessionDTO
	var thumbnailAt *time.Time
	err := s.db.QueryRow(ctx,
		`SELECT ps.id, ps.contest_id, ps.user_id, trim(u.last_name || ' ' || u.first_name || ' ' || u.middle_name), u.study_group,
		        ps.started_at, ps.last_seen_at, ps.ended_at, ps.stop_count,
		        (SELECT count(*) FROM proctor_snapshots sn WHERE sn.session_id = ps.id),
		        COALESCE((SELECT sum(sn.bytes) FROM proctor_snapshots sn WHERE sn.session_id = ps.id), 0),
		        CASE WHEN EXISTS (SELECT 1 FROM proctor_videos v WHERE v.session_id = ps.id AND v.bytes > 0) THEN 1 ELSE 0 END,
		        COALESCE((SELECT sum(v.bytes) FROM proctor_videos v WHERE v.session_id = ps.id AND v.bytes > 0), 0),
		        (SELECT sn.id FROM proctor_snapshots sn WHERE sn.session_id = ps.id ORDER BY sn.id DESC LIMIT 1),
		        (SELECT sn.created_at FROM proctor_snapshots sn WHERE sn.session_id = ps.id ORDER BY sn.id DESC LIMIT 1),
		        ps.thumbnail_at,
		        (SELECT count(*) FROM proctor_events e WHERE e.session_id = ps.id AND e.kind = 'screen_stopped' AND e.acknowledged_at IS NULL)
		 FROM proctor_sessions ps JOIN users u ON u.id = ps.user_id
		 WHERE ps.id = $1 AND ps.contest_id = $2`, sessionID, contestID).
		Scan(&row.ID, &row.ContestID, &row.UserID, &row.UserName, &row.Group,
			&row.StartedAt, &row.LastSeenAt, &row.EndedAt, &row.StopCount,
			&row.SnapshotCount, &row.SnapshotBytes, &row.VideoCount, &row.VideoBytes,
			&row.LastSnapshotID, &row.LastSnapshotAt, &thumbnailAt, &row.UnackAlerts)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	now := time.Now()
	finalizeProctorSession(&row, now)
	if thumbnailAt != nil {
		row.ThumbnailURL = "/api/contests/" + itoa(contestID) + "/proctor/" + itoa(sessionID) +
			"/thumbnail?v=" + strconv.FormatInt(thumbnailAt.UnixNano(), 10)
	}

	events := []proctorEventDTO{}
	evRows, err := s.db.Query(ctx,
		`SELECT id, kind, detail, created_at, acknowledged_at FROM proctor_events
		 WHERE session_id = $1 ORDER BY id DESC LIMIT 500`, sessionID)
	if err != nil {
		internal(w, r, err)
		return
	}
	for evRows.Next() {
		var e proctorEventDTO
		if err := evRows.Scan(&e.ID, &e.Kind, &e.Detail, &e.CreatedAt, &e.AcknowledgedAt); err != nil {
			evRows.Close()
			internal(w, r, err)
			return
		}
		events = append(events, e)
	}
	evRows.Close()
	if err := evRows.Err(); err != nil {
		internal(w, r, err)
		return
	}

	snapshots := []proctorSnapshotDTO{}
	snRows, err := s.db.Query(ctx,
		`SELECT id, created_at, width, height, bytes FROM proctor_snapshots
		 WHERE session_id = $1 ORDER BY id DESC LIMIT 2000`, sessionID)
	if err != nil {
		internal(w, r, err)
		return
	}
	for snRows.Next() {
		var sn proctorSnapshotDTO
		if err := snRows.Scan(&sn.ID, &sn.CreatedAt, &sn.Width, &sn.Height, &sn.Bytes); err != nil {
			snRows.Close()
			internal(w, r, err)
			return
		}
		sn.URL = "/api/proctor/snapshots/" + itoa(sn.ID)
		snapshots = append(snapshots, sn)
	}
	snRows.Close()
	if err := snRows.Err(); err != nil {
		internal(w, r, err)
		return
	}
	videos := []proctorVideoDTO{}
	allVideos := []proctorVideoDTO{}
	vRows, err := s.db.Query(ctx,
		`SELECT id, started_at, ended_at, duration_ms, bytes, width, height, mime, processed, markers
		 FROM proctor_videos WHERE session_id = $1 AND bytes > 0 ORDER BY id`, sessionID)
	if err != nil {
		internal(w, r, err)
		return
	}
	for vRows.Next() {
		var v proctorVideoDTO
		var markersRaw []byte
		if err := vRows.Scan(&v.ID, &v.StartedAt, &v.EndedAt, &v.DurationMs, &v.Bytes, &v.Width, &v.Height, &v.Mime, &v.Processed, &markersRaw); err != nil {
			vRows.Close()
			internal(w, r, err)
			return
		}
		v.Markers = []proctorVideoMarker{}
		if len(markersRaw) > 0 {
			_ = json.Unmarshal(markersRaw, &v.Markers)
		}
		if v.EndedAt == nil {
			// A live recording shows its real elapsed duration until finish.
			if elapsed := now.Sub(v.StartedAt).Milliseconds(); elapsed > v.DurationMs {
				v.DurationMs = elapsed
			}
		}
		v.URL = "/api/proctor/videos/" + itoa(v.ID)
		allVideos = append(allVideos, v)
	}
	vRows.Close()
	if err := vRows.Err(); err != nil {
		internal(w, r, err)
		return
	}
	finished := make([]proctorVideoDTO, 0, len(allVideos))
	active := make([]proctorVideoDTO, 0, len(allVideos))
	for _, v := range allVideos {
		if v.EndedAt != nil {
			finished = append(finished, v)
		} else {
			active = append(active, v)
		}
	}
	switch {
	case len(active) > 0:
		// While a segment is being recorded, show it so the administrator can
		// watch it grow live. Once it finishes, the session returns to one
		// stitched recording of all segments.
		videos = append(videos, active...)
	case len(finished) == 1:
		// One stitched recording represents the whole session.
		videos = append(videos, finished[0])
	case len(finished) > 1:
		if !finished[0].Processed {
			// The segments are being merged right now.
			videos = append(videos, finished[0])
		} else {
			// Merging failed: show every segment so no recording is hidden.
			videos = append(videos, allVideos...)
		}
	default:
		videos = append(videos, active...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": row, "events": events, "snapshots": snapshots, "videos": videos, "now": now})
}

func (s *Server) handleProctorAck(w http.ResponseWriter, r *http.Request, _ *User) {
	tag, err := s.db.Exec(r.Context(),
		`UPDATE proctor_events SET acknowledged_at = now()
		 WHERE contest_id = $1 AND kind = 'screen_stopped' AND acknowledged_at IS NULL`,
		pathID(r, "id"))
	if err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "updated": tag.RowsAffected()})
}

func (s *Server) handleProctorSnapshotImage(w http.ResponseWriter, r *http.Request, _ *User) {
	var rel string
	err := s.db.QueryRow(r.Context(), "SELECT path FROM proctor_snapshots WHERE id = $1", pathID(r, "id")).Scan(&rel)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	full, ok := s.proctorFullPath(rel)
	if !ok {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	img, err := os.ReadFile(full)
	if errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", "inline")
	_, _ = w.Write(img)
}

func (s *Server) handleProctorRetentionSave(w http.ResponseWriter, r *http.Request, u *User) {
	var q struct {
		Days int `json:"days"`
	}
	if !decodeLimit(w, r, &q, 1024) {
		return
	}
	if q.Days < proctorRetentionMinDays || q.Days > proctorRetentionMaxDays {
		fail(w, http.StatusBadRequest, "invalid_proctor_retention")
		return
	}
	body, _ := json.Marshal(q.Days)
	if _, err := s.db.Exec(r.Context(),
		`INSERT INTO settings (key, value, updated_by) VALUES ($1, $2::jsonb, $3)
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now(), updated_by = EXCLUDED.updated_by`,
		proctorRetentionKey, string(body), u.ID); err != nil {
		internal(w, r, err)
		return
	}
	s.proctorRetention.Store(int64(q.Days))
	if err := s.purgeExpiredProctoring(r.Context()); err != nil {
		slog.Warn("proctoring cleanup after retention change failed", "err", err)
	}
	slog.Info("proctor retention changed", "days", q.Days, "by", u.ID)
	writeJSON(w, http.StatusOK, s.proctorRetentionState())
}

func (s *Server) handleProctorRetentionReset(w http.ResponseWriter, r *http.Request, _ *User) {
	if _, err := s.db.Exec(r.Context(), "DELETE FROM settings WHERE key = $1", proctorRetentionKey); err != nil {
		internal(w, r, err)
		return
	}
	s.proctorRetention.Store(0)
	if err := s.purgeExpiredProctoring(r.Context()); err != nil {
		slog.Warn("proctoring cleanup after retention reset failed", "err", err)
	}
	writeJSON(w, http.StatusOK, s.proctorRetentionState())
}

type proctorStorageUserDTO struct {
	UserID    int64  `json:"userId"`
	UserName  string `json:"userName"`
	Group     string `json:"group"`
	Snapshots int    `json:"snapshots"`
	Videos    int    `json:"videos"`
	Bytes     int64  `json:"bytes"`
}

func (s *Server) handleAdminProctorStorage(w http.ResponseWriter, r *http.Request, _ *User) {
	rows, err := s.db.Query(r.Context(),
		`WITH sn AS (
		   SELECT user_id, count(*) AS n, COALESCE(sum(bytes), 0) AS bytes FROM proctor_snapshots GROUP BY user_id
		 ), vd AS (
		   SELECT user_id, count(DISTINCT session_id) AS n, COALESCE(sum(bytes), 0) AS bytes
		   FROM proctor_videos WHERE bytes > 0 GROUP BY user_id
		 )
		 SELECT u.id, trim(u.last_name || ' ' || u.first_name || ' ' || u.middle_name), u.study_group,
		        COALESCE(sn.n, 0), COALESCE(vd.n, 0), COALESCE(sn.bytes, 0) + COALESCE(vd.bytes, 0) AS total_bytes
		 FROM users u
		 LEFT JOIN sn ON sn.user_id = u.id
		 LEFT JOIN vd ON vd.user_id = u.id
		 WHERE COALESCE(sn.n, 0) + COALESCE(vd.n, 0) > 0
		 ORDER BY total_bytes DESC, u.last_name, u.first_name, u.middle_name`)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	users := []proctorStorageUserDTO{}
	totalSnapshots := 0
	totalVideos := 0
	totalBytes := int64(0)
	for rows.Next() {
		var u proctorStorageUserDTO
		if err := rows.Scan(&u.UserID, &u.UserName, &u.Group, &u.Snapshots, &u.Videos, &u.Bytes); err != nil {
			internal(w, r, err)
			return
		}
		totalSnapshots += u.Snapshots
		totalVideos += u.Videos
		totalBytes += u.Bytes
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"snapshots": totalSnapshots, "videos": totalVideos, "bytes": totalBytes, "users": users,
	})
}

func (s *Server) handleAdminProctorClearAll(w http.ResponseWriter, r *http.Request, _ *User) {
	ctx := r.Context()
	s.liveHub().clear()
	var snapshots, videos int
	var snapshotBytes, videoBytes int64
	if err := s.db.QueryRow(ctx, "SELECT count(*), COALESCE(sum(bytes), 0) FROM proctor_snapshots").Scan(&snapshots, &snapshotBytes); err != nil {
		internal(w, r, err)
		return
	}
	if err := s.db.QueryRow(ctx, "SELECT count(*), COALESCE(sum(bytes), 0) FROM proctor_videos").Scan(&videos, &videoBytes); err != nil {
		internal(w, r, err)
		return
	}
	if err := s.clearAllProctorFiles(); err != nil {
		internal(w, r, err)
		return
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM proctor_videos"); err != nil {
		internal(w, r, err)
		return
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM proctor_snapshots"); err != nil {
		internal(w, r, err)
		return
	}
	if _, err := s.db.Exec(ctx, "UPDATE proctor_sessions SET thumbnail = NULL, thumbnail_at = NULL"); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": snapshots + videos, "videos": videos, "bytes": snapshotBytes + videoBytes,
	})
}

func (s *Server) handleAdminProctorClearContest(w http.ResponseWriter, r *http.Request, _ *User) {
	ctx := r.Context()
	s.liveHub().clear()
	id := pathID(r, "id")
	if _, err := s.loadProctorContest(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	} else if err != nil {
		internal(w, r, err)
		return
	}
	var snapshots, videos int
	var snapshotBytes, videoBytes int64
	if err := s.db.QueryRow(ctx,
		"SELECT count(*), COALESCE(sum(bytes), 0) FROM proctor_snapshots WHERE contest_id = $1", id).
		Scan(&snapshots, &snapshotBytes); err != nil {
		internal(w, r, err)
		return
	}
	if err := s.db.QueryRow(ctx,
		"SELECT count(*), COALESCE(sum(bytes), 0) FROM proctor_videos WHERE contest_id = $1", id).
		Scan(&videos, &videoBytes); err != nil {
		internal(w, r, err)
		return
	}
	if err := s.removeProctorContestFiles(id); err != nil {
		internal(w, r, err)
		return
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM proctor_videos WHERE contest_id = $1", id); err != nil {
		internal(w, r, err)
		return
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM proctor_snapshots WHERE contest_id = $1", id); err != nil {
		internal(w, r, err)
		return
	}
	if _, err := s.db.Exec(ctx, "UPDATE proctor_sessions SET thumbnail = NULL, thumbnail_at = NULL WHERE contest_id = $1", id); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": snapshots + videos, "videos": videos, "bytes": snapshotBytes + videoBytes,
	})
}

type proctorAlertDTO struct {
	ID           int64     `json:"id"`
	ContestID    int64     `json:"contestId"`
	ContestTitle string    `json:"contestTitle"`
	UserID       int64     `json:"userId"`
	UserName     string    `json:"userName"`
	Group        string    `json:"group"`
	SessionID    int64     `json:"sessionId"`
	CreatedAt    time.Time `json:"createdAt"`
	Detail       string    `json:"detail,omitempty"`
}

func (s *Server) handleProctorAlerts(w http.ResponseWriter, r *http.Request, _ *User) {
	rows, err := s.db.Query(r.Context(),
		`SELECT e.id, e.contest_id, c.title, e.user_id,
		        trim(u.last_name || ' ' || u.first_name || ' ' || u.middle_name), u.study_group,
		        e.session_id, e.created_at, e.detail
		 FROM proctor_events e
		 JOIN contests c ON c.id = e.contest_id
		 JOIN users u ON u.id = e.user_id
		 WHERE e.kind = 'screen_stopped' AND e.acknowledged_at IS NULL
		 ORDER BY e.created_at DESC, e.id DESC LIMIT 50`)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []proctorAlertDTO{}
	for rows.Next() {
		var a proctorAlertDTO
		if err := rows.Scan(&a.ID, &a.ContestID, &a.ContestTitle, &a.UserID, &a.UserName, &a.Group,
			&a.SessionID, &a.CreatedAt, &a.Detail); err != nil {
			internal(w, r, err)
			return
		}
		list = append(list, a)
	}
	if err := rows.Err(); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
