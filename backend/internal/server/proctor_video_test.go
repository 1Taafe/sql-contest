package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"sqlcontest/internal/config"
)

func TestProctorVideoFlowIntegration(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	prefix := fmt.Sprintf("proctor-video-test-%d", time.Now().UnixNano())
	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	participantID := insertVariantUser(t, ctx, pool, prefix+"-user@example.test", RoleParticipant, "Участник")
	var contestID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO contests (title, starts_at, ends_at, is_published, proctoring_enabled, proctoring_mode)
		 VALUES ($1, now() - interval '1 hour', now() + interval '1 hour', true, true, 'video') RETURNING id`,
		prefix).Scan(&contestID); err != nil {
		t.Fatalf("insert contest: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM settings WHERE key = $1", proctorVideoQualityKey)
		_, _ = pool.Exec(bg, "DELETE FROM contests WHERE id = $1", contestID)
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id IN ($1, $2)", adminID, participantID)
	})
	s := &Server{db: pool, cfg: &config.Config{ProctoringDir: t.TempDir()}}
	admin := &User{ID: adminID, Role: RoleAdmin}
	participant := &User{ID: participantID, Role: RoleParticipant}
	contest := strconv.FormatInt(contestID, 10)

	// Video quality setting: save, reject an unknown preset, reset.
	rec := invokeHandler(s.handleProctorVideoQualitySave, admin, http.MethodPut, "/api/admin/proctoring/video-quality",
		jsonBody(t, map[string]any{"quality": "low"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("save video quality: status %d, body %s", rec.Code, rec.Body.String())
	}
	var quality struct {
		Quality string `json:"quality"`
		Saved   bool   `json:"saved"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &quality); err != nil || quality.Quality != "low" || !quality.Saved {
		t.Fatalf("saved quality = %+v, err = %v", quality, err)
	}
	rec = invokeHandler(s.handleProctorVideoQualitySave, admin, http.MethodPut, "/api/admin/proctoring/video-quality",
		jsonBody(t, map[string]any{"quality": "ultra"}))
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "invalid_proctor_video_quality" {
		t.Fatalf("invalid video quality: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleProctorVideoQualityReset, admin, http.MethodDelete, "/api/admin/proctoring/video-quality", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("reset video quality: status %d, body %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &quality); err != nil || quality.Quality != defaultProctorVideoQuality || quality.Saved {
		t.Fatalf("reset quality = %+v, err = %v", quality, err)
	}

	// Start returns the video mode and the current quality preset.
	rec = invokeHandler(s.handleProctorStart, participant, http.MethodPost, "/api/contests/x/proctor/start",
		jsonBody(t, map[string]any{"consent": true}), "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("proctor start: status %d, body %s", rec.Code, rec.Body.String())
	}
	var started struct {
		SessionID int64              `json:"sessionId"`
		Mode      string             `json:"mode"`
		Video     proctorVideoPreset `json:"video"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || started.SessionID == 0 || started.Mode != "video" || started.Video.Bitrate != 150000 {
		t.Fatalf("start response = %+v, err = %v", started, err)
	}
	session := strconv.FormatInt(started.SessionID, 10)
	rec = invokeHandler(s.handleContest, participant, http.MethodGet, "/api/contests/x", "", "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("contest before video media: status %d, body %s", rec.Code, rec.Body.String())
	}
	var beforeMedia struct {
		ProctoringRequired bool `json:"proctoringRequired"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &beforeMedia); err != nil || !beforeMedia.ProctoringRequired {
		t.Fatalf("proctoring before video media: required=%v err=%v body=%s", beforeMedia.ProctoringRequired, err, rec.Body.String())
	}

	rec = invokeHandler(s.handleProctorVideoCreate, participant, http.MethodPost, "/api/contests/x/proctor/videos", "{}", "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("create video: status %d, body %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
		t.Fatalf("created video = %+v, err = %v", created, err)
	}
	videoID := strconv.FormatInt(created.ID, 10)

	// Append raw chunks: they are written to the file in order.
	chunk1 := []byte{0x1a, 0x45, 0xdf, 0xa3, 0x01, 0x02, 0x03, 0x04}
	chunk2 := []byte("ghijklmnopqrstuv")
	uploadChunk := func(data []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost,
			fmt.Sprintf("/api/contests/%d/proctor/videos/%d/chunk", contestID, created.ID), bytes.NewReader(data))
		req.SetPathValue("id", contest)
		req.SetPathValue("videoId", videoID)
		recorder := httptest.NewRecorder()
		s.handleProctorVideoChunk(recorder, req, participant)
		return recorder
	}
	// The first chunk must look like WebM (EBML header), then it opens the contest.
	if rec := uploadChunk([]byte("not-a-webm-stream")); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid first chunk: status %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := uploadChunk(chunk1); rec.Code != http.StatusOK {
		t.Fatalf("chunk 1: status %d, body %s", rec.Code, rec.Body.String())
	}
	// A valid first WebM chunk counts as media and opens the proctored contest.
	rec = invokeHandler(s.handleContest, participant, http.MethodGet, "/api/contests/x", "", "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("contest after media: status %d, body %s", rec.Code, rec.Body.String())
	}
	var afterMedia struct {
		ProctoringRequired bool `json:"proctoringRequired"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &afterMedia); err != nil || afterMedia.ProctoringRequired {
		t.Fatalf("proctoring after video chunk: required=%v err=%v body=%s", afterMedia.ProctoringRequired, err, rec.Body.String())
	}
	if rec := uploadChunk(chunk2); rec.Code != http.StatusOK {
		t.Fatalf("chunk 2: status %d, body %s", rec.Code, rec.Body.String())
	}
	var storedPath string
	var storedBytes int64
	if err := pool.QueryRow(ctx, "SELECT path, bytes FROM proctor_videos WHERE id = $1", created.ID).Scan(&storedPath, &storedBytes); err != nil {
		t.Fatalf("video row: %v", err)
	}
	if storedBytes != int64(len(chunk1)+len(chunk2)) {
		t.Fatalf("video bytes = %d, want %d", storedBytes, len(chunk1)+len(chunk2))
	}
	full, ok := s.proctorFullPath(storedPath)
	if !ok {
		t.Fatalf("invalid stored path %q", storedPath)
	}
	if onDisk, err := os.ReadFile(full); err != nil || !bytes.Equal(onDisk, append(append([]byte(nil), chunk1...), chunk2...)) {
		t.Fatalf("stored file = %q, err = %v", onDisk, err)
	}

	// Live frame upload and thumbnail serving.
	img := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 160; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 90, B: 120, A: 255})
		}
	}
	var jpegBuf bytes.Buffer
	if err := jpeg.Encode(&jpegBuf, img, &jpeg.Options{Quality: 70}); err != nil {
		t.Fatal(err)
	}
	frame := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpegBuf.Bytes())
	rec = invokeHandler(s.handleProctorFrame, participant, http.MethodPost, "/api/contests/x/proctor/frame",
		jsonBody(t, map[string]any{"image": frame}), "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("proctor frame: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleProctorThumbnail, admin, http.MethodGet,
		fmt.Sprintf("/api/contests/%d/proctor/%s/thumbnail", contestID, session), "",
		"id", contest, "sessionId", session)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Body.Len() == 0 {
		t.Fatalf("thumbnail: status %d, type %q, len %d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}

	// Finish records metadata and the staff video endpoint supports Range for seeking.
	rec = invokeHandler(s.handleProctorVideoFinish, participant, http.MethodPost,
		fmt.Sprintf("/api/contests/%d/proctor/videos/%s/finish", contestID, videoID),
		jsonBody(t, map[string]any{"durationMs": 3000, "width": 640, "height": 360, "mime": "video/webm"}),
		"id", contest, "videoId", videoID)
	if rec.Code != http.StatusOK {
		t.Fatalf("finish video: status %d, body %s", rec.Code, rec.Body.String())
	}
	processed := false
	for i := 0; i < 60; i++ {
		if err := pool.QueryRow(ctx, "SELECT processed FROM proctor_videos WHERE id = $1", created.ID).Scan(&processed); err == nil && processed {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !processed {
		t.Fatalf("video was not finalized")
	}
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/proctor/videos/%d", created.ID), nil)
	req.SetPathValue("id", videoID)
	req.Header.Set("Range", "bytes=0-3")
	rec = httptest.NewRecorder()
	s.handleProctorVideo(rec, req, admin)
	if rec.Code != http.StatusPartialContent || rec.Body.Len() != 4 || rec.Body.String() != string(chunk1[:4]) {
		t.Fatalf("video range: status %d, body %q", rec.Code, rec.Body.String())
	}

	// Session detail returns the video and the live frame URL; overview counts storage.
	rec = invokeHandler(s.handleProctorSession, admin, http.MethodGet,
		fmt.Sprintf("/api/contests/%d/proctor/%s", contestID, session), "", "id", contest, "sessionId", session)
	if rec.Code != http.StatusOK {
		t.Fatalf("session detail: status %d, body %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Session proctorSessionDTO `json:"session"`
		Videos  []proctorVideoDTO `json:"videos"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil || len(detail.Videos) != 1 || detail.Session.ThumbnailURL == "" {
		t.Fatalf("session detail = %+v, err = %v", detail, err)
	}
	rec = invokeHandler(s.handleProctorOverview, admin, http.MethodGet, "/api/contests/x/proctor", "", "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview: status %d, body %s", rec.Code, rec.Body.String())
	}
	var overview struct {
		Contest struct {
			ProctoringMode string `json:"proctoringMode"`
		} `json:"contest"`
		Storage struct {
			Videos int   `json:"videos"`
			Bytes  int64 `json:"bytes"`
		} `json:"storage"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil || overview.Contest.ProctoringMode != "video" ||
		overview.Storage.Videos != 1 || overview.Storage.Bytes != storedBytes {
		t.Fatalf("overview = %+v, err = %v", overview, err)
	}

	// Clearing a contest removes both metadata and files.
	rec = invokeHandler(s.handleAdminProctorClearContest, admin, http.MethodDelete,
		fmt.Sprintf("/api/admin/contests/%d/proctor/snapshots", contestID), "", "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear contest: status %d, body %s", rec.Code, rec.Body.String())
	}
	var videos int
	var hasThumb bool
	if err := pool.QueryRow(ctx,
		`SELECT (SELECT count(*) FROM proctor_videos WHERE contest_id = $1),
		        EXISTS (SELECT 1 FROM proctor_sessions WHERE contest_id = $1 AND thumbnail IS NOT NULL)`, contestID).
		Scan(&videos, &hasThumb); err != nil {
		t.Fatal(err)
	}
	if videos != 0 || hasThumb {
		t.Fatalf("after clear: videos=%d, thumbnail=%v", videos, hasThumb)
	}
}

func TestProctorVideoSegmentsMergeIntegration(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed; skipping video merge test")
	}
	pool := testDB(t)
	ctx := context.Background()
	prefix := fmt.Sprintf("proctor-merge-test-%d", time.Now().UnixNano())
	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	participantID := insertVariantUser(t, ctx, pool, prefix+"-user@example.test", RoleParticipant, "Участник")
	var contestID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO contests (title, starts_at, ends_at, is_published, proctoring_enabled, proctoring_mode)
		 VALUES ($1, now() - interval '1 hour', now() + interval '1 hour', true, true, 'video') RETURNING id`,
		prefix).Scan(&contestID); err != nil {
		t.Fatalf("insert contest: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM contests WHERE id = $1", contestID)
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id IN ($1, $2)", adminID, participantID)
	})
	dir := t.TempDir()
	s := &Server{db: pool, cfg: &config.Config{ProctoringDir: dir}}
	admin := &User{ID: adminID, Role: RoleAdmin}
	participant := &User{ID: participantID, Role: RoleParticipant}
	contest := strconv.FormatInt(contestID, 10)
	var sessionID string

	makeClip := func(name, color string) []byte {
		t.Helper()
		path := filepath.Join(t.TempDir(), name)
		out, err := exec.Command(ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", fmt.Sprintf("color=c=%s:s=160x90:r=4:d=1", color),
			"-c:v", "libvpx-vp9", "-b:v", "50k", "-an", path).CombinedOutput()
		if err != nil {
			t.Fatalf("generate clip %s: %v: %s", name, err, out)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read clip %s: %v", name, err)
		}
		return data
	}
	upload := func(clip []byte) int64 {
		t.Helper()
		rec := invokeHandler(s.handleProctorVideoCreate, participant, http.MethodPost,
			"/api/contests/x/proctor/videos", "{}", "id", contest)
		if rec.Code != http.StatusOK {
			t.Fatalf("create video: status %d, body %s", rec.Code, rec.Body.String())
		}
		var created struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
			t.Fatalf("created video = %+v, err = %v", created, err)
		}
		videoID := strconv.FormatInt(created.ID, 10)
		req := httptest.NewRequest(http.MethodPost,
			fmt.Sprintf("/api/contests/%d/proctor/videos/%d/chunk", contestID, created.ID), bytes.NewReader(clip))
		req.SetPathValue("id", contest)
		req.SetPathValue("videoId", videoID)
		chunkRec := httptest.NewRecorder()
		s.handleProctorVideoChunk(chunkRec, req, participant)
		if chunkRec.Code != http.StatusOK {
			t.Fatalf("upload chunk: status %d, body %s", chunkRec.Code, chunkRec.Body.String())
		}
		return created.ID
	}
	finish := func(videoID int64) {
		t.Helper()
		video := strconv.FormatInt(videoID, 10)
		rec := invokeHandler(s.handleProctorVideoFinish, participant, http.MethodPost,
			fmt.Sprintf("/api/contests/%d/proctor/videos/%s/finish", contestID, video),
			jsonBody(t, map[string]any{"durationMs": 1000, "width": 160, "height": 90, "mime": "video/webm"}),
			"id", contest, "videoId", video)
		if rec.Code != http.StatusOK {
			t.Fatalf("finish video %d: status %d, body %s", videoID, rec.Code, rec.Body.String())
		}
	}
	sessionDetail := func() (proctorSessionDTO, []proctorVideoDTO) {
		t.Helper()
		rec := invokeHandler(s.handleProctorSession, admin, http.MethodGet,
			fmt.Sprintf("/api/contests/%d/proctor/%s", contestID, sessionID), "",
			"id", contest, "sessionId", sessionID)
		if rec.Code != http.StatusOK {
			t.Fatalf("session detail: status %d, body %s", rec.Code, rec.Body.String())
		}
		var detail struct {
			Session proctorSessionDTO `json:"session"`
			Videos  []proctorVideoDTO `json:"videos"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
			t.Fatalf("decode session detail: %v", err)
		}
		return detail.Session, detail.Videos
	}

	rec := invokeHandler(s.handleProctorStart, participant, http.MethodPost, "/api/contests/x/proctor/start",
		jsonBody(t, map[string]any{"consent": true}), "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("proctor start: status %d, body %s", rec.Code, rec.Body.String())
	}
	var started struct {
		SessionID int64 `json:"sessionId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || started.SessionID == 0 {
		t.Fatalf("start response: %+v, err = %v", started, err)
	}
	sessionID = strconv.FormatInt(started.SessionID, 10)

	// First recording.
	firstID := upload(makeClip("first.webm", "red"))
	finish(firstID)
	for i := 0; i < 100; i++ {
		var processed bool
		if err := pool.QueryRow(ctx, "SELECT processed FROM proctor_videos WHERE id = $1", firstID).Scan(&processed); err == nil && processed {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Stop sharing and resume: the second recording belongs to the same session.
	rec = invokeHandler(s.handleProctorStop, participant, http.MethodPost, "/api/contests/x/proctor/stop",
		jsonBody(t, map[string]any{"reason": "screen_stopped"}), "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("proctor stop: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleProctorStart, participant, http.MethodPost, "/api/contests/x/proctor/start",
		jsonBody(t, map[string]any{"consent": true}), "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("proctor restart: status %d, body %s", rec.Code, rec.Body.String())
	}
	var restarted struct {
		SessionID int64 `json:"sessionId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &restarted); err != nil || restarted.SessionID != started.SessionID {
		t.Fatalf("restart response: %+v, err = %v", restarted, err)
	}

	// The video creation endpoint is rate limited to one request a second.
	time.Sleep(1100 * time.Millisecond)
	secondID := upload(makeClip("second.webm", "blue"))
	var secondPath string
	if err := pool.QueryRow(ctx, "SELECT path FROM proctor_videos WHERE id = $1", secondID).Scan(&secondPath); err != nil {
		t.Fatalf("second video path: %v", err)
	}
	// While the second segment is active the admin sees that live recording.
	_, liveVideos := sessionDetail()
	if len(liveVideos) != 1 || liveVideos[0].ID != secondID || liveVideos[0].EndedAt != nil || liveVideos[0].DurationMs < 0 {
		t.Fatalf("videos while resumed = %+v", liveVideos)
	}

	finish(secondID)
	var rowCount int
	var mergedBytes int64
	var mergedPath string
	var mergedDuration int64
	var mergedProcessed bool
	for i := 0; i < 200; i++ {
		err := pool.QueryRow(ctx,
			`SELECT count(*) OVER (), bytes, path, duration_ms, processed
			 FROM proctor_videos WHERE session_id = $1 ORDER BY id LIMIT 1`, started.SessionID).
			Scan(&rowCount, &mergedBytes, &mergedPath, &mergedDuration, &mergedProcessed)
		if err == nil && rowCount == 1 && mergedProcessed {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if rowCount != 1 || !mergedProcessed {
		t.Fatalf("merge did not finish: rows=%d processed=%v", rowCount, mergedProcessed)
	}
	if mergedDuration != 2000 {
		t.Fatalf("merged duration = %d, want 2000", mergedDuration)
	}
	var canonicalID int64
	var canonicalCount int
	if err := pool.QueryRow(ctx, `SELECT id FROM proctor_videos WHERE session_id = $1`, started.SessionID).Scan(&canonicalID); err != nil {
		t.Fatalf("canonical video: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM proctor_videos WHERE session_id = $1`, started.SessionID).Scan(&canonicalCount); err != nil || canonicalCount != 1 {
		t.Fatalf("merged rows = %d, err = %v", canonicalCount, err)
	}
	if canonicalID != firstID {
		t.Fatalf("canonical id = %d, want %d", canonicalID, firstID)
	}
	full, ok := s.proctorFullPath(mergedPath)
	if !ok {
		t.Fatalf("invalid merged path %q", mergedPath)
	}
	info, err := os.Stat(full)
	if err != nil {
		t.Fatalf("merged file stat: %v", err)
	}
	if info.Size() != mergedBytes {
		t.Fatalf("merged file size %d vs db %d", info.Size(), mergedBytes)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(secondPath))); !os.IsNotExist(err) {
		t.Fatalf("second segment file still exists: %v", err)
	}
	if ffprobe, err := exec.LookPath("ffprobe"); err == nil {
		out, err := exec.Command(ffprobe, "-v", "error", "-show_entries", "format=duration",
			"-of", "default=nw=1:nk=1", full).Output()
		if err != nil {
			t.Fatalf("ffprobe merged file: %v", err)
		}
		duration, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
		if err != nil || duration < 1.5 || duration > 2.5 {
			t.Fatalf("merged webm duration = %q, err = %v", out, err)
		}
	}
	_, finalVideos := sessionDetail()
	if len(finalVideos) != 1 || finalVideos[0].ID != firstID || finalVideos[0].EndedAt == nil || finalVideos[0].DurationMs != 2000 {
		t.Fatalf("final videos = %+v", finalVideos)
	}
	if len(finalVideos[0].Markers) != 1 || finalVideos[0].Markers[0].OffsetMs != 1000 ||
		!finalVideos[0].Markers[0].ResumedAt.After(finalVideos[0].Markers[0].StoppedAt) {
		t.Fatalf("merged video markers = %+v", finalVideos[0].Markers)
	}
	var overviewVideos int
	if err := pool.QueryRow(ctx,
		`SELECT (SELECT count(*) FROM proctor_videos WHERE session_id = $1)`,
		started.SessionID).Scan(&overviewVideos); err != nil || overviewVideos != 1 {
		t.Fatalf("overview video rows = %d, err = %v", overviewVideos, err)
	}
}
