package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestPublicContestAndLeaderboardExposureIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	ctx := context.Background()

	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Role: RoleAdmin}
	p1ID := insertVariantUser(t, ctx, pool, prefix+"-p1@example.test", RoleParticipant, "Иван")
	p2ID := insertVariantUser(t, ctx, pool, prefix+"-p2@example.test", RoleParticipant, "Пётр")
	p1 := &User{ID: p1ID, Role: RoleParticipant}

	var schemaID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO db_schemas (name) VALUES ($1) RETURNING id`, prefix+"-schema").Scan(&schemaID); err != nil {
		t.Fatalf("insert schema: %v", err)
	}
	var contestID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO contests (kind, title, description, schema_id, starts_at, ends_at, is_published, max_attempts,
		                       proctoring_enabled, proctoring_mode, proctoring_interval_sec, variants_enabled, dynamic_scoring, dynamic_rates)
		 VALUES ('exam', $1, 'secret description', $2, now() - interval '1 hour', now() + interval '1 hour', true, 3,
		         true, 'video', 37, true, true, '[100,90,80,70]'::jsonb) RETURNING id`,
		prefix+"-contest", schemaID).Scan(&contestID); err != nil {
		t.Fatalf("insert contest: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM contests WHERE id = $1", contestID)
		_, _ = pool.Exec(bg, "DELETE FROM db_schemas WHERE id = $1", schemaID)
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id IN ($1, $2, $3)", adminID, p1ID, p2ID)
	})
	taskTitle := prefix + "-task-title"
	var taskID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO tasks (contest_id, position, title, statement, points, kind)
		 VALUES ($1, 1, $2, 'statement', 20, 'text') RETURNING id`, contestID, taskTitle).Scan(&taskID); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO results (contest_id, user_id, task_id, auto_score) VALUES ($1, $2, $3, 10), ($1, $4, $3, 5)`,
		contestID, p1ID, taskID, p2ID); err != nil {
		t.Fatalf("insert results: %v", err)
	}
	contestIDStr := strconv.FormatInt(contestID, 10)

	sensitiveKeys := []string{"schemaId", "maxAttempts", "proctoringMode", "proctoringIntervalSec", "variantsEnabled", "dynamicScoring", "dynamicRates", "variants"}

	// Guests get only public contest fields, both in the list and the detail.
	rec := invokeHandler(s.handleContests, nil, http.MethodGet, "/api/contests", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("guest contest list: status %d, body %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Contests []map[string]any `json:"contests"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode guest contest list: %v", err)
	}
	var guestListItem map[string]any
	for _, c := range listResp.Contests {
		if int64(c["id"].(float64)) == contestID {
			guestListItem = c
		}
	}
	if guestListItem == nil {
		t.Fatalf("test contest missing from guest list: %s", rec.Body.String())
	}
	for _, key := range sensitiveKeys {
		if _, ok := guestListItem[key]; ok {
			t.Errorf("guest contest list exposes %q: %v", key, guestListItem)
		}
	}
	if guestListItem["taskCount"] != float64(1) || guestListItem["proctoringEnabled"] != true {
		t.Errorf("guest contest list misses public fields: %v", guestListItem)
	}

	rec = invokeHandler(s.handleContest, nil, http.MethodGet, "/api/contests/x", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("guest contest detail: status %d, body %s", rec.Code, rec.Body.String())
	}
	var detailResp struct {
		Contest map[string]any `json:"contest"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detailResp); err != nil {
		t.Fatalf("decode guest contest detail: %v", err)
	}
	for _, key := range sensitiveKeys {
		if _, ok := detailResp.Contest[key]; ok {
			t.Errorf("guest contest detail exposes %q: %v", key, detailResp.Contest)
		}
	}

	// A signed-in participant still receives the settings needed by the UI.
	rec = invokeHandler(s.handleContest, p1, http.MethodGet, "/api/contests/x", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("participant contest detail: status %d, body %s", rec.Code, rec.Body.String())
	}
	detailResp.Contest = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &detailResp); err != nil {
		t.Fatalf("decode participant contest detail: %v", err)
	}
	if detailResp.Contest["proctoringIntervalSec"] != float64(37) || detailResp.Contest["schemaId"] != float64(schemaID) {
		t.Errorf("participant contest detail misses service fields: %v", detailResp.Contest)
	}

	// Guest leaderboard during a running contest: aggregate counts only.
	rec = invokeHandler(s.handleLeaderboard, nil, http.MethodGet, "/api/contests/x/leaderboard", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("guest leaderboard: status %d, body %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, leak := range []string{taskTitle, "Тестов", "ИТ-1", `"name"`, `"group"`, `"course"`} {
		if strings.Contains(body, leak) {
			t.Errorf("guest leaderboard leaks %q: %s", leak, body)
		}
	}
	var guestLB struct {
		Restricted bool     `json:"restricted"`
		Aggregated bool     `json:"aggregated"`
		Finished   bool     `json:"finished"`
		Tasks      []lbTask `json:"tasks"`
		Rows       []lbRow  `json:"rows"`
		Summary    struct {
			Participants int `json:"participants"`
			Tasks        int `json:"tasks"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &guestLB); err != nil {
		t.Fatalf("decode guest leaderboard: %v", err)
	}
	if !guestLB.Restricted || !guestLB.Aggregated || guestLB.Finished ||
		len(guestLB.Tasks) != 0 || len(guestLB.Rows) != 0 ||
		guestLB.Summary.Participants != 2 || guestLB.Summary.Tasks != 1 {
		t.Fatalf("unexpected guest leaderboard: %s", body)
	}

	// A participant sees the standings during the contest but no task
	// titles/points or other participants' personal data.
	rec = invokeHandler(s.handleLeaderboard, p1, http.MethodGet, "/api/contests/x/leaderboard", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("participant leaderboard: status %d, body %s", rec.Code, rec.Body.String())
	}
	body = rec.Body.String()
	for _, leak := range []string{taskTitle, "Тестов", "ИТ-1", `"name"`, `"group"`, `"course"`, `"title"`, `"points"`} {
		if strings.Contains(body, leak) {
			t.Errorf("participant leaderboard during contest leaks %q: %s", leak, body)
		}
	}
	var partLB struct {
		Restricted bool     `json:"restricted"`
		Aggregated bool     `json:"aggregated"`
		Tasks      []lbTask `json:"tasks"`
		Rows       []lbRow  `json:"rows"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &partLB); err != nil {
		t.Fatalf("decode participant leaderboard: %v", err)
	}
	if !partLB.Restricted || partLB.Aggregated || len(partLB.Tasks) != 1 || len(partLB.Rows) != 2 {
		t.Fatalf("unexpected participant leaderboard: %s", body)
	}
	if partLB.Tasks[0].ID != taskID || partLB.Tasks[0].Position != 1 || partLB.Tasks[0].Title != "" || partLB.Tasks[0].Points != 0 {
		t.Fatalf("participant leaderboard task not restricted: %+v", partLB.Tasks[0])
	}
	for _, row := range partLB.Rows {
		if row.Name != "" || row.Group != "" || row.Course != nil || row.Variant != "" || row.VariantTotal != 0 {
			t.Fatalf("participant leaderboard row leaks PII: %+v", row)
		}
	}

	// Staff still see the full table while the contest is running.
	rec = invokeHandler(s.handleLeaderboard, admin, http.MethodGet, "/api/contests/x/leaderboard", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("staff leaderboard: status %d, body %s", rec.Code, rec.Body.String())
	}
	var staffLB struct {
		Restricted bool     `json:"restricted"`
		Tasks      []lbTask `json:"tasks"`
		Rows       []lbRow  `json:"rows"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &staffLB); err != nil {
		t.Fatalf("decode staff leaderboard: %v", err)
	}
	if staffLB.Restricted || len(staffLB.Tasks) != 1 || staffLB.Tasks[0].Title != taskTitle || staffLB.Tasks[0].Points != 20 ||
		len(staffLB.Rows) != 2 || !strings.Contains(staffLB.Rows[0].Name, "Тестов") || staffLB.Rows[0].Group != "ИТ-1" {
		t.Fatalf("staff leaderboard is not full: %s", rec.Body.String())
	}

	// After the contest finishes, the full table is public again.
	if _, err := pool.Exec(ctx, "UPDATE contests SET ends_at = now() - interval '1 minute' WHERE id = $1", contestID); err != nil {
		t.Fatal(err)
	}
	s.invalidate()
	rec = invokeHandler(s.handleLeaderboard, nil, http.MethodGet, "/api/contests/x/leaderboard", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("finished guest leaderboard: status %d, body %s", rec.Code, rec.Body.String())
	}
	var finishedLB struct {
		Restricted bool     `json:"restricted"`
		Aggregated bool     `json:"aggregated"`
		Finished   bool     `json:"finished"`
		Tasks      []lbTask `json:"tasks"`
		Rows       []lbRow  `json:"rows"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &finishedLB); err != nil {
		t.Fatalf("decode finished leaderboard: %v", err)
	}
	if !finishedLB.Finished || finishedLB.Restricted || finishedLB.Aggregated ||
		len(finishedLB.Tasks) != 1 || finishedLB.Tasks[0].Title != taskTitle || finishedLB.Tasks[0].Points != 20 ||
		len(finishedLB.Rows) != 2 || !strings.Contains(finishedLB.Rows[0].Name, "Тестов") || finishedLB.Rows[0].Group != "ИТ-1" {
		t.Fatalf("finished public leaderboard is not full: %s", rec.Body.String())
	}
}
