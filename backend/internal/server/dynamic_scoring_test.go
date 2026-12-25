package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestDynamicPoints(t *testing.T) {
	cases := []struct {
		name    string
		points  int
		rates   []int
		earlier int
		want    int
	}{
		{"first", 10, defaultDynamicRates, 0, 10},
		{"second", 10, defaultDynamicRates, 1, 8},
		{"third", 10, defaultDynamicRates, 2, 6},
		{"floor", 10, defaultDynamicRates, 3, 5},
		{"after floor", 10, defaultDynamicRates, 20, 5},
		{"custom rates", 10, []int{100, 90, 70, 50}, 2, 7},
		{"custom floor", 10, []int{100, 90, 70, 50}, 5, 5},
		{"small task rounds up", 1, defaultDynamicRates, 1, 1},
		{"zero task", 0, defaultDynamicRates, 0, 0},
		{"invalid rates fallback", 10, []int{50, 80}, 1, 8},
	}
	for _, tc := range cases {
		if got := dynamicPoints(tc.points, tc.rates, tc.earlier); got != tc.want {
			t.Errorf("%s: dynamicPoints(%d, %v, %d) = %d, want %d", tc.name, tc.points, tc.rates, tc.earlier, got, tc.want)
		}
	}
}

func TestDynamicScoringFlowIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	ctx := context.Background()
	s.submitting = busySet{m: map[int64]bool{}}
	s.lim.Store(&limits{})

	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Role: RoleAdmin}
	now := time.Now()
	body := map[string]any{
		"kind": "olympiad", "title": prefix + "-dynamic", "description": "",
		"startsAt": now.Add(-time.Hour).Format(time.RFC3339), "endsAt": now.Add(time.Hour).Format(time.RFC3339),
		"isPublished": true, "dynamicScoring": true, "dynamicRates": []int{100, 80, 60, 50},
	}
	rec := invokeHandler(s.handleContestSave, admin, http.MethodPost, "/api/admin/contests", jsonBody(t, body))
	if rec.Code != http.StatusOK {
		t.Fatalf("create dynamic contest: status %d, body %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
		t.Fatalf("decode created contest: %v, body %s", err, rec.Body.String())
	}
	contestID := created.ID
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE id = $1", contestID) })

	// Non-increasing percentages between 0 and 100 are required.
	bad := map[string]any{}
	for k, v := range body {
		bad[k] = v
	}
	bad["title"] = prefix + "-bad-rates"
	bad["dynamicRates"] = []int{50, 80, 60, 50}
	rec = invokeHandler(s.handleContestSave, admin, http.MethodPost, "/api/admin/contests", jsonBody(t, bad))
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "invalid_dynamic_rates" {
		t.Fatalf("invalid dynamic rates: status %d, body %s", rec.Code, rec.Body.String())
	}
	bad["dynamicRates"] = []int{100, 80, 60, 40}
	rec = invokeHandler(s.handleContestSave, admin, http.MethodPost, "/api/admin/contests", jsonBody(t, bad))
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "invalid_dynamic_rates" {
		t.Fatalf("dynamic rates below 50%%: status %d, body %s", rec.Code, rec.Body.String())
	}

	var taskID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO tasks (contest_id, title, statement, kind, points, options, multiple)
		 VALUES ($1, 'task', 'pick A', 'choice', 10, '[{"text":"A","correct":true},{"text":"B"}]'::jsonb, false)
		 RETURNING id`, contestID).Scan(&taskID); err != nil {
		t.Fatalf("insert choice task: %v", err)
	}
	contestIDStr, taskIDStr := strconv.FormatInt(contestID, 10), strconv.FormatInt(taskID, 10)

	course := 1
	user := func(n string) *User {
		id := insertVariantUser(t, ctx, pool, prefix+"-"+n+"@example.test", RoleParticipant, n)
		return &User{ID: id, Role: RoleParticipant, Course: &course, FirstName: n, Email: prefix + "-" + n + "@example.test"}
	}
	p1, p2, p3, p4 := user("p1"), user("p2"), user("p3"), user("p4")
	submit := func(u *User) int {
		t.Helper()
		rec := invokeHandler(s.handleSubmit, u, http.MethodPost, "/api/tasks/x/submit",
			jsonBody(t, map[string]any{"dbms": "", "answer": "[0]"}), "id", taskIDStr)
		if rec.Code != http.StatusOK {
			t.Fatalf("submit by %s: status %d, body %s", u.FirstName, rec.Code, rec.Body.String())
		}
		var out struct {
			Status string `json:"status"`
			Score  int    `json:"score"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Status != "accepted" {
			t.Fatalf("submit response for %s = %+v, err %v", u.FirstName, out, err)
		}
		return out.Score
	}

	// Repeating a correct answer does not push the same participant up again.
	if got := submit(p1); got != 10 {
		t.Fatalf("p1 score = %d, want 10", got)
	}
	if got := submit(p1); got != 10 {
		t.Fatalf("p1 repeat score = %d, want 10", got)
	}

	// The participant sees the current reward of a task before solving.
	rec = invokeHandler(s.handleContest, p2, http.MethodGet, "/api/contests/x?tasks=1", "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("contest for p2: status %d, body %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Tasks []taskDTO `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil || len(detail.Tasks) != 1 {
		t.Fatalf("contest detail = %+v, err %v", detail, err)
	}
	if detail.Tasks[0].CurrentPoints == nil || *detail.Tasks[0].CurrentPoints != 8 {
		t.Fatalf("p2 current points = %v, want 8", detail.Tasks[0].CurrentPoints)
	}

	if got := submit(p2); got != 8 {
		t.Fatalf("p2 score = %d, want 8", got)
	}
	if got := submit(p3); got != 6 {
		t.Fatalf("p3 score = %d, want 6", got)
	}
	if got := submit(p4); got != 5 {
		t.Fatalf("p4 score = %d, want 5", got)
	}

	// Every accepted submission stores its awarded score in results as well.
	for i, u := range []*User{p1, p2, p3, p4} {
		var auto int
		if err := pool.QueryRow(ctx,
			"SELECT auto_score FROM results WHERE contest_id = $1 AND user_id = $2 AND task_id = $3",
			contestID, u.ID, taskID).Scan(&auto); err != nil {
			t.Fatalf("result for participant %d: %v", i+1, err)
		}
		want := []int{10, 8, 6, 5}[i]
		if auto != want {
			t.Errorf("participant %d result auto_score = %d, want %d", i+1, auto, want)
		}
	}
}
