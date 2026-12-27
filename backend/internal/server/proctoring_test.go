package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"sqlcontest/internal/config"
)

func resetProctorLimiter(s *Server) {
	s.limiter.mu.Lock()
	s.limiter.m = map[string]time.Time{}
	s.limiter.mu.Unlock()
}

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 40, G: 120, B: 200, A: 255}}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode test JPEG: %v", err)
	}
	return buf.Bytes()
}

func testJPEGDataURL(t *testing.T, w, h int) string {
	t.Helper()
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(testJPEG(t, w, h))
}

func TestProctorFullPathRejectsTraversal(t *testing.T) {
	s := &Server{}
	for _, rel := range []string{"../secret.jpg", "..", "/etc/passwd", "1/../../secret.jpg", ""} {
		if _, ok := s.proctorFullPath(rel); ok {
			t.Errorf("proctorFullPath(%q) accepted a path outside the proctoring directory", rel)
		}
	}
	for _, rel := range []string{"1/2/3/4.jpg", "10/20/30/40.jpg"} {
		if full, ok := s.proctorFullPath(rel); !ok || !strings.HasPrefix(full, filepath.Clean(s.proctorRoot())+string(os.PathSeparator)) {
			t.Errorf("proctorFullPath(%q) = %q, %v", rel, full, ok)
		}
	}
}

func TestDecodeProctorSnapshot(t *testing.T) {
	dataURL := testJPEGDataURL(t, 64, 48)
	out, w, h, ok := decodeProctorSnapshot(dataURL)
	if !ok || w != 64 || h != 48 || len(out) == 0 {
		t.Fatalf("valid JPEG rejected: ok=%v size=%dx%d bytes=%d", ok, w, h, len(out))
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("re-encoded snapshot is not a JPEG: %v", err)
	}

	small := testJPEGDataURL(t, 8, 8)
	if _, _, _, ok := decodeProctorSnapshot(small); ok {
		t.Error("a snapshot below the minimum dimension was accepted")
	}
	wide := testJPEGDataURL(t, 2000, 16)
	if _, _, _, ok := decodeProctorSnapshot(wide); ok {
		t.Error("a snapshot above the maximum dimension was accepted")
	}
	for _, bad := range []string{
		"",
		"not-a-data-url",
		"data:image/png;base64," + base64.StdEncoding.EncodeToString(testJPEG(t, 64, 48)),
		"data:image/jpeg;base64,***",
	} {
		if _, _, _, ok := decodeProctorSnapshot(bad); ok {
			t.Errorf("invalid snapshot %q was accepted", bad)
		}
	}
}

func TestContestProctoringFlowIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	s.cfg = &config.Config{ProctoringDir: t.TempDir(), ProctoringRetentionDays: 3}
	ctx := context.Background()

	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Email: prefix + "-admin@example.test", Role: RoleAdmin}
	participantID := insertVariantUser(t, ctx, pool, prefix+"-student@example.test", RoleParticipant, "Студент")
	course := 1
	participant := &User{
		ID: participantID, Email: prefix + "-student@example.test", Role: RoleParticipant,
		FirstName: "Студент", LastName: "Тестов", Course: &course, Group: "ИТ-1", IsActive: true,
	}

	now := time.Now().UTC()
	body := map[string]any{
		"kind": "olympiad", "title": prefix + "-proctored", "description": "",
		"startsAt": now.Add(-time.Hour).Format(time.RFC3339), "endsAt": now.Add(time.Hour).Format(time.RFC3339),
		"isPublished": true, "proctoringEnabled": true, "proctoringIntervalSec": 10,
	}
	// A too short interval is rejected.
	badInterval := map[string]any{}
	for k, v := range body {
		badInterval[k] = v
	}
	badInterval["proctoringIntervalSec"] = 4
	rec := invokeHandler(s.handleContestSave, admin, http.MethodPost, "/api/admin/contests", jsonBody(t, badInterval))
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "invalid_proctoring_interval" {
		t.Fatalf("invalid interval: status %d, body %s", rec.Code, rec.Body.String())
	}

	rec = invokeHandler(s.handleContestSave, admin, http.MethodPost, "/api/admin/contests", jsonBody(t, body))
	if rec.Code != http.StatusOK {
		t.Fatalf("create proctored contest: status %d, body %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
		t.Fatalf("decode created contest: %v, body %s", err, rec.Body.String())
	}
	contestID := created.ID
	contestIDStr := strconv.FormatInt(contestID, 10)
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE id = $1", contestID) })

	// The default interval is saved when proctoring is enabled without one.
	defaultBody := map[string]any{}
	for k, v := range body {
		defaultBody[k] = v
	}
	delete(defaultBody, "proctoringIntervalSec")
	defaultBody["title"] = prefix + "-default-interval"
	rec = invokeHandler(s.handleContestSave, admin, http.MethodPost, "/api/admin/contests", jsonBody(t, defaultBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("create contest with default interval: status %d, body %s", rec.Code, rec.Body.String())
	}
	var defaultCreated struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &defaultCreated)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE id = $1", defaultCreated.ID)
	})
	var savedInterval int
	if err := pool.QueryRow(ctx, "SELECT proctoring_interval_sec FROM contests WHERE id = $1", defaultCreated.ID).Scan(&savedInterval); err != nil || savedInterval != 25 {
		t.Fatalf("default interval = %d, err %v; want 25", savedInterval, err)
	}

	// Task creation for the contest.
	rec = invokeHandler(s.handleTaskSave, admin, http.MethodPost, "/api/admin/contests/x/tasks",
		jsonBody(t, map[string]any{"title": prefix + "-task", "statement": "Условие", "points": 10, "kind": "text"}),
		"id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("create task: status %d, body %s", rec.Code, rec.Body.String())
	}
	var taskOut struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &taskOut); err != nil || taskOut.ID == 0 {
		t.Fatalf("decode task: %v, body %s", err, rec.Body.String())
	}
	taskIDStr := strconv.FormatInt(taskOut.ID, 10)

	// Before consent the server hides the tasks and refuses participation.
	rec = invokeHandler(s.handleContest, participant, http.MethodGet, "/api/contests/x?tasks=1", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("contest before proctoring: status %d, body %s", rec.Code, rec.Body.String())
	}
	var contestResp struct {
		ProctoringRequired bool `json:"proctoringRequired"`
		Contest            struct {
			ProctoringEnabled     bool `json:"proctoringEnabled"`
			ProctoringIntervalSec int  `json:"proctoringIntervalSec"`
		} `json:"contest"`
		Tasks []json.RawMessage `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &contestResp); err != nil {
		t.Fatalf("decode contest response: %v", err)
	}
	if !contestResp.ProctoringRequired || len(contestResp.Tasks) != 0 {
		t.Fatalf("tasks were visible before proctoring: required=%v tasks=%d", contestResp.ProctoringRequired, len(contestResp.Tasks))
	}
	if !contestResp.Contest.ProctoringEnabled || contestResp.Contest.ProctoringIntervalSec != 10 {
		t.Fatalf("contest proctoring fields = %+v", contestResp.Contest)
	}
	rec = invokeHandler(s.handleSubmit, participant, http.MethodPost, "/api/tasks/x/submit",
		jsonBody(t, map[string]any{"answer": "ответ"}), "id", taskIDStr)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "proctoring_required" {
		t.Fatalf("submit before proctoring: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleMySubmissions, participant, http.MethodGet, "/api/tasks/x/submissions", "", "id", taskIDStr)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "proctoring_required" {
		t.Fatalf("submissions before proctoring: status %d, body %s", rec.Code, rec.Body.String())
	}

	// Starting a session requires explicit consent.
	rec = invokeHandler(s.handleProctorStart, participant, http.MethodPost, "/api/contests/x/proctor/start", `{}`, "id", contestIDStr)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "proctoring_consent_required" {
		t.Fatalf("start without consent: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleProctorStart, participant, http.MethodPost, "/api/contests/x/proctor/start",
		jsonBody(t, map[string]any{"consent": true}), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("start with consent: status %d, body %s", rec.Code, rec.Body.String())
	}
	var started struct {
		SessionID int64 `json:"sessionId"`
		Active    bool  `json:"active"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || started.SessionID == 0 || !started.Active {
		t.Fatalf("start response: %v, body %s", err, rec.Body.String())
	}

	// Consent and heartbeats alone must not open tasks: the server needs real media.
	rec = invokeHandler(s.handleProctorHeartbeat, participant, http.MethodPost, "/api/contests/x/proctor/heartbeat", `{}`, "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("heartbeat: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleContest, participant, http.MethodGet, "/api/contests/x?tasks=1", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("contest after start without media: status %d, body %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &contestResp); err != nil {
		t.Fatalf("decode contest response: %v", err)
	}
	if !contestResp.ProctoringRequired || len(contestResp.Tasks) != 0 {
		t.Fatalf("tasks opened without media: required=%v tasks=%d", contestResp.ProctoringRequired, len(contestResp.Tasks))
	}
	rec = invokeHandler(s.handleMySubmissions, participant, http.MethodGet, "/api/tasks/x/submissions", "", "id", taskIDStr)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "proctoring_required" {
		t.Fatalf("submissions without media: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleRun, participant, http.MethodPost, "/api/tasks/x/run",
		jsonBody(t, map[string]any{"answer": "SELECT 1"}), "id", taskIDStr)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "proctoring_required" {
		t.Fatalf("run without media: status %d, body %s", rec.Code, rec.Body.String())
	}

	// A valid snapshot proves that capture started and opens the tasks.
	dataURL := testJPEGDataURL(t, 64, 48)
	rec = invokeHandler(s.handleProctorSnapshot, participant, http.MethodPost, "/api/contests/x/proctor/snapshots",
		jsonBody(t, map[string]any{"image": dataURL}), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot upload: status %d, body %s", rec.Code, rec.Body.String())
	}
	var snapOut struct {
		ID        int64 `json:"id"`
		Duplicate bool  `json:"duplicate"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snapOut); err != nil || snapOut.ID == 0 || snapOut.Duplicate {
		t.Fatalf("snapshot response: %v, body %s", err, rec.Body.String())
	}
	var relPath string
	var snapBytes int64
	if err := pool.QueryRow(ctx, "SELECT path, bytes FROM proctor_snapshots WHERE id = $1", snapOut.ID).Scan(&relPath, &snapBytes); err != nil {
		t.Fatalf("read snapshot path: %v", err)
	}
	fullPath := filepath.Join(s.cfg.ProctoringDir, filepath.FromSlash(relPath))
	if st, err := os.Stat(fullPath); err != nil || st.Size() == 0 {
		t.Fatalf("snapshot file %q: stat=%v err=%v", fullPath, st, err)
	}
	rec = invokeHandler(s.handleProctorSnapshotImage, admin, http.MethodGet, "/api/proctor/snapshots/x", "",
		"id", strconv.FormatInt(snapOut.ID, 10))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Body.Len() == 0 {
		t.Fatalf("snapshot image: status %d, type %q, bytes %d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("snapshot Cache-Control %q", cc)
	}

	// Now tasks and submissions open.
	rec = invokeHandler(s.handleContest, participant, http.MethodGet, "/api/contests/x?tasks=1", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("contest with proctoring: status %d, body %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &contestResp); err != nil {
		t.Fatalf("decode contest response: %v", err)
	}
	if contestResp.ProctoringRequired || len(contestResp.Tasks) != 1 {
		t.Fatalf("tasks after snapshot: required=%v tasks=%d", contestResp.ProctoringRequired, len(contestResp.Tasks))
	}
	rec = invokeHandler(s.handleMySubmissions, participant, http.MethodGet, "/api/tasks/x/submissions", "", "id", taskIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("submissions with proctoring: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleRun, participant, http.MethodPost, "/api/tasks/x/run",
		jsonBody(t, map[string]any{"answer": "SELECT 1"}), "id", taskIDStr)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "dbms_unavailable" {
		t.Fatalf("run with proctoring: status %d, body %s", rec.Code, rec.Body.String())
	}

	// A heartbeat cannot keep access alive after media stopped arriving.
	if _, err := pool.Exec(ctx,
		"UPDATE proctor_sessions SET media_at = now() - interval '2 minutes' WHERE id = $1", started.SessionID); err != nil {
		t.Fatal(err)
	}
	resetProctorLimiter(s)
	rec = invokeHandler(s.handleProctorHeartbeat, participant, http.MethodPost, "/api/contests/x/proctor/heartbeat", `{}`, "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("heartbeat with stale media: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleContest, participant, http.MethodGet, "/api/contests/x?tasks=1", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("contest with stale media: status %d, body %s", rec.Code, rec.Body.String())
	}
	contestResp.Tasks = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &contestResp); err != nil {
		t.Fatalf("decode contest response: %v", err)
	}
	if !contestResp.ProctoringRequired || len(contestResp.Tasks) != 0 {
		t.Fatalf("tasks with stale media: required=%v tasks=%d", contestResp.ProctoringRequired, len(contestResp.Tasks))
	}
	rec = invokeHandler(s.handleMySubmissions, participant, http.MethodGet, "/api/tasks/x/submissions", "", "id", taskIDStr)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "proctoring_required" {
		t.Fatalf("submissions with stale media: status %d, body %s", rec.Code, rec.Body.String())
	}
	// Restore fresh media for the rest of the flow.
	if _, err := pool.Exec(ctx, "UPDATE proctor_sessions SET media_at = now() WHERE id = $1", started.SessionID); err != nil {
		t.Fatal(err)
	}

	// A stop during the running contest raises an alert even if the client
	// claims the contest is finished.
	rec = invokeHandler(s.handleProctorStop, participant, http.MethodPost, "/api/contests/x/proctor/stop",
		jsonBody(t, map[string]any{"reason": "contest_finished"}), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("stop: status %d, body %s", rec.Code, rec.Body.String())
	}
	var eventKind, eventDetail string
	if err := pool.QueryRow(ctx,
		"SELECT kind, detail FROM proctor_events WHERE session_id = $1 ORDER BY id DESC LIMIT 1", started.SessionID).
		Scan(&eventKind, &eventDetail); err != nil || eventKind != "screen_stopped" || eventDetail != "screen_stopped" {
		t.Fatalf("stop event: kind=%q detail=%q err=%v", eventKind, eventDetail, err)
	}
	resetProctorLimiter(s)
	rec = invokeHandler(s.handleProctorHeartbeat, participant, http.MethodPost, "/api/contests/x/proctor/heartbeat", `{}`, "id", contestIDStr)
	if rec.Code != http.StatusConflict || responseError(t, rec) != "proctor_inactive" {
		t.Fatalf("heartbeat after stop: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleProctorSnapshot, participant, http.MethodPost, "/api/contests/x/proctor/snapshots",
		jsonBody(t, map[string]any{"image": dataURL}), "id", contestIDStr)
	if rec.Code != http.StatusConflict || responseError(t, rec) != "proctor_inactive" {
		t.Fatalf("snapshot after stop: status %d, body %s", rec.Code, rec.Body.String())
	}

	// Staff see the session and the unacknowledged alert, then acknowledge it.
	rec = invokeHandler(s.handleProctorOverview, admin, http.MethodGet, "/api/contests/x/proctor", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview: status %d, body %s", rec.Code, rec.Body.String())
	}
	var overview struct {
		Sessions    []proctorSessionDTO `json:"sessions"`
		UnackAlerts int                 `json:"unackAlerts"`
		Storage     struct {
			Snapshots int   `json:"snapshots"`
			Bytes     int64 `json:"bytes"`
		} `json:"storage"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if len(overview.Sessions) != 1 || overview.UnackAlerts != 1 {
		t.Fatalf("overview sessions=%d alerts=%d", len(overview.Sessions), overview.UnackAlerts)
	}
	if overview.Storage.Snapshots != 1 || overview.Storage.Bytes != snapBytes {
		t.Fatalf("overview storage = %+v, want snapshots=1 bytes=%d", overview.Storage, snapBytes)
	}
	row := overview.Sessions[0]
	if row.Status != "stopped" || row.StopCount != 1 || row.SnapshotCount != 1 || row.SnapshotBytes != snapBytes || row.UnackAlerts != 1 {
		t.Fatalf("overview session row: %+v", row)
	}
	rec = invokeHandler(s.handleProctorSession, admin, http.MethodGet, "/api/contests/x/proctor/y", "",
		"id", contestIDStr, "sessionId", strconv.FormatInt(started.SessionID, 10))
	if rec.Code != http.StatusOK {
		t.Fatalf("session detail: status %d, body %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Session   proctorSessionDTO    `json:"session"`
		Events    []proctorEventDTO    `json:"events"`
		Snapshots []proctorSnapshotDTO `json:"snapshots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil || len(detail.Events) < 2 || len(detail.Snapshots) != 1 {
		t.Fatalf("session detail: %v, events=%d snapshots=%d", err, len(detail.Events), len(detail.Snapshots))
	}
	if detail.Session.SnapshotBytes != snapBytes {
		t.Fatalf("session detail snapshot bytes = %d, want %d", detail.Session.SnapshotBytes, snapBytes)
	}
	// A session of another contest is not exposed through this contest.
	rec = invokeHandler(s.handleProctorSession, admin, http.MethodGet, "/api/contests/x/proctor/y", "",
		"id", strconv.FormatInt(defaultCreated.ID, 10), "sessionId", strconv.FormatInt(started.SessionID, 10))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign session detail: status %d, want 404", rec.Code)
	}
	rec = invokeHandler(s.handleProctorAlerts, admin, http.MethodGet, "/api/proctor/alerts", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("alerts: status %d, body %s", rec.Code, rec.Body.String())
	}
	var alerts []proctorAlertDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &alerts); err != nil || len(alerts) == 0 {
		t.Fatalf("alerts: %v, body %s", err, rec.Body.String())
	}
	rec = invokeHandler(s.handleProctorAck, admin, http.MethodPost, "/api/contests/x/proctor/ack", `{}`, "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("ack: status %d, body %s", rec.Code, rec.Body.String())
	}
	var ackOut struct {
		Updated int64 `json:"updated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ackOut); err != nil || ackOut.Updated == 0 {
		t.Fatalf("ack response: %v, body %s", err, rec.Body.String())
	}
	rec = invokeHandler(s.handleProctorAlerts, admin, http.MethodGet, "/api/proctor/alerts", "")
	alerts = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &alerts); err != nil {
		t.Fatalf("decode alerts after ack: %v", err)
	}
	for _, a := range alerts {
		if a.ContestID == contestID {
			t.Fatalf("alert of acknowledged contest still listed: %+v", a)
		}
	}

	// Resuming starts the same session again and records the event.
	resetProctorLimiter(s)
	rec = invokeHandler(s.handleProctorStart, participant, http.MethodPost, "/api/contests/x/proctor/start",
		jsonBody(t, map[string]any{"consent": true}), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("resume: status %d, body %s", rec.Code, rec.Body.String())
	}
	var resumed struct {
		SessionID int64 `json:"sessionId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resumed)
	if resumed.SessionID != started.SessionID {
		t.Fatalf("resumed session %d, want %d", resumed.SessionID, started.SessionID)
	}
	if err := pool.QueryRow(ctx,
		"SELECT kind FROM proctor_events WHERE session_id = $1 ORDER BY id DESC LIMIT 1", started.SessionID).
		Scan(&eventKind); err != nil || eventKind != "screen_resumed" {
		t.Fatalf("resume event: kind=%q err=%v", eventKind, err)
	}

	// Deleting the contest removes its snapshot files from disk.
	rec = invokeHandler(s.handleContestDelete, admin, http.MethodDelete, "/api/admin/contests/x", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete contest: status %d, body %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(s.cfg.ProctoringDir, contestIDStr)); !os.IsNotExist(err) {
		t.Fatalf("contest proctoring directory still exists after delete: %v", err)
	}
}

func TestAdminProctorStorageAndClearIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	s.cfg = &config.Config{ProctoringDir: t.TempDir(), ProctoringRetentionDays: 3}
	ctx := context.Background()

	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Email: prefix + "-admin@example.test", Role: RoleAdmin}
	p1ID := insertVariantUser(t, ctx, pool, prefix+"-p1@example.test", RoleParticipant, "Первый")
	p2ID := insertVariantUser(t, ctx, pool, prefix+"-p2@example.test", RoleParticipant, "Второй")

	insertContest := func(title string) int64 {
		var id int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO contests (title, description, starts_at, ends_at, is_published, proctoring_enabled, proctoring_interval_sec)
			 VALUES ($1, '', now() - interval '1 hour', now() + interval '1 hour', true, true, 25) RETURNING id`, title).Scan(&id); err != nil {
			t.Fatalf("insert contest: %v", err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE id = $1", id) })
		return id
	}
	c1 := insertContest(prefix + "-one")
	c2 := insertContest(prefix + "-two")

	insertSession := func(contestID, userID int64) int64 {
		var id int64
		if err := pool.QueryRow(ctx,
			"INSERT INTO proctor_sessions (contest_id, user_id) VALUES ($1, $2) RETURNING id", contestID, userID).Scan(&id); err != nil {
			t.Fatalf("insert proctor session: %v", err)
		}
		return id
	}
	insertSnapshot := func(contestID, userID, sessionID int64, size int) (int64, string) {
		var id int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO proctor_snapshots (session_id, contest_id, user_id, width, height, bytes, sha256, path)
			 VALUES ($1, $2, $3, 10, 10, $4, $5, '') RETURNING id`,
			sessionID, contestID, userID, size, make([]byte, 32)).Scan(&id); err != nil {
			t.Fatalf("insert proctor snapshot: %v", err)
		}
		rel := filepath.ToSlash(filepath.Join(
			strconv.FormatInt(contestID, 10), strconv.FormatInt(userID, 10),
			strconv.FormatInt(sessionID, 10), strconv.FormatInt(id, 10)+".jpg",
		))
		full := filepath.Join(s.cfg.ProctoringDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatalf("mkdir snapshot: %v", err)
		}
		if err := os.WriteFile(full, bytes.Repeat([]byte{1}, size), 0o600); err != nil {
			t.Fatalf("write snapshot: %v", err)
		}
		if _, err := pool.Exec(ctx, "UPDATE proctor_snapshots SET path = $2 WHERE id = $1", id, rel); err != nil {
			t.Fatalf("update snapshot path: %v", err)
		}
		return id, full
	}

	s1 := insertSession(c1, p1ID)
	insertSnapshot(c1, p1ID, s1, 100)
	insertSnapshot(c1, p1ID, s1, 200)
	s2 := insertSession(c2, p1ID)
	insertSnapshot(c2, p1ID, s2, 50)
	s3 := insertSession(c1, p2ID)
	insertSnapshot(c1, p2ID, s3, 300)

	// Global storage statistics sum snapshots by user across contests.
	rec := invokeHandler(s.handleAdminProctorStorage, admin, http.MethodGet, "/api/admin/proctoring/storage", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("storage: status %d, body %s", rec.Code, rec.Body.String())
	}
	var storage struct {
		Snapshots int                     `json:"snapshots"`
		Bytes     int64                   `json:"bytes"`
		Users     []proctorStorageUserDTO `json:"users"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &storage); err != nil {
		t.Fatalf("decode storage: %v", err)
	}
	if storage.Snapshots != 4 || storage.Bytes != 650 || len(storage.Users) != 2 {
		t.Fatalf("storage = %+v, want snapshots=4 bytes=650 users=2", storage)
	}
	byUser := map[int64]proctorStorageUserDTO{}
	for _, u := range storage.Users {
		byUser[u.UserID] = u
	}
	if u := byUser[p1ID]; u.Snapshots != 3 || u.Bytes != 350 {
		t.Fatalf("p1 storage = %+v, want snapshots=3 bytes=350", u)
	}
	if u := byUser[p2ID]; u.Snapshots != 1 || u.Bytes != 300 {
		t.Fatalf("p2 storage = %+v, want snapshots=1 bytes=300", u)
	}

	// Clearing one contest removes its files and snapshot rows but keeps sessions.
	rec = invokeHandler(s.handleAdminProctorClearContest, admin, http.MethodDelete,
		"/api/admin/contests/x/proctor/snapshots", "", "id", strconv.FormatInt(c1, 10))
	if rec.Code != http.StatusOK {
		t.Fatalf("clear contest snapshots: status %d, body %s", rec.Code, rec.Body.String())
	}
	var cleared struct {
		Deleted int   `json:"deleted"`
		Bytes   int64 `json:"bytes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cleared); err != nil || cleared.Deleted != 3 || cleared.Bytes != 600 {
		t.Fatalf("clear contest response = %+v, err %v", cleared, err)
	}
	if _, err := os.Stat(filepath.Join(s.cfg.ProctoringDir, strconv.FormatInt(c1, 10))); !os.IsNotExist(err) {
		t.Fatalf("contest snapshot directory still exists: %v", err)
	}
	var contestsSnapshots, contestSessions int
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM proctor_snapshots WHERE contest_id = $1", c1).Scan(&contestsSnapshots)
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM proctor_sessions WHERE contest_id = $1", c1).Scan(&contestSessions)
	if contestsSnapshots != 0 || contestSessions != 2 {
		t.Fatalf("after contest clear: snapshots=%d sessions=%d", contestsSnapshots, contestSessions)
	}
	rec = invokeHandler(s.handleAdminProctorClearContest, admin, http.MethodDelete,
		"/api/admin/contests/x/proctor/snapshots", "", "id", "999999999")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("clear missing contest: status %d, want 404", rec.Code)
	}

	// Only the other contest's snapshot remains; global clear removes it too.
	rec = invokeHandler(s.handleAdminProctorStorage, admin, http.MethodGet, "/api/admin/proctoring/storage", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &storage); err != nil || storage.Snapshots != 1 || storage.Bytes != 50 || len(storage.Users) != 1 || storage.Users[0].UserID != p1ID {
		t.Fatalf("storage after contest clear = %+v, err %v", storage, err)
	}
	rec = invokeHandler(s.handleAdminProctorClearAll, admin, http.MethodDelete, "/api/admin/proctoring/snapshots", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("clear all snapshots: status %d, body %s", rec.Code, rec.Body.String())
	}
	cleared = struct {
		Deleted int   `json:"deleted"`
		Bytes   int64 `json:"bytes"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &cleared); err != nil || cleared.Deleted != 1 || cleared.Bytes != 50 {
		t.Fatalf("clear all response = %+v, err %v", cleared, err)
	}
	if _, err := os.Stat(s.cfg.ProctoringDir); err != nil {
		t.Fatalf("proctoring root missing after clear: %v", err)
	}
	var remaining int
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM proctor_snapshots").Scan(&remaining)
	if remaining != 0 {
		t.Fatalf("snapshots remaining after clear all: %d", remaining)
	}
	rec = invokeHandler(s.handleAdminProctorStorage, admin, http.MethodGet, "/api/admin/proctoring/storage", "")
	storage.Users = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &storage); err != nil || storage.Snapshots != 0 || storage.Bytes != 0 || len(storage.Users) != 0 {
		t.Fatalf("storage after clear all = %+v, err %v", storage, err)
	}
}

func TestProctorRetentionSettingIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	s.cfg = &config.Config{ProctoringDir: t.TempDir(), ProctoringRetentionDays: 3}
	ctx := context.Background()
	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Role: RoleAdmin}
	_, _ = pool.Exec(ctx, "DELETE FROM settings WHERE key = $1", proctorRetentionKey)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM settings WHERE key = $1", proctorRetentionKey)
	})

	if got := s.proctorRetentionDays(); got != 3 {
		t.Fatalf("default retention = %d, want 3", got)
	}
	rec := invokeHandler(s.handleProctorRetentionSave, admin, http.MethodPut,
		"/api/admin/proctoring/retention", jsonBody(t, map[string]any{"days": 7}))
	if rec.Code != http.StatusOK {
		t.Fatalf("save retention: status %d, body %s", rec.Code, rec.Body.String())
	}
	var state struct {
		Days        int  `json:"days"`
		DefaultDays int  `json:"defaultDays"`
		Saved       bool `json:"saved"`
		MinDays     int  `json:"minDays"`
		MaxDays     int  `json:"maxDays"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil || state.Days != 7 || state.DefaultDays != 3 ||
		!state.Saved || state.MinDays != 1 || state.MaxDays != 365 {
		t.Fatalf("save retention response = %+v, err %v", state, err)
	}
	if got := s.proctorRetentionDays(); got != 7 {
		t.Fatalf("retention in memory = %d, want 7", got)
	}
	// The value survives a restart: reset the in-memory value and load it from settings.
	s.proctorRetention.Store(0)
	if err := s.loadProctorRetention(ctx); err != nil || s.proctorRetentionDays() != 7 {
		t.Fatalf("reload retention: days=%d err=%v", s.proctorRetentionDays(), err)
	}
	for _, body := range []string{`{"days":0}`, `{"days":366}`, `{"days":-1}`} {
		rec = invokeHandler(s.handleProctorRetentionSave, admin, http.MethodPut, "/api/admin/proctoring/retention", body)
		if rec.Code != http.StatusBadRequest || responseError(t, rec) != "invalid_proctor_retention" {
			t.Errorf("invalid retention %s: status %d body %s", body, rec.Code, rec.Body.String())
		}
	}
	rec = invokeHandler(s.handleProctorRetentionReset, admin, http.MethodDelete, "/api/admin/proctoring/retention", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("reset retention: status %d, body %s", rec.Code, rec.Body.String())
	}
	state = struct {
		Days        int  `json:"days"`
		DefaultDays int  `json:"defaultDays"`
		Saved       bool `json:"saved"`
		MinDays     int  `json:"minDays"`
		MaxDays     int  `json:"maxDays"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil || state.Days != 3 || state.Saved {
		t.Fatalf("reset retention response = %+v, err %v", state, err)
	}
	if got := s.proctorRetentionDays(); got != 3 {
		t.Fatalf("retention after reset = %d, want 3", got)
	}
	var saved bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM settings WHERE key = $1)", proctorRetentionKey).Scan(&saved); err != nil || saved {
		t.Fatalf("retention setting still saved: exists=%v err=%v", saved, err)
	}
}

