package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"sqlcontest/internal/config"
)

func TestContestFinishBlocksTasksAndStopsProctoringQuietly(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	s.cfg = &config.Config{ProctoringDir: t.TempDir()}
	l := limits{QueryTimeoutMs: 5000, ScriptTimeoutMs: 15000, MaxRows: 1000, RunIntervalMs: 1000, SubmitIntervalMs: 1000, MaxConns: map[string]int64{}}
	s.lim.Store(&l)
	s.submitting = busySet{m: map[int64]bool{}}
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
	rec := invokeHandler(s.handleContestSave, admin, http.MethodPost, "/api/admin/contests", jsonBody(t, map[string]any{
		"kind": "olympiad", "title": prefix + "-finish", "description": "",
		"startsAt": now.Add(-time.Hour).Format(time.RFC3339), "endsAt": now.Add(time.Hour).Format(time.RFC3339),
		"isPublished": true, "proctoringEnabled": true, "proctoringIntervalSec": 10,
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("create contest: status %d, body %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
		t.Fatalf("decode created contest: %v, body %s", err, rec.Body.String())
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM contests WHERE id = $1", created.ID)
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id IN ($1, $2)", adminID, participantID)
	})
	contest := strconv.FormatInt(created.ID, 10)

	rec = invokeHandler(s.handleTaskSave, admin, http.MethodPost, "/api/admin/contests/x/tasks",
		jsonBody(t, map[string]any{"title": prefix + "-task", "statement": "Условие", "points": 5, "kind": "text"}),
		"id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("create task: status %d, body %s", rec.Code, rec.Body.String())
	}
	var task struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &task); err != nil || task.ID == 0 {
		t.Fatalf("decode task: %v, body %s", err, rec.Body.String())
	}
	taskID := strconv.FormatInt(task.ID, 10)

	rec = invokeHandler(s.handleProctorStart, participant, http.MethodPost, "/api/contests/x/proctor/start",
		jsonBody(t, map[string]any{"consent": true}), "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("proctor start: status %d, body %s", rec.Code, rec.Body.String())
	}
	var started struct {
		SessionID int64 `json:"sessionId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || started.SessionID == 0 {
		t.Fatalf("decode proctor start: %v, body %s", err, rec.Body.String())
	}
	rec = invokeHandler(s.handleProctorSnapshot, participant, http.MethodPost, "/api/contests/x/proctor/snapshots",
		jsonBody(t, map[string]any{"image": testJPEGDataURL(t, 64, 48)}), "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot upload: status %d, body %s", rec.Code, rec.Body.String())
	}

	// Before finishing, the participant can work with the task.
	rec = invokeHandler(s.handleSubmit, participant, http.MethodPost, "/api/tasks/x/submit",
		jsonBody(t, map[string]any{"answer": "ответ"}), "id", taskID)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit before finish: status %d, body %s", rec.Code, rec.Body.String())
	}

	rec = invokeHandler(s.handleContestFinish, admin, http.MethodPost, "/api/contests/x/finish", `{}`, "id", contest)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "participants_only" {
		t.Fatalf("staff finish: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleContestFinish, participant, http.MethodPost, "/api/contests/x/finish", `{}`, "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("finish: status %d, body %s", rec.Code, rec.Body.String())
	}

	// The proctor session is closed without a stop counter or an alert event.
	var ended bool
	var stopCount int
	var eventKind, eventDetail string
	if err := pool.QueryRow(ctx,
		`SELECT ended_at IS NOT NULL, stop_count FROM proctor_sessions WHERE id = $1`, started.SessionID).
		Scan(&ended, &stopCount); err != nil {
		t.Fatal(err)
	}
	if !ended || stopCount != 0 {
		t.Fatalf("proctor session after finish: ended=%v stopCount=%d", ended, stopCount)
	}
	if err := pool.QueryRow(ctx,
		`SELECT kind, detail FROM proctor_events WHERE session_id = $1 ORDER BY id DESC LIMIT 1`, started.SessionID).
		Scan(&eventKind, &eventDetail); err != nil || eventKind != "session_ended" || eventDetail != "participant_finished" {
		t.Fatalf("finish event: kind=%q detail=%q err=%v", eventKind, eventDetail, err)
	}
	var stoppedEvents int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM proctor_events WHERE session_id = $1 AND kind = 'screen_stopped'`, started.SessionID).
		Scan(&stoppedEvents); err != nil || stoppedEvents != 0 {
		t.Fatalf("screen_stopped events after finish = %d, err = %v", stoppedEvents, err)
	}
	rec = invokeHandler(s.handleProctorOverview, admin, http.MethodGet, "/api/contests/x/proctor", "", "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview: status %d, body %s", rec.Code, rec.Body.String())
	}
	var overview struct {
		Sessions    []proctorSessionDTO `json:"sessions"`
		UnackAlerts int                 `json:"unackAlerts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil || len(overview.Sessions) != 1 || overview.UnackAlerts != 0 || overview.Sessions[0].StopCount != 0 || overview.Sessions[0].Status != "stopped" {
		t.Fatalf("overview after finish: %+v, err=%v", overview, err)
	}

	// Finishing again is idempotent; tasks and actions are closed for the participant.
	rec = invokeHandler(s.handleContestFinish, participant, http.MethodPost, "/api/contests/x/finish", `{}`, "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("repeat finish: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleContest, participant, http.MethodGet, "/api/contests/x?tasks=1", "", "id", contest)
	if rec.Code != http.StatusOK {
		t.Fatalf("contest after finish: status %d, body %s", rec.Code, rec.Body.String())
	}
	var contestResp struct {
		ParticipationFinished bool              `json:"participationFinished"`
		ProctoringRequired    bool              `json:"proctoringRequired"`
		Tasks                 []json.RawMessage `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &contestResp); err != nil {
		t.Fatalf("decode contest after finish: %v", err)
	}
	if !contestResp.ParticipationFinished || contestResp.ProctoringRequired || len(contestResp.Tasks) != 0 {
		t.Fatalf("contest after finish: %+v", contestResp)
	}
	rec = invokeHandler(s.handleSubmit, participant, http.MethodPost, "/api/tasks/x/submit",
		jsonBody(t, map[string]any{"answer": "ещё ответ"}), "id", taskID)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "participation_finished" {
		t.Fatalf("submit after finish: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleRun, participant, http.MethodPost, "/api/tasks/x/run",
		jsonBody(t, map[string]any{"answer": "SELECT 1"}), "id", taskID)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "participation_finished" {
		t.Fatalf("run after finish: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleProctorStart, participant, http.MethodPost, "/api/contests/x/proctor/start",
		jsonBody(t, map[string]any{"consent": true}), "id", contest)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "participation_finished" {
		t.Fatalf("proctor start after finish: status %d, body %s", rec.Code, rec.Body.String())
	}

	// Staff still see the tasks and the participant's submitted work.
	rec = invokeHandler(s.handleContest, admin, http.MethodGet, "/api/contests/x?tasks=1", "", "id", contest)
	var staffResp struct {
		Tasks []json.RawMessage `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &staffResp); err != nil || len(staffResp.Tasks) != 1 {
		t.Fatalf("staff tasks after finish: %+v, err=%v", staffResp, err)
	}
	var submissions int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM submissions WHERE task_id = $1 AND user_id = $2", task.ID, participantID).Scan(&submissions); err != nil || submissions != 1 {
		t.Fatalf("submissions after finish = %d, err = %v", submissions, err)
	}
}
