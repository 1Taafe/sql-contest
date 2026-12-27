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
	"strconv"
	"strings"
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

func (s *Server) currentProctorVideoPreset() proctorVideoPreset {
	key, _ := s.proctorVideoQuality.Load().(string)
	if p, ok := findProctorVideoPreset(key); ok {
		return p
	}
	p, _ := findProctorVideoPreset(defaultProctorVideoQuality)
	return p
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

type proctorVideoDTO struct {
	ID         int64      `json:"id"`
	StartedAt  time.Time  `json:"startedAt"`
	EndedAt    *time.Time `json:"endedAt"`
	DurationMs int64      `json:"durationMs"`
	Bytes      int64      `json:"bytes"`
	Width      int        `json:"width"`
	Height     int        `json:"height"`
	Mime       string     `json:"mime"`
	Processed  bool       `json:"processed"`
	URL        string     `json:"url"`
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
	if c.Mode != "video" {
		fail(w, http.StatusConflict, "proctoring_video_disabled")
		return
	}
	if !s.limiter.allow("proctor-video-create:"+itoa(u.ID), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	ctx := r.Context()
	var sessionID int64
	err := s.db.QueryRow(ctx,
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
	var id int64
	if err := s.db.QueryRow(ctx,
		`INSERT INTO proctor_videos (session_id, contest_id, user_id) VALUES ($1, $2, $3) RETURNING id`,
		sessionID, c.ID, u.ID).Scan(&id); err != nil {
		internal(w, r, err)
		return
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
	ctx := r.Context()
	var sessionID int64
	var rel string
	err := s.db.QueryRow(ctx,
		`SELECT session_id, path FROM proctor_videos
		 WHERE id = $1 AND contest_id = $2 AND user_id = $3 AND ended_at IS NULL`,
		videoID, c.ID, u.ID).Scan(&sessionID, &rel)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	body := http.MaxBytesReader(w, r.Body, proctorVideoMaxChunkBytes+1)
	data, err := io.ReadAll(body)
	if err != nil || len(data) == 0 || len(data) > proctorVideoMaxChunkBytes {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if rel == "" {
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
	if err := s.db.QueryRow(ctx,
		`UPDATE proctor_videos SET bytes = bytes + $2, path = $3 WHERE id = $1 RETURNING bytes`,
		videoID, int64(len(data)), rel).Scan(&total); err != nil {
		internal(w, r, err)
		return
	}
	_, _ = s.db.Exec(ctx, "UPDATE proctor_sessions SET last_seen_at = now(), media_at = now() WHERE id = $1", sessionID)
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
	tag, err := s.db.Exec(r.Context(),
		`UPDATE proctor_videos SET ended_at = COALESCE(ended_at, now()), duration_ms = $4, width = $5, height = $6, mime = $7
		 WHERE id = $1 AND contest_id = $2 AND user_id = $3`,
		videoID, c.ID, u.ID, q.DurationMs, q.Width, q.Height, mime)
	if err != nil {
		internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	go s.finalizeProctorVideo(videoID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// finalizeProctorVideo remuxes the uploaded WebM so it gets a finite duration
// and cues: browsers can then seek in the video. If ffmpeg is unavailable the
// original file is kept.
func (s *Server) finalizeProctorVideo(videoID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	markDone := func() {
		_, _ = s.db.Exec(ctx, "UPDATE proctor_videos SET processed = TRUE WHERE id = $1", videoID)
	}
	var rel string
	var bytes int64
	err := s.db.QueryRow(ctx, "SELECT path, bytes FROM proctor_videos WHERE id = $1", videoID).Scan(&rel, &bytes)
	if err != nil {
		slog.Warn("proctor video metadata load failed", "video", videoID, "err", err)
		return
	}
	if rel == "" || bytes == 0 {
		markDone()
		return
	}
	full, ok := s.proctorFullPath(rel)
	if !ok {
		markDone()
		return
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		slog.Warn("proctor video remux skipped: ffmpeg not found", "video", videoID)
		markDone()
		return
	}
	tmp := full + ".tmp.webm"
	cmd := exec.CommandContext(ctx, ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
		"-i", full, "-c", "copy", "-map_metadata", "-1", "-f", "webm", tmp)
	out, err := cmd.CombinedOutput()
	if err != nil {
		slog.Warn("proctor video remux failed", "video", videoID, "err", err, "output", strings.TrimSpace(string(out)))
		_ = os.Remove(tmp)
		markDone()
		return
	}
	if info, err := os.Stat(tmp); err != nil || info.Size() == 0 {
		_ = os.Remove(tmp)
		markDone()
		return
	}
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		slog.Warn("proctor video replace failed", "video", videoID, "err", err)
		markDone()
		return
	}
	markDone()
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
	if c.Mode != "video" {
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