func TestSchemaImageRequiresProctoringSessionIntegration(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	prefix := "proctor-schema-test-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	s := &Server{db: pool}
	var schemaID, contestID, userID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO db_schemas (name, diagram_type, diagram_image, diagram_mime)
		 VALUES ($1, 'image', $2, 'image/png') RETURNING id`, prefix, []byte("diagram")).Scan(&schemaID); err != nil {
		t.Fatalf("insert schema: %v", err)
	}
	userID = insertVariantUser(t, ctx, pool, prefix+"-student@example.test", RoleParticipant, "Студент")
	if err := pool.QueryRow(ctx,
		`INSERT INTO contests (title, schema_id, starts_at, ends_at, is_published, proctoring_enabled)
		 VALUES ($1, $2, now() - interval '1 hour', now() + interval '1 hour', true, true) RETURNING id`,
		prefix, schemaID).Scan(&contestID); err != nil {
		t.Fatalf("insert contest: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE id = $1", contestID)
		_, _ = pool.Exec(context.Background(), "DELETE FROM db_schemas WHERE id = $1", schemaID)
		_, _ = pool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", userID)
	})
	participant := &User{ID: userID, Role: RoleParticipant}
	request := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/schemas/x/image", nil)
		req.SetPathValue("id", strconv.FormatInt(schemaID, 10))
		s.handleSchemaImage(rec, req, participant)
		return rec
	}
	if rec := request(); rec.Code != http.StatusNotFound {
		t.Fatalf("schema image without proctoring: status %d, body %s", rec.Code, rec.Body.String())
	}
	var sessionID int64
	if err := pool.QueryRow(ctx,
		"INSERT INTO proctor_sessions (contest_id, user_id) VALUES ($1, $2) RETURNING id", contestID, userID).
		Scan(&sessionID); err != nil {
		t.Fatalf("insert session: %v", err)
	}
	// A session record alone is not enough: valid media must have arrived.
	if rec := request(); rec.Code != http.StatusNotFound {
		t.Fatalf("schema image with active session but no media: status %d, body %s", rec.Code, rec.Body.String())
	}
	if _, err := pool.Exec(ctx, "UPDATE proctor_sessions SET media_at = now() WHERE id = $1", sessionID); err != nil {
		t.Fatal(err)
	}
	if rec := request(); rec.Code != http.StatusOK {
		t.Fatalf("schema image with active proctoring and media: status %d, body %s", rec.Code, rec.Body.String())
	}
	// A session whose media is older than the allowed window is not active.
	if _, err := pool.Exec(ctx,
		"UPDATE proctor_sessions SET media_at = now() - interval '2 minutes' WHERE id = $1", sessionID); err != nil {
		t.Fatal(err)
	}
	if rec := request(); rec.Code != http.StatusNotFound {
		t.Fatalf("schema image with stale media: status %d, body %s", rec.Code, rec.Body.String())
	}
	if _, err := pool.Exec(ctx, "UPDATE proctor_sessions SET media_at = now() WHERE id = $1", sessionID); err != nil {
		t.Fatal(err)
	}
	// A session whose heartbeat is older than the stale limit is not active.
	if _, err := pool.Exec(ctx,
		"UPDATE proctor_sessions SET last_seen_at = now() - interval '2 minutes' WHERE id = $1", sessionID); err != nil {
		t.Fatal(err)
	}
	if rec := request(); rec.Code != http.StatusNotFound {
		t.Fatalf("schema image with stale proctoring: status %d, body %s", rec.Code, rec.Body.String())
	}
}

func TestProctoringRetentionAndStaleSweepIntegration(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	prefix := "proctor-retention-test-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	root := t.TempDir()
	s := &Server{db: pool, cfg: &config.Config{ProctoringDir: root, ProctoringRetentionDays: 3}}
	userID := insertVariantUser(t, ctx, pool, prefix+"-student@example.test", RoleParticipant, "Студент")
	participant := &User{ID: userID}
	_ = participant

	insertContest := func(suffix string, starts, ends string, proctoring bool) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO contests (title, starts_at, ends_at, is_published, proctoring_enabled)
			 VALUES ($1, now() + $2::interval, now() + $3::interval, true, $4) RETURNING id`,
			prefix+"-"+suffix, starts, ends, proctoring).Scan(&id); err != nil {
			t.Fatalf("insert contest %s: %v", suffix, err)
		}
		return id
	}
	oldContest := insertContest("old", "-5 days", "-4 days", true)
	recentContest := insertContest("recent", "-1 day", "-1 hour", true)
	runningContest := insertContest("running", "-1 hour", "1 hour", true)
	endedContest := insertContest("ended", "-2 hours", "-1 hour", true)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE title LIKE $1", prefix+"%")
		_, _ = pool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", userID)
	})

	var oldSession, recentSession, staleRunning, silentEnded int64
	if err := pool.QueryRow(ctx, "INSERT INTO proctor_sessions (contest_id, user_id) VALUES ($1, $2) RETURNING id", oldContest, userID).Scan(&oldSession); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO proctor_sessions (contest_id, user_id) VALUES ($1, $2) RETURNING id", recentContest, userID).Scan(&recentSession); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO proctor_sessions (contest_id, user_id) VALUES ($1, $2) RETURNING id", runningContest, userID).Scan(&staleRunning); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO proctor_sessions (contest_id, user_id) VALUES ($1, $2) RETURNING id", endedContest, userID).Scan(&silentEnded); err != nil {
		t.Fatal(err)
	}
	oldDir := s.proctorContestDir(oldContest)
	if err := os.MkdirAll(filepath.Join(oldDir, "1", "1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "1", "1", "1.jpg"), []byte("jpeg"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		"INSERT INTO proctor_snapshots (session_id, contest_id, user_id, width, height, bytes, sha256, path) VALUES ($1, $2, $3, 10, 10, 4, $4, $5)",
		oldSession, oldContest, userID, []byte("hash"), filepath.ToSlash(filepath.Join(strconv.FormatInt(oldContest, 10), "1", "1", "1.jpg"))); err != nil {
		t.Fatal(err)
	}

	// Sweep closes stale running sessions with an alert, and closed contests quietly.
	if _, err := pool.Exec(ctx, "UPDATE proctor_sessions SET last_seen_at = now() - interval '2 minutes' WHERE id IN ($1, $2)", staleRunning, silentEnded); err != nil {
		t.Fatal(err)
	}
	if err := s.sweepStaleProctorSessions(ctx); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	var endedAt *time.Time
	var stopCount int
	var kind, detail string
	if err := pool.QueryRow(ctx, "SELECT ended_at, stop_count FROM proctor_sessions WHERE id = $1", staleRunning).Scan(&endedAt, &stopCount); err != nil || endedAt == nil || stopCount != 1 {
		t.Fatalf("stale running session: ended=%v stops=%d err=%v", endedAt, stopCount, err)
	}
	if err := pool.QueryRow(ctx, "SELECT kind, detail FROM proctor_events WHERE session_id = $1 ORDER BY id DESC LIMIT 1", staleRunning).Scan(&kind, &detail); err != nil || kind != "screen_stopped" || detail != "heartbeat_lost" {
		t.Fatalf("stale running event: kind=%q detail=%q err=%v", kind, detail, err)
	}
	if err := pool.QueryRow(ctx, "SELECT ended_at, stop_count FROM proctor_sessions WHERE id = $1", silentEnded).Scan(&endedAt, &stopCount); err != nil || endedAt == nil || stopCount != 0 {
		t.Fatalf("silent ended session: ended=%v stops=%d err=%v", endedAt, stopCount, err)
	}
	if err := pool.QueryRow(ctx, "SELECT kind, detail FROM proctor_events WHERE session_id = $1 ORDER BY id DESC LIMIT 1", silentEnded).Scan(&kind, &detail); err != nil || kind != "session_ended" || detail != "contest_finished" {
		t.Fatalf("silent ended event: kind=%q detail=%q err=%v", kind, detail, err)
	}
	fresh, err := s.hasFreshProctorSession(ctx, runningContest, userID)
	if err != nil || fresh {
		t.Fatalf("ended running session is fresh=%v err=%v", fresh, err)
	}

	// Retention removes only the contest that ended more than three days ago.
	if err := s.purgeExpiredProctoring(ctx); err != nil {
		t.Fatalf("purge: %v", err)
	}
	var oldSessions, recentSessions int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM proctor_sessions WHERE contest_id = $1", oldContest).Scan(&oldSessions); err != nil || oldSessions != 0 {
		t.Fatalf("old sessions left: %d, err %v", oldSessions, err)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("old contest files left: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM proctor_sessions WHERE contest_id = $1", recentContest).Scan(&recentSessions); err != nil || recentSessions != 1 {
		t.Fatalf("recent sessions = %d, err %v; want 1", recentSessions, err)
	}
}
