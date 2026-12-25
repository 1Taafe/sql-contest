package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
)

func TestResetParticipantResultsIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	ctx := context.Background()
	observerID := insertVariantUser(t, ctx, pool, prefix+"-observer@example.test", RoleObserver, "Наблюдатель")
	targetID := insertVariantUser(t, ctx, pool, prefix+"-target@example.test", RoleParticipant, "Цель")
	otherID := insertVariantUser(t, ctx, pool, prefix+"-other@example.test", RoleParticipant, "Другой")
	observer := &User{ID: observerID, Role: RoleObserver}
	target := &User{ID: targetID, Role: RoleParticipant}

	var contestID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO contests (title, description, starts_at, ends_at, is_published)
		 VALUES ($1, '', now() - interval '1 hour', now() + interval '1 hour', true) RETURNING id`,
		prefix+"-contest").Scan(&contestID); err != nil {
		t.Fatalf("insert contest: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE id = $1", contestID) })
	var taskID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO tasks (contest_id, title, statement, kind, points)
		 VALUES ($1, 'task', 'statement', 'text', 10) RETURNING id`, contestID).Scan(&taskID); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	for _, uid := range []int64{targetID, targetID, otherID} {
		if _, err := pool.Exec(ctx,
			`INSERT INTO submissions (contest_id, task_id, user_id, answer, status, score)
			 VALUES ($1, $2, $3, 'answer', 'pending', 0)`, contestID, taskID, uid); err != nil {
			t.Fatalf("insert submission: %v", err)
		}
	}
	for _, uid := range []int64{targetID, otherID} {
		if _, err := pool.Exec(ctx,
			`INSERT INTO results (contest_id, user_id, task_id, auto_score, manual_score, comment)
			 VALUES ($1, $2, $3, 4, 5, 'comment')`, contestID, uid, taskID); err != nil {
			t.Fatalf("insert result: %v", err)
		}
	}
	contestIDStr, taskIDStr := strconv.FormatInt(contestID, 10), strconv.FormatInt(taskID, 10)
	targetIDStr := strconv.FormatInt(targetID, 10)
	const message = "Результаты обнулены, участие завершено"

	rec := invokeHandler(s.handleResetParticipantResults, observer, http.MethodPost,
		"/api/contests/x/results/y/reset", jsonBody(t, map[string]any{"message": "   "}), "id", contestIDStr, "userId", targetIDStr)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "reset_message_required" {
		t.Fatalf("empty reset message: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleResetParticipantResults, observer, http.MethodPost,
		"/api/contests/x/results/y/reset", jsonBody(t, map[string]any{"message": message}),
		"id", contestIDStr, "userId", targetIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("reset: status %d, body %s", rec.Code, rec.Body.String())
	}
	var reset struct {
		OK            bool  `json:"ok"`
		ZeroedResults int64 `json:"zeroedResults"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reset); err != nil || !reset.OK || reset.ZeroedResults != 1 {
		t.Fatalf("reset response = %+v, err %v", reset, err)
	}

	// Submissions and results are kept: results are zeroed with the comment.
	var targetSubs, otherSubs, targetResults, otherResults int
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM submissions WHERE contest_id = $1 AND user_id = $2", contestID, targetID).Scan(&targetSubs)
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM submissions WHERE contest_id = $1 AND user_id = $2", contestID, otherID).Scan(&otherSubs)
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM results WHERE contest_id = $1 AND user_id = $2", contestID, targetID).Scan(&targetResults)
	_ = pool.QueryRow(ctx, "SELECT count(*) FROM results WHERE contest_id = $1 AND user_id = $2", contestID, otherID).Scan(&otherResults)
	if targetSubs != 2 || otherSubs != 1 || targetResults != 1 || otherResults != 1 {
		t.Fatalf("after reset: target subs=%d results=%d; other subs=%d results=%d", targetSubs, targetResults, otherSubs, otherResults)
	}
	var autoScore, manualScore int
	var comment string
	if err := pool.QueryRow(ctx,
		"SELECT auto_score, manual_score, comment FROM results WHERE contest_id = $1 AND user_id = $2 AND task_id = $3",
		contestID, targetID, taskID).Scan(&autoScore, &manualScore, &comment); err != nil ||
		autoScore != 0 || manualScore != 0 || comment != message {
		t.Fatalf("target result = (%d, %d, %q), err %v", autoScore, manualScore, comment, err)
	}
	if err := pool.QueryRow(ctx,
		"SELECT auto_score, manual_score, comment FROM results WHERE contest_id = $1 AND user_id = $2 AND task_id = $3",
		contestID, otherID, taskID).Scan(&autoScore, &manualScore, &comment); err != nil ||
		autoScore != 4 || manualScore != 5 || comment != "comment" {
		t.Fatalf("other result changed = (%d, %d, %q), err %v", autoScore, manualScore, comment, err)
	}
	var stored string
	var createdBy int64
	if err := pool.QueryRow(ctx,
		"SELECT message, created_by FROM result_resets WHERE contest_id = $1 AND user_id = $2 ORDER BY id DESC LIMIT 1",
		contestID, targetID).Scan(&stored, &createdBy); err != nil || stored != message || createdBy != observerID {
		t.Fatalf("reset message = %q by %d err=%v", stored, createdBy, err)
	}

	// The participant sees the message and cannot open the work or submit.
	rec = invokeHandler(s.handleContest, target, http.MethodGet, "/api/contests/x", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("contest for participant: status %d, body %s", rec.Code, rec.Body.String())
	}
	var contestResp struct {
		ResetMessage         *resetMessageDTO `json:"resetMessage"`
		ParticipationBlocked bool             `json:"participationBlocked"`
		Tasks                json.RawMessage  `json:"tasks"`
		Schema               json.RawMessage  `json:"schema"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &contestResp); err != nil || contestResp.ResetMessage == nil ||
		contestResp.ResetMessage.Message != message || contestResp.ResetMessage.CreatedAt.IsZero() ||
		!contestResp.ParticipationBlocked || len(contestResp.Tasks) != 0 || len(contestResp.Schema) != 0 {
		t.Fatalf("contest response = %+v, err %v", contestResp, err)
	}
	rec = invokeHandler(s.handleRun, target, http.MethodPost, "/api/tasks/x/run",
		jsonBody(t, map[string]any{"dbms": "", "answer": "answer"}), "id", taskIDStr)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "participation_blocked" {
		t.Fatalf("run by blocked participant: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleMySubmissions, target, http.MethodGet, "/api/tasks/x/submissions", "", "id", taskIDStr)
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "participation_blocked" {
		t.Fatalf("submissions of blocked participant: status %d, body %s", rec.Code, rec.Body.String())
	}

	// A staff account cannot be reset and a missing contest is not found.
	rec = invokeHandler(s.handleResetParticipantResults, observer, http.MethodPost,
		"/api/contests/x/results/y/reset", jsonBody(t, map[string]any{"message": "test"}), "id", contestIDStr, "userId", strconv.FormatInt(observerID, 10))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("reset staff account: status %d, want 404", rec.Code)
	}
	rec = invokeHandler(s.handleResetParticipantResults, observer, http.MethodPost,
		"/api/contests/x/results/y/reset", jsonBody(t, map[string]any{"message": "test"}), "id", "999999999", "userId", targetIDStr)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("reset in missing contest: status %d, want 404", rec.Code)
	}
}
