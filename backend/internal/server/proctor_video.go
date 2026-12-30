package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	defaultProctorVideoQuality = "standard"
	proctorVideoQualityKey     = "proctor_video_quality"
	proctorVideoMaxChunkBytes  = 4 << 20
)

type proctorVideoPreset struct {
	Key     string `json:"key"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	FPS     int    `json:"fps"`
	Bitrate int    `json:"bitrate"`
}

var proctorVideoPresets = []proctorVideoPreset{
	{Key: "low", Width: 640, Height: 360, FPS: 2, Bitrate: 80_000},
	{Key: "standard", Width: 854, Height: 480, FPS: 4, Bitrate: 150_000},
	{Key: "high", Width: 1280, Height: 720, FPS: 6, Bitrate: 300_000},
}

func findProctorVideoPreset(key string) (proctorVideoPreset, bool) {
	for _, p := range proctorVideoPresets {
		if p.Key == key {
			return p, true
		}
	}
	return proctorVideoPreset{}, false
}

func validProctorVideoPreset(key string) bool {
	_, ok := findProctorVideoPreset(key)
	return ok
}

func (s *Server) currentProctorVideoPreset() proctorVideoPreset {
	key, _ := s.proctorVideoQuality.Load().(string)
	if p, ok := findProctorVideoPreset(key); ok {
		return p
	}
	p, _ := findProctorVideoPreset(defaultProctorVideoQuality)
	return p
}

// proctorVideoPresetFor returns the contest override when it is set, otherwise
// the global default chosen on the system status page.
func (s *Server) proctorVideoPresetFor(quality string) proctorVideoPreset {
	if p, ok := findProctorVideoPreset(quality); ok {
		return p
	}
	return s.currentProctorVideoPreset()
}

func (s *Server) proctorVideoQualityState() map[string]any {
	cur := s.currentProctorVideoPreset()
	return map[string]any{
		"quality":        cur.Key,
		"defaultQuality": defaultProctorVideoQuality,
		"saved":          s.proctorVideoQualitySaved.Load(),
		"presets":        proctorVideoPresets,
	}
}

func (s *Server) loadProctorVideoQuality(ctx context.Context) error {
	var raw []byte
	err := s.db.QueryRow(ctx, "SELECT value FROM settings WHERE key = $1", proctorVideoQualityKey).Scan(&raw)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		s.proctorVideoQuality.Store(defaultProctorVideoQuality)
		s.proctorVideoQualitySaved.Store(false)
		return nil
	case err != nil:
		return err
	}
	var key string
	if err := json.Unmarshal(raw, &key); err != nil {
		slog.Warn("ignoring saved proctor video quality", "value", string(raw), "err", err)
		key = defaultProctorVideoQuality
	} else if _, ok := findProctorVideoPreset(key); !ok {
		slog.Warn("ignoring unknown proctor video quality", "value", key)
		key = defaultProctorVideoQuality
	}
	s.proctorVideoQuality.Store(key)
	s.proctorVideoQualitySaved.Store(true)
	return nil
}

func (s *Server) handleProctorVideoQualitySave(w http.ResponseWriter, r *http.Request, u *User) {
	var q struct {
		Quality string `json:"quality"`
	}
	if !decodeLimit(w, r, &q, 1024) {
		return
	}
	if _, ok := findProctorVideoPreset(q.Quality); !ok {
		fail(w, http.StatusBadRequest, "invalid_proctor_video_quality")
		return
	}
	body, _ := json.Marshal(q.Quality)
	if _, err := s.db.Exec(r.Context(),
		`INSERT INTO settings (key, value, updated_by) VALUES ($1, $2::jsonb, $3)
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now(), updated_by = EXCLUDED.updated_by`,
		proctorVideoQualityKey, string(body), u.ID); err != nil {
		internal(w, r, err)
		return
	}
	s.proctorVideoQuality.Store(q.Quality)
	s.proctorVideoQualitySaved.Store(true)
	slog.Info("proctor video quality changed", "quality", q.Quality, "by", u.ID)
	writeJSON(w, http.StatusOK, s.proctorVideoQualityState())
}

func (s *Server) handleProctorVideoQualityReset(w http.ResponseWriter, r *http.Request, _ *User) {
	if _, err := s.db.Exec(r.Context(), "DELETE FROM settings WHERE key = $1", proctorVideoQualityKey); err != nil {
		internal(w, r, err)
		return
	}
	s.proctorVideoQuality.Store(defaultProctorVideoQuality)
	s.proctorVideoQualitySaved.Store(false)
	writeJSON(w, http.StatusOK, s.proctorVideoQualityState())
}

type proctorVideoMarker struct {
	OffsetMs  int64     `json:"offsetMs"`
	StoppedAt time.Time `json:"stoppedAt"`
	ResumedAt time.Time `json:"resumedAt"`
}

type proctorVideoDTO struct {
	ID         int64                `json:"id"`
	StartedAt  time.Time            `json:"startedAt"`
	EndedAt    *time.Time           `json:"endedAt"`
	DurationMs int64                `json:"durationMs"`
	Bytes      int64                `json:"bytes"`
	Width      int                  `json:"width"`
	Height     int                  `json:"height"`
	Mime       string               `json:"mime"`
	Processed  bool                 `json:"processed"`
	URL        string               `json:"url"`
	Markers    []proctorVideoMarker `json:"markers"`
}

func (s *Server) handleProctorVideoCreate(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != RoleParticipant {
		fail(w, http.StatusForbidden, "participants_only")
		return
	}
	c, ok := s.proctorContestForUser(w, r, u)
	if !ok || !requireProctorRunning(w, c) {
		return
	}
	if c.Mode != "video" && c.Mode != "live" {
		fail(w, http.StatusConflict, "proctoring_video_disabled")
		return
	}
	var q struct {
		Mime   string `json:"mime"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if !decodeLimit(w, r, &q, 1024) {
			return
		}
	}
	q.Mime = strings.TrimSpace(q.Mime)
	if q.Mime == "" || len(q.Mime) > 80 {
		q.Mime = "video/webm"
	}
	if q.Width < 16 || q.Width > proctorMaxDimension {
		q.Width = 0
	}
	if q.Height < 16 || q.Height > proctorMaxDimension {
		q.Height = 0
	}
	if !s.limiter.allow("proctor-video-create:"+itoa(u.ID), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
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
		 WHERE contest_id = $1 AND user_id = $2 AND ended_at IS NULL
		   AND last_seen_at > now() - ($3 * interval '1 second')`,
		c.ID, u.ID, int(proctorStaleAfter.Seconds())).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusConflict, "proctor_inactive")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	// A new capture starts: close any unfinished recording left by a previous
	// capture (for example after a crash or a lost finish request).
	closed, err := tx.Exec(ctx,
		`UPDATE proctor_videos SET
		   ended_at = now(),
		   duration_ms = CASE WHEN duration_ms = 0
		     THEN GREATEST(0, (EXTRACT(EPOCH FROM (now() - started_at)) * 1000)::BIGINT)
		     ELSE duration_ms END,
		   processed = CASE WHEN bytes > 0 THEN FALSE ELSE processed END
		 WHERE session_id = $1 AND ended_at IS NULL`, sessionID)
	if err != nil {
		internal(w, r, err)
		return
	}
	var id int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO proctor_videos (session_id, contest_id, user_id, width, height, mime)
		 VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		sessionID, c.ID, u.ID, q.Width, q.Height, q.Mime).Scan(&id); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	if closed.RowsAffected() > 0 {
		s.queueProctorFinalize(sessionID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) handleProctorVideoChunk(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != RoleParticipant {
		fail(w, http.StatusForbidden, "participants_only")
		return
	}
	c, ok := s.proctorContestForUser(w, r, u)
	if !ok || !requireProctorRunning(w, c) {
		return
	}
	videoID := pathID(r, "videoId")
	seq := int64(-1)
	if raw := strings.TrimSpace(r.Header.Get("X-Chunk-Seq")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 || parsed > 1<<30 {
			fail(w, http.StatusBadRequest, "bad_request")
			return
		}
		seq = parsed
	}
	body := http.MaxBytesReader(w, r.Body, proctorVideoMaxChunkBytes+1)
	data, err := io.ReadAll(body)
	if err != nil || len(data) == 0 || len(data) > proctorVideoMaxChunkBytes {
		fail(w, http.StatusBadRequest, "bad_request")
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
	var rel string
	var storedBytes int64
	var chunkCount int
	err = tx.QueryRow(ctx,
		`SELECT session_id, path, bytes, chunk_count FROM proctor_videos
		 WHERE id = $1 AND contest_id = $2 AND user_id = $3 AND ended_at IS NULL FOR UPDATE`,
		videoID, c.ID, u.ID).Scan(&sessionID, &rel, &storedBytes, &chunkCount)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if seq >= 0 {
		switch {
		case seq < int64(chunkCount):
			// The previous attempt reached the server but its response was lost:
			// acknowledge the chunk without writing it twice.
			if _, err := tx.Exec(ctx, "UPDATE proctor_sessions SET last_seen_at = now(), media_at = now() WHERE id = $1", sessionID); err == nil {
				err = tx.Commit(ctx)
			}
			if err != nil {
				internal(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes": storedBytes, "duplicate": true})
			return
		case seq > int64(chunkCount):
			fail(w, http.StatusConflict, "chunk_out_of_order")
			return
		}
	}
	first := rel == ""
	if first {
		// The first chunk of a MediaRecorder WebM stream starts with the EBML
		// header. Reject arbitrary bytes masquerading as a video recording.
		if len(data) < 4 || data[0] != 0x1a || data[1] != 0x45 || data[2] != 0xdf || data[3] != 0xa3 {
			fail(w, http.StatusBadRequest, "invalid_proctoring_video")
			return
		}
		rel = path.Join(strconv.FormatInt(c.ID, 10), strconv.FormatInt(u.ID, 10),
			strconv.FormatInt(sessionID, 10), "video-"+strconv.FormatInt(videoID, 10)+".webm")
	}
	full, ok := s.proctorFullPath(rel)
	if !ok {
		internal(w, r, errors.New("invalid proctoring video path"))
		return
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		internal(w, r, err)
		return
	}
	f, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		internal(w, r, err)
		return
	}
	n, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil || n != len(data) {
		if werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = io.ErrShortWrite
		}
		internal(w, r, werr)
		return
	}
	var total int64
	if err := tx.QueryRow(ctx,
		`UPDATE proctor_videos SET bytes = bytes + $2, path = $3, chunk_count = chunk_count + 1
		 WHERE id = $1 RETURNING bytes`,
		videoID, int64(len(data)), rel).Scan(&total); err != nil {
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx,
		"UPDATE proctor_sessions SET last_seen_at = now(), media_at = now() WHERE id = $1", sessionID); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	if c.Mode == "video" || c.Mode == "live" {
		s.liveHub().publish(videoID, data, first)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes": total})
}

func (s *Server) handleProctorVideoFinish(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != RoleParticipant {
		fail(w, http.StatusForbidden, "participants_only")
		return
	}
	c, ok := s.proctorContestForUser(w, r, u)
	if !ok || !requireProctorRunning(w, c) {
		return
	}
	var q struct {
		DurationMs int64  `json:"durationMs"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		Mime       string `json:"mime"`
	}
	if !decodeLimit(w, r, &q, 2048) {
		return
	}
	if q.DurationMs < 0 {
		q.DurationMs = 0
	}
	maxDuration := (24 * time.Hour).Milliseconds()
	if q.DurationMs > maxDuration {
		q.DurationMs = maxDuration
	}
	if q.Width < 16 || q.Width > proctorMaxDimension {
		q.Width = 0
	}
	if q.Height < 16 || q.Height > proctorMaxDimension {
		q.Height = 0
	}
	mime := strings.TrimSpace(q.Mime)
	if mime == "" || len(mime) > 80 {
		mime = "video/webm"
	}
	videoID := pathID(r, "videoId")
	contestID := c.ID
	userID := u.ID
	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var sessionID int64
	var wasOpen bool
	err = tx.QueryRow(ctx,
		`SELECT session_id, ended_at IS NULL FROM proctor_videos
		 WHERE id = $1 AND contest_id = $2 AND user_id = $3 FOR UPDATE`,
		videoID, contestID, userID).Scan(&sessionID, &wasOpen)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx,
		`UPDATE proctor_videos SET
		   ended_at = COALESCE(ended_at, now()),
		   duration_ms = GREATEST(duration_ms, $2),
		   width = CASE WHEN width = 0 THEN $3 ELSE width END,
		   height = CASE WHEN height = 0 THEN $4 ELSE height END,
		   mime = CASE WHEN mime = '' THEN $5 ELSE mime END,
		   processed = CASE WHEN $6 THEN FALSE ELSE processed END
		 WHERE id = $1`,
		videoID, q.DurationMs, q.Width, q.Height, mime, wasOpen); err != nil {
		internal(w, r, err)
		return
	}
	if wasOpen {
		// Another segment of this session is being merged into the first one.
		if _, err := tx.Exec(ctx,
			`UPDATE proctor_videos SET processed = FALSE
			 WHERE session_id = $1 AND id <> $2 AND ended_at IS NOT NULL AND bytes > 0`,
			sessionID, videoID); err != nil {
			internal(w, r, err)
			return
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE proctor_sessions SET pending_chunks = 0 WHERE id = $1", sessionID); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	if c.Mode == "video" || c.Mode == "live" {
		s.liveHub().closeVideo(videoID)
	}
	s.queueProctorFinalize(sessionID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type proctorVideoRecord struct {
	ID         int64
	SessionID  int64
	StartedAt  time.Time
	EndedAt    *time.Time
	DurationMs int64
	Bytes      int64
	Width      int
	Height     int
	Mime       string
	Path       string
	Processed  bool
}

func (s *Server) proctorVideoSessionLock(sessionID int64) *sync.Mutex {
	value, _ := s.proctorVideoLocks.LoadOrStore(sessionID, &sync.Mutex{})
	return value.(*sync.Mutex)
}

func (s *Server) loadProctorVideoRecords(ctx context.Context, sessionID int64) ([]proctorVideoRecord, error) {
	rows, err := s.db.Query(ctx,
		`SELECT id, session_id, started_at, ended_at, duration_ms, bytes, width, height, mime, path, processed
		 FROM proctor_videos WHERE session_id = $1 AND bytes > 0 ORDER BY id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []proctorVideoRecord
	for rows.Next() {
		var r proctorVideoRecord
		if err := rows.Scan(&r.ID, &r.SessionID, &r.StartedAt, &r.EndedAt, &r.DurationMs,
			&r.Bytes, &r.Width, &r.Height, &r.Mime, &r.Path, &r.Processed); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	return records, rows.Err()
}

// mergeLegacyProctorVideos merges recordings that were stored as separate
// segments before segments began to be stitched automatically.
func (s *Server) mergeLegacyProctorVideos(ctx context.Context) {
	rows, err := s.db.Query(ctx,
		`SELECT session_id FROM proctor_videos
		 WHERE bytes > 0 AND ended_at IS NOT NULL
		 GROUP BY session_id
		 HAVING count(*) > 1 OR bool_or(NOT processed)
		 ORDER BY min(id)`)
	if err != nil {
		slog.Warn("proctor video legacy scan failed", "err", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			slog.Warn("proctor video legacy scan failed", "err", err)
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		slog.Warn("proctor video legacy scan failed", "err", err)
		return
	}
	for _, id := range ids {
		select {
		case <-ctx.Done():
			return
		default:
		}
		s.finalizeProctorSessionVideos(id)
	}
}

// finalizeProctorSessionVideos stitches all finished recordings of a proctor
// session into one file on the first (canonical) video row. A user may stop
// and resume screen sharing several times during a contest; the administrator
// should still see one continuous recording.
func (s *Server) finalizeProctorSessionVideos(sessionID int64) {
	lock := s.proctorVideoSessionLock(sessionID)
	lock.Lock()
	defer lock.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	records, err := s.loadProctorVideoRecords(ctx, sessionID)
	if err != nil {
		slog.Warn("proctor video metadata load failed", "session", sessionID, "err", err)
		return
	}
	var finished []proctorVideoRecord
	for _, rec := range records {
		if rec.EndedAt != nil {
			finished = append(finished, rec)
		}
	}
	if len(finished) == 0 {
		return
	}
	sort.SliceStable(finished, func(i, j int) bool {
		if !finished[i].StartedAt.Equal(finished[j].StartedAt) {
			return finished[i].StartedAt.Before(finished[j].StartedAt)
		}
		return finished[i].ID < finished[j].ID
	})
	if len(finished) == 1 {
		if !finished[0].Processed {
			s.finalizeSingleProctorVideo(ctx, finished[0])
		}
		return
	}
	ids := make([]int64, len(finished))
	for i, rec := range finished {
		ids[i] = rec.ID
	}
	// Signal to staff views that a merge is in progress.
	if _, err := s.db.Exec(ctx, "UPDATE proctor_videos SET processed = FALSE WHERE id = ANY($1::bigint[])", ids); err != nil {
		slog.Warn("proctor video merge mark failed", "session", sessionID, "err", err)
	}
	if !s.mergeProctorVideos(ctx, finished) {
		// Keep the separate recordings accessible if stitching is impossible.
		if _, err := s.db.Exec(ctx, "UPDATE proctor_videos SET processed = TRUE WHERE id = ANY($1::bigint[])", ids); err != nil {
			slog.Warn("proctor video merge fallback mark failed", "session", sessionID, "err", err)
		}
	}
}

// finalizeSingleProctorVideo remuxes the uploaded WebM so it gets a finite
// duration and cues: browsers can then seek in the video. If ffmpeg is
// unavailable the original file is kept.
func (s *Server) finalizeSingleProctorVideo(ctx context.Context, rec proctorVideoRecord) {
	markDone := func() {
		if _, err := s.db.Exec(ctx, "UPDATE proctor_videos SET processed = TRUE WHERE id = $1", rec.ID); err != nil {
			slog.Warn("proctor video mark failed", "video", rec.ID, "err", err)
		}
	}
	if rec.Path == "" {
		markDone()
		return
	}
	full, ok := s.proctorFullPath(rec.Path)
	if !ok {
		markDone()
		return
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		s.recordProctorFFmpegFailure("single remux", rec.ID, err, "")
		slog.Warn("proctor video remux skipped: ffmpeg not found", "video", rec.ID)
		markDone()
		return
	}
	tmp := fmt.Sprintf("%s.tmp-%d.webm", full, time.Now().UnixNano())
	cmd := exec.CommandContext(ctx, ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
		"-i", full, "-map_metadata", "-1", "-an", "-c", "copy", "-f", "webm", tmp)
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.recordProctorFFmpegFailure("single remux", rec.ID, err, string(out))
		slog.Warn("proctor video remux failed", "video", rec.ID, "err", err, "output", strings.TrimSpace(string(out)))
		_ = os.Remove(tmp)
		markDone()
		return
	}
	info, err := os.Stat(tmp)
	if err != nil || info.Size() == 0 {
		_ = os.Remove(tmp)
		markDone()
		return
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		slog.Warn("proctor video replace failed", "video", rec.ID, "err", err)
		markDone()
		return
	}
	if _, err := s.db.Exec(ctx, "UPDATE proctor_videos SET processed = TRUE, bytes = $2 WHERE id = $1", rec.ID, info.Size()); err != nil {
		slog.Warn("proctor video mark failed", "video", rec.ID, "err", err)
		markDone()
	}
}

func escapeConcatPath(p string) string {
	return strings.ReplaceAll(p, "'", `'\''`)
}

// mergeProctorVideos stitches finished segments into one WebM file. The
// segments are normalized first so their durations and timestamps line up.
func (s *Server) mergeProctorVideos(ctx context.Context, finished []proctorVideoRecord) bool {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		s.recordProctorFFmpegFailure("merge", finished[0].ID, err, "")
		slog.Warn("proctor video merge skipped: ffmpeg not found", "session", finished[0].SessionID)
		return false
	}
	type videoInput struct {
		rec  proctorVideoRecord
		full string
	}
	inputs := make([]videoInput, 0, len(finished))
	for _, rec := range finished {
		if rec.Path == "" {
			slog.Warn("proctor video merge skipped: empty path", "video", rec.ID)
			return false
		}
		full, ok := s.proctorFullPath(rec.Path)
		if !ok {
			slog.Warn("proctor video merge skipped: invalid path", "video", rec.ID)
			return false
		}
		if _, err := os.Stat(full); err != nil {
			s.recordProctorFFmpegFailure("merge input", rec.ID, err, "")
			slog.Warn("proctor video merge skipped: missing file", "video", rec.ID, "err", err)
			return false
		}
		inputs = append(inputs, videoInput{rec: rec, full: full})
	}
	canonical := inputs[0].rec
	dirRel := path.Dir(canonical.Path)
	outName := fmt.Sprintf("video-%d-merged-%d.webm", canonical.ID, time.Now().UnixNano())
	outRel := path.Join(dirRel, outName)
	outFull, ok := s.proctorFullPath(outRel)
	if !ok {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(outFull), 0o700); err != nil {
		slog.Warn("proctor video merge directory failed", "session", canonical.SessionID, "err", err)
		return false
	}
	var temps []string
	keepOutput := false
	defer func() {
		for _, p := range temps {
			_ = os.Remove(p)
		}
		if !keepOutput {
			_ = os.Remove(outFull)
		}
	}()
	normalized := make([]string, 0, len(inputs))
	for i, in := range inputs {
		norm := fmt.Sprintf("%s.norm-%d-%d.webm", outFull, i, time.Now().UnixNano())
		temps = append(temps, norm)
		cmd := exec.CommandContext(ctx, ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
			"-i", in.full, "-map_metadata", "-1", "-an", "-c", "copy", "-f", "webm", norm)
		out, err := cmd.CombinedOutput()
		if err == nil {
			if info, statErr := os.Stat(norm); statErr == nil && info.Size() > 0 {
				normalized = append(normalized, norm)
				continue
			}
		}
		s.recordProctorFFmpegFailure("segment remux", in.rec.ID, err, string(out))
		slog.Warn("proctor video segment remux failed", "video", in.rec.ID, "err", err, "output", strings.TrimSpace(string(out)))
		_ = os.Remove(norm)
		normalized = append(normalized, in.full)
	}
	list := fmt.Sprintf("%s.list-%d.txt", outFull, time.Now().UnixNano())
	temps = append(temps, list)
	var listBody strings.Builder
	for _, p := range normalized {
		listBody.WriteString("file '")
		listBody.WriteString(escapeConcatPath(p))
		listBody.WriteString("'\n")
	}
	if err := os.WriteFile(list, []byte(listBody.String()), 0o600); err != nil {
		slog.Warn("proctor video concat list failed", "session", canonical.SessionID, "err", err)
		return false
	}
	checkOutput := func() bool {
		info, err := os.Stat(outFull)
		return err == nil && info.Size() > 0
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
		"-f", "concat", "-safe", "0", "-i", list,
		"-map_metadata", "-1", "-an", "-c", "copy", "-f", "webm", outFull)
	out, err := cmd.CombinedOutput()
	merged := err == nil && checkOutput()
	if !merged {
		s.recordProctorFFmpegFailure("concat copy", canonical.ID, err, string(out))
		slog.Warn("proctor video concat copy failed, re-encoding", "session", canonical.SessionID,
			"err", err, "output", strings.TrimSpace(string(out)))
		_ = os.Remove(outFull)
		cmd = exec.CommandContext(ctx, ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
			"-f", "concat", "-safe", "0", "-i", list,
			"-map_metadata", "-1", "-an",
			"-c:v", "libvpx-vp9", "-b:v", "150k", "-deadline", "realtime", "-cpu-used", "8",
			"-f", "webm", outFull)
		out, err = cmd.CombinedOutput()
		merged = err == nil && checkOutput()
		if !merged {
			s.recordProctorFFmpegFailure("concat re-encode", canonical.ID, err, string(out))
			slog.Warn("proctor video concat failed", "session", canonical.SessionID,
				"err", err, "output", strings.TrimSpace(string(out)))
			_ = os.Remove(outFull)
			return false
		}
	}
	info, err := os.Stat(outFull)
	if err != nil || info.Size() == 0 {
		return false
	}
	_ = os.Chmod(outFull, 0o600)
	totalDuration := int64(0)
	started := canonical.StartedAt
	var ended *time.Time
	width, height, mime := canonical.Width, canonical.Height, canonical.Mime
	markers := make([]proctorVideoMarker, 0)
	for i, in := range inputs {
		rec := in.rec
		if i > 0 {
			prev := inputs[i-1].rec
			if prev.EndedAt != nil && rec.StartedAt.Sub(*prev.EndedAt) > 500*time.Millisecond {
				markers = append(markers, proctorVideoMarker{
					OffsetMs:  totalDuration,
					StoppedAt: *prev.EndedAt,
					ResumedAt: rec.StartedAt,
				})
			}
		}
		if rec.StartedAt.Before(started) {
			started = rec.StartedAt
		}
		if rec.EndedAt != nil && (ended == nil || rec.EndedAt.After(*ended)) {
			at := *rec.EndedAt
			ended = &at
		}
		totalDuration += rec.DurationMs
		if (width == 0 || height == 0) && rec.Width > 0 && rec.Height > 0 {
			width, height = rec.Width, rec.Height
		}
		if mime == "" && rec.Mime != "" {
			mime = rec.Mime
		}
	}
	if mime == "" {
		mime = "video/webm"
	}
	markersJSON, err := json.Marshal(markers)
	if err != nil {
		markersJSON = []byte("[]")
	}
	otherIDs := make([]int64, 0, len(inputs)-1)
	for _, in := range inputs[1:] {
		otherIDs = append(otherIDs, in.rec.ID)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		slog.Warn("proctor video merge transaction failed", "session", canonical.SessionID, "err", err)
		return false
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx,
		`UPDATE proctor_videos SET
		   started_at = $2, ended_at = $3, duration_ms = $4, bytes = $5,
		   width = $6, height = $7, mime = $8, path = $9, markers = $10::jsonb, processed = TRUE
		 WHERE id = $1`,
		canonical.ID, started, ended, totalDuration, info.Size(), width, height, mime, outRel, string(markersJSON))
	if err != nil {
		slog.Warn("proctor video merge update failed", "session", canonical.SessionID, "err", err)
		return false
	}
	if tag.RowsAffected() == 0 {
		slog.Warn("proctor video merge row disappeared", "video", canonical.ID)
		return false
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM proctor_videos WHERE session_id = $1 AND id = ANY($2::bigint[])`,
		canonical.SessionID, otherIDs); err != nil {
		slog.Warn("proctor video merge delete failed", "session", canonical.SessionID, "err", err)
		return false
	}
	if err := tx.Commit(ctx); err != nil {
		slog.Warn("proctor video merge commit failed", "session", canonical.SessionID, "err", err)
		return false
	}
	keepOutput = true
	for _, in := range inputs {
		if in.full == outFull {
			continue
		}
		if err := os.Remove(in.full); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("proctor video old segment remove failed", "video", in.rec.ID, "err", err)
		}
	}
	slog.Info("proctor video segments merged", "session", canonical.SessionID, "segments", len(inputs), "video", canonical.ID)
	return true
}

func (s *Server) handleProctorFrame(w http.ResponseWriter, r *http.Request, u *User) {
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
	if c.Mode != "video" && c.Mode != "live" {
		fail(w, http.StatusConflict, "proctoring_video_disabled")
		return
	}
	if !s.limiter.allow("proctor-frame:"+itoa(u.ID), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	img, _, _, ok := decodeProctorSnapshot(q.Image)
	if !ok {
		fail(w, http.StatusBadRequest, "invalid_proctoring_image")
		return
	}
	tag, err := s.db.Exec(r.Context(),
		`UPDATE proctor_sessions SET thumbnail = $3, thumbnail_at = now(), last_seen_at = now()
		 WHERE contest_id = $1 AND user_id = $2 AND ended_at IS NULL`,
		c.ID, u.ID, img)
	if err != nil {
		internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		fail(w, http.StatusConflict, "proctor_inactive")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleProctorThumbnail(w http.ResponseWriter, r *http.Request, _ *User) {
	var img []byte
	var at *time.Time
	err := s.db.QueryRow(r.Context(),
		"SELECT thumbnail, thumbnail_at FROM proctor_sessions WHERE id = $1 AND contest_id = $2",
		pathID(r, "sessionId"), pathID(r, "id")).Scan(&img, &at)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && len(img) == 0) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(img)
}

func (s *Server) handleProctorVideo(w http.ResponseWriter, r *http.Request, _ *User) {
	videoID := pathID(r, "id")
	var rel string
	err := s.db.QueryRow(r.Context(), "SELECT path FROM proctor_videos WHERE id = $1", videoID).Scan(&rel)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && rel == "") {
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
	f, err := os.Open(full)
	if errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		internal(w, r, err)
		return
	}
	name := fmt.Sprintf("proctor-%d.webm", videoID)
	w.Header().Set("Content-Type", "video/webm")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, name))
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, name, info.ModTime(), f)
}
