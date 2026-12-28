package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func i64ptr(v int64) *int64 { return &v }

func TestVariantAllowsTask(t *testing.T) {
	cases := []struct {
		name            string
		variantsEnabled bool
		assigned        *int64
		taskVariant     *int64
		want            bool
	}{
		{"regular contest, no variants", false, nil, nil, true},
		{"regular contest with stray variant", false, i64ptr(1), i64ptr(2), true},
		{"variant exam assigned to own variant", true, i64ptr(1), i64ptr(1), true},
		{"variant exam assigned to another variant", true, i64ptr(1), i64ptr(2), false},
		{"variant exam not assigned yet", true, nil, i64ptr(1), false},
		{"variant exam task without variant", true, i64ptr(1), nil, false},
		{"variant exam without assignment or task variant", true, nil, nil, false},
	}
	for _, tc := range cases {
		if got := variantAllowsTask(tc.variantsEnabled, tc.assigned, tc.taskVariant); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping database integration test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect to test database: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping test database: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	return pool
}

func newVariantTestServer(t *testing.T) (*Server, *pgxpool.Pool, string) {
	t.Helper()
	pool := testDB(t)
	prefix := fmt.Sprintf("variant-test-%d", time.Now().UnixNano())
	s := &Server{db: pool}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, "DELETE FROM task_archive WHERE title LIKE $1", prefix+"%")
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE email LIKE $1", prefix+"%")
	})
	return s, pool, prefix
}

func insertVariantContest(t *testing.T, ctx context.Context, pool *pgxpool.Pool, title string) int64 {
	t.Helper()
	var id int64
	err := pool.QueryRow(ctx,
		`INSERT INTO contests (kind, title, description, starts_at, ends_at, is_published, variants_enabled)
		 VALUES ('exam', $1, 'variant integration test', now() - interval '1 hour', now() + interval '1 hour', true, true)
		 RETURNING id`, title).Scan(&id)
	if err != nil {
		t.Fatalf("insert contest: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE id = $1", id)
	})
	return id
}

func insertVariantUser(t *testing.T, ctx context.Context, pool *pgxpool.Pool, email, role, firstName string) int64 {
	t.Helper()
	var id int64
	err := pool.QueryRow(ctx,
		`INSERT INTO users (email, role, last_name, first_name, study_group, course)
		 VALUES ($1, $2, 'Тестов', $3, 'ИТ-1', 1) RETURNING id`, email, role, firstName).Scan(&id)
	if err != nil {
		t.Fatalf("insert user %q: %v", email, err)
	}
	return id
}

func invokeHandler(fn handler, u *User, method, target, body string, pathKV ...string) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(pathKV); i += 2 {
		req.SetPathValue(pathKV[i], pathKV[i+1])
	}
	rec := httptest.NewRecorder()
	fn(rec, req, u)
	return rec
}

func jsonBody(t *testing.T, v any) string {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal request body: %v", err)
	}
	return string(body)
}

func responseError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error response %q: %v", rec.Body.String(), err)
	}
	return body.Error
}

func TestExamVariantsFlowIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	ctx := context.Background()
	contestID := insertVariantContest(t, ctx, pool, prefix+"-contest")
	contestIDStr := strconv.FormatInt(contestID, 10)

	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Email: prefix + "-admin@example.test", Role: RoleAdmin, FirstName: "Админ"}

	// Variants are created through the admin API.
	variantTitles := []string{prefix + "-A", prefix + "-B", prefix + "-C"}
	var variantIDs []int64
	for _, title := range variantTitles {
		rec := invokeHandler(s.handleVariantCreate, admin, http.MethodPost, "/api/admin/contests/x/variants",
			jsonBody(t, map[string]any{"title": title}), "id", contestIDStr)
		if rec.Code != http.StatusOK {
			t.Fatalf("create variant %q: status %d, body %s", title, rec.Code, rec.Body.String())
		}
		var v examVariantDTO
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("decode variant: %v", err)
		}
		if v.ID == 0 || v.Title != title || v.Position != len(variantIDs)+1 {
			t.Fatalf("unexpected created variant: %+v", v)
		}
		variantIDs = append(variantIDs, v.ID)
	}
	rec := invokeHandler(s.handleVariantCreate, admin, http.MethodPost, "/api/admin/contests/x/variants",
		jsonBody(t, map[string]any{"title": variantTitles[0]}), "id", contestIDStr)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "variant_title_taken" {
		t.Fatalf("duplicate variant: status %d, body %s", rec.Code, rec.Body.String())
	}

	// Each variant has its own full set of tasks, numbered within the variant.
	tasksByVariant := map[int64][]int64{}
	for vi, variantID := range variantIDs {
		for k := 1; k <= 2; k++ {
			body := map[string]any{
				"title": fmt.Sprintf("%s-task-%d-%d", prefix, vi, k), "statement": "Условие", "points": 10,
				"kind": "text", "variantId": variantID,
			}
			rec := invokeHandler(s.handleTaskSave, admin, http.MethodPost, "/api/admin/contests/x/tasks",
				jsonBody(t, body), "id", contestIDStr)
			if rec.Code != http.StatusOK {
				t.Fatalf("create task of variant %d: status %d, body %s", variantID, rec.Code, rec.Body.String())
			}
			var out struct {
				ID int64 `json:"id"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.ID == 0 {
				t.Fatalf("decode created task: %v, body %s", err, rec.Body.String())
			}
			var position int
			if err := pool.QueryRow(ctx, "SELECT position FROM tasks WHERE id = $1", out.ID).Scan(&position); err != nil {
				t.Fatalf("read task position: %v", err)
			}
			if position != k {
				t.Fatalf("task position of variant %d = %d, want %d", variantID, position, k)
			}
			tasksByVariant[variantID] = append(tasksByVariant[variantID], out.ID)
		}
	}
	// A task of a variant exam must name its variant.
	rec = invokeHandler(s.handleTaskSave, admin, http.MethodPost, "/api/admin/contests/x/tasks",
		jsonBody(t, map[string]any{"title": prefix + "-no-variant", "statement": "x", "points": 5, "kind": "text"}),
		"id", contestIDStr)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "variant_required" {
		t.Fatalf("task without variant: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleTaskSave, admin, http.MethodPost, "/api/admin/contests/x/tasks",
		jsonBody(t, map[string]any{"title": prefix + "-bad-variant", "statement": "x", "points": 5, "kind": "text", "variantId": int64(999999999)}),
		"id", contestIDStr)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "variant_not_found" {
		t.Fatalf("task with foreign variant: status %d, body %s", rec.Code, rec.Body.String())
	}
	// A variant with tasks cannot be deleted, an empty one can.
	rec = invokeHandler(s.handleVariantDelete, admin, http.MethodDelete, "/api/admin/variants/x", "",
		"id", strconv.FormatInt(variantIDs[0], 10))
	if rec.Code != http.StatusConflict || responseError(t, rec) != "variant_not_empty" {
		t.Fatalf("delete non-empty variant: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleVariantCreate, admin, http.MethodPost, "/api/admin/contests/x/variants",
		jsonBody(t, map[string]any{"title": prefix + "-empty"}), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("create empty variant: status %d, body %s", rec.Code, rec.Body.String())
	}
	var emptyVariant examVariantDTO
	_ = json.Unmarshal(rec.Body.Bytes(), &emptyVariant)
	rec = invokeHandler(s.handleVariantDelete, admin, http.MethodDelete, "/api/admin/variants/x", "",
		"id", strconv.FormatInt(emptyVariant.ID, 10))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete empty variant: status %d, body %s", rec.Code, rec.Body.String())
	}

	// Seven participants: six take part in the assignment test, the last one
	// opens the tasks page later.
	var participants []*User
	for i := 0; i < 7; i++ {
		email := fmt.Sprintf("%s-p%d@example.test", prefix, i)
		id := insertVariantUser(t, ctx, pool, email, RoleParticipant, fmt.Sprintf("Участник%d", i))
		course := 1
		participants = append(participants, &User{
			ID: id, Email: email, Role: RoleParticipant, FirstName: fmt.Sprintf("Участник%d", i),
			Course: &course, Group: "ИТ-1", IsActive: true,
		})
	}

	t.Run("balanced and fixed assignment", func(t *testing.T) {
		assigned := map[int64]int64{}
		for _, u := range participants[:6] {
			v, err := s.ensureExamVariant(ctx, contestID, u.ID)
			if err != nil {
				t.Fatalf("assign participant %d: %v", u.ID, err)
			}
			assigned[u.ID] = v.ID
		}
		counts := map[int64]int{}
		for _, variantID := range assigned {
			counts[variantID]++
		}
		for _, variantID := range variantIDs {
			if counts[variantID] != 2 {
				t.Fatalf("variant %d got %d participants, want 2; counts=%v", variantID, counts[variantID], counts)
			}
		}
		// Repeated opening keeps the assigned variant.
		for i := len(participants[:6]) - 1; i >= 0; i-- {
			u := participants[i]
			v, err := s.ensureExamVariant(ctx, contestID, u.ID)
			if err != nil {
				t.Fatalf("reopen participant %d: %v", u.ID, err)
			}
			if v.ID != assigned[u.ID] {
				t.Fatalf("participant %d changed variant from %d to %d", u.ID, assigned[u.ID], v.ID)
			}
		}

		// A manual reassignment wins over the automatic one.
		p0 := participants[0]
		target := variantIDs[0]
		if assigned[p0.ID] == target {
			target = variantIDs[1]
		}
		rec := invokeHandler(s.handleVariantAssign, admin, http.MethodPut, "/api/admin/contests/x/assignments/y",
			jsonBody(t, map[string]any{"variantId": target}), "id", contestIDStr, "userId", strconv.FormatInt(p0.ID, 10))
		if rec.Code != http.StatusOK {
			t.Fatalf("manual assign: status %d, body %s", rec.Code, rec.Body.String())
		}
		v, err := s.ensureExamVariant(ctx, contestID, p0.ID)
		if err != nil || v.ID != target {
			t.Fatalf("after manual assign: variant %+v, err %v; want %d", v, err, target)
		}
		rec = invokeHandler(s.handleVariantsAdmin, admin, http.MethodGet, "/api/admin/contests/x/variants", "",
			"id", contestIDStr)
		if rec.Code != http.StatusOK {
			t.Fatalf("variants admin: status %d, body %s", rec.Code, rec.Body.String())
		}
		var adminData struct {
			Variants     []examVariantDTO        `json:"variants"`
			Participants []variantParticipantDTO `json:"participants"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &adminData); err != nil {
			t.Fatalf("decode variants admin: %v", err)
		}
		found := false
		for _, p := range adminData.Participants {
			if p.UserID == p0.ID {
				found = true
				if p.VariantID == nil || *p.VariantID != target {
					t.Fatalf("admin participant %d variant = %v, want %d", p0.ID, p.VariantID, target)
				}
			}
		}
		if !found {
			t.Fatalf("participant %d missing from admin participants", p0.ID)
		}

		// Resetting to automatic removes the assignment; the next opening
		// assigns a valid variant again.
		rec = invokeHandler(s.handleVariantAssign, admin, http.MethodPut, "/api/admin/contests/x/assignments/y",
			jsonBody(t, map[string]any{"variantId": nil}), "id", contestIDStr, "userId", strconv.FormatInt(p0.ID, 10))
		if rec.Code != http.StatusOK {
			t.Fatalf("reset to auto: status %d, body %s", rec.Code, rec.Body.String())
		}
		var hasAssignment bool
		if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM exam_assignments WHERE contest_id = $1 AND user_id = $2)",
			contestID, p0.ID).Scan(&hasAssignment); err != nil || hasAssignment {
			t.Fatalf("assignment after reset = %v, err %v; want false", hasAssignment, err)
		}
		v, err = s.ensureExamVariant(ctx, contestID, p0.ID)
		if err != nil || !containsInt64(variantIDs, v.ID) {
			t.Fatalf("after reset auto assignment: variant %+v, err %v", v, err)
		}
	})

	t.Run("tasks page assigns and isolates variants", func(t *testing.T) {
		u := participants[6]
		rec := invokeHandler(s.handleContest, u, http.MethodGet, fmt.Sprintf("/api/contests/%d", contestID), "",
			"id", contestIDStr)
		if rec.Code != http.StatusOK {
			t.Fatalf("overview: status %d, body %s", rec.Code, rec.Body.String())
		}
		var overview map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
			t.Fatalf("decode overview: %v", err)
		}
		if _, ok := overview["variant"]; ok {
			t.Fatalf("overview assigned a variant: %s", rec.Body.String())
		}
		if _, ok := overview["tasks"]; ok {
			t.Fatalf("overview returned tasks of a variant exam: %s", rec.Body.String())
		}
		var hasAssignment bool
		if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM exam_assignments WHERE contest_id = $1 AND user_id = $2)",
			contestID, u.ID).Scan(&hasAssignment); err != nil || hasAssignment {
			t.Fatalf("overview created assignment = %v, err %v; want false", hasAssignment, err)
		}

		rec = invokeHandler(s.handleContest, u, http.MethodGet, fmt.Sprintf("/api/contests/%d?tasks=1", contestID), "",
			"id", contestIDStr)
		if rec.Code != http.StatusOK {
			t.Fatalf("tasks page: status %d, body %s", rec.Code, rec.Body.String())
		}
		var page struct {
			Variant *examVariantDTO `json:"variant"`
			Tasks   []taskDTO       `json:"tasks"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatalf("decode tasks page: %v", err)
		}
		if page.Variant == nil {
			t.Fatalf("tasks page did not assign a variant: %s", rec.Body.String())
		}
		if len(page.Tasks) != 2 {
			t.Fatalf("tasks page returned %d tasks, want 2 for variant %d", len(page.Tasks), page.Variant.ID)
		}
		for _, task := range page.Tasks {
			if task.VariantID == nil || *task.VariantID != page.Variant.ID {
				t.Fatalf("task %d belongs to variant %v, want %d", task.ID, task.VariantID, page.Variant.ID)
			}
		}
		var storedVariant int64
		if err := pool.QueryRow(ctx, "SELECT variant_id FROM exam_assignments WHERE contest_id = $1 AND user_id = $2",
			contestID, u.ID).Scan(&storedVariant); err != nil || storedVariant != page.Variant.ID {
			t.Fatalf("stored assignment = %d, err %v; want %d", storedVariant, err, page.Variant.ID)
		}

		// Reopening the tasks page returns the same variant.
		rec = invokeHandler(s.handleContest, u, http.MethodGet, fmt.Sprintf("/api/contests/%d?tasks=1", contestID), "",
			"id", contestIDStr)
		var again struct {
			Variant *examVariantDTO `json:"variant"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &again)
		if again.Variant == nil || again.Variant.ID != page.Variant.ID {
			t.Fatalf("reopening changed variant: %+v, want %d", again.Variant, page.Variant.ID)
		}

		// Staff see all tasks of all variants.
		rec = invokeHandler(s.handleContest, admin, http.MethodGet, fmt.Sprintf("/api/contests/%d", contestID), "",
			"id", contestIDStr)
		var staffView struct {
			Tasks []taskDTO `json:"tasks"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &staffView); err != nil || len(staffView.Tasks) != 6 {
			t.Fatalf("staff tasks = %d, err %v; want 6", len(staffView.Tasks), err)
		}

		// The participant may work with their variant's task...
		ownTask := page.Tasks[0]
		req := httptest.NewRequest(http.MethodPost, "/api/tasks/x/run", strings.NewReader(`{"dbms":"","answer":"x"}`))
		req.SetPathValue("id", strconv.FormatInt(ownTask.ID, 10))
		if got := s.taskForUser(httptest.NewRecorder(), req, u, false); got == nil {
			t.Fatalf("own variant task %d was denied", ownTask.ID)
		}
		// ...but neither run nor submit a task of another variant.
		otherVariant := variantIDs[0]
		if otherVariant == page.Variant.ID {
			otherVariant = variantIDs[1]
		}
		otherTaskID := tasksByVariant[otherVariant][0]
		req = httptest.NewRequest(http.MethodPost, "/api/tasks/x/run", strings.NewReader(`{"dbms":"","answer":"x"}`))
		req.SetPathValue("id", strconv.FormatInt(otherTaskID, 10))
		rec = httptest.NewRecorder()
		if got := s.taskForUser(rec, req, u, false); got != nil || rec.Code != http.StatusNotFound {
			t.Fatalf("foreign variant run: task %+v, status %d, body %s", got, rec.Code, rec.Body.String())
		}
		rec = invokeHandler(s.handleSubmit, u, http.MethodPost, "/api/tasks/x/submit",
			`{"dbms":"","answer":"x"}`, "id", strconv.FormatInt(otherTaskID, 10))
		if rec.Code != http.StatusNotFound || responseError(t, rec) != "not_found" {
			t.Fatalf("foreign variant submit: status %d, body %s", rec.Code, rec.Body.String())
		}
		var submissions int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM submissions WHERE contest_id = $1 AND user_id = $2",
			contestID, u.ID).Scan(&submissions); err != nil || submissions != 0 {
			t.Fatalf("submissions after denied access = %d, err %v; want 0", submissions, err)
		}
	})

	t.Run("leaderboard shows variant and total", func(t *testing.T) {
		type participantResult struct {
			user    *User
			score1  int
			score2  int
			variant int64
			title   string
		}
		results := []participantResult{
			{user: participants[0], score1: 9},
			{user: participants[1], score1: 10, score2: 5},
			{user: participants[2], score1: 4},
		}
		for i := range results {
			err := pool.QueryRow(ctx,
				`SELECT a.variant_id, v.title FROM exam_assignments a
				 JOIN exam_variants v ON v.id = a.variant_id
				 WHERE a.contest_id = $1 AND a.user_id = $2`, contestID, results[i].user.ID).
				Scan(&results[i].variant, &results[i].title)
			if err != nil {
				t.Fatalf("read assignment of participant %d: %v", results[i].user.ID, err)
			}
			tasks := tasksByVariant[results[i].variant]
			if len(tasks) != 2 {
				t.Fatalf("variant %d has %d tasks, want 2", results[i].variant, len(tasks))
			}
			if _, err := pool.Exec(ctx,
				"INSERT INTO results (contest_id, user_id, task_id, auto_score) VALUES ($1, $2, $3, $4)",
				contestID, results[i].user.ID, tasks[0], results[i].score1); err != nil {
				t.Fatalf("insert first result: %v", err)
			}
			if results[i].score2 > 0 {
				if _, err := pool.Exec(ctx,
					"INSERT INTO results (contest_id, user_id, task_id, auto_score) VALUES ($1, $2, $3, $4)",
					contestID, results[i].user.ID, tasks[1], results[i].score2); err != nil {
					t.Fatalf("insert second result: %v", err)
				}
			}
		}
		tasks, rows, err := s.buildLeaderboard(ctx, contestID)
		if err != nil {
			t.Fatalf("build leaderboard: %v", err)
		}
		if len(tasks) != 6 {
			t.Fatalf("leaderboard tasks = %d, want 6", len(tasks))
		}
		for _, task := range tasks {
			if task.VariantID == nil || task.VariantTitle == "" {
				t.Fatalf("leaderboard task %d lacks variant: %+v", task.ID, task)
			}
		}
		if len(rows) != 3 {
			t.Fatalf("leaderboard rows = %d, want 3", len(rows))
		}
		bysUser := map[int64]*lbRow{}
		for _, row := range rows {
			bysUser[row.UserID] = row
		}
		for _, want := range []struct {
			user  *User
			total int
			place int
		}{
			{participants[1], 15, 1},
			{participants[0], 9, 2},
			{participants[2], 4, 3},
		} {
			row := bysUser[want.user.ID]
			if row == nil {
				t.Fatalf("participant %d missing from leaderboard", want.user.ID)
			}
			if row.Total != want.total || row.Place != want.place {
				t.Fatalf("participant %d: total=%d place=%d, want total=%d place=%d",
					want.user.ID, row.Total, row.Place, want.total, want.place)
			}
			if row.Variant == "" {
				t.Fatalf("participant %d has no variant in leaderboard", want.user.ID)
			}
			if row.VariantTotal != 20 {
				t.Fatalf("participant %d variant total = %d, want 20", want.user.ID, row.VariantTotal)
			}
		}

		rec := invokeHandler(s.handleLeaderboard, admin, http.MethodGet, fmt.Sprintf("/api/contests/%d/leaderboard", contestID), "",
			"id", contestIDStr)
		if rec.Code != http.StatusOK {
			t.Fatalf("leaderboard API: status %d, body %s", rec.Code, rec.Body.String())
		}
		var apiResp struct {
			VariantsEnabled bool     `json:"variantsEnabled"`
			Tasks           []lbTask `json:"tasks"`
			Rows            []lbRow  `json:"rows"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &apiResp); err != nil {
			t.Fatalf("decode leaderboard API: %v", err)
		}
		if !apiResp.VariantsEnabled || len(apiResp.Tasks) != 6 || len(apiResp.Rows) != 3 {
			t.Fatalf("unexpected leaderboard API response: %s", rec.Body.String())
		}
		for _, row := range apiResp.Rows {
			if row.Variant == "" {
				t.Fatalf("leaderboard API row without variant: %+v", row)
			}
		}
		// A guest sees only aggregate counts while the contest is still running.
		rec = invokeHandler(s.handleLeaderboard, nil, http.MethodGet, fmt.Sprintf("/api/contests/%d/leaderboard", contestID), "",
			"id", contestIDStr)
		if rec.Code != http.StatusOK {
			t.Fatalf("guest leaderboard API: status %d, body %s", rec.Code, rec.Body.String())
		}
		var guestResp struct {
			Aggregated bool     `json:"aggregated"`
			Restricted bool     `json:"restricted"`
			Finished   bool     `json:"finished"`
			Tasks      []lbTask `json:"tasks"`
			Rows       []lbRow  `json:"rows"`
			Summary    struct {
				Participants int `json:"participants"`
				Tasks        int `json:"tasks"`
			} `json:"summary"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &guestResp); err != nil {
			t.Fatalf("decode guest leaderboard: %v", err)
		}
		if !guestResp.Aggregated || !guestResp.Restricted || guestResp.Finished ||
			len(guestResp.Rows) != 0 || len(guestResp.Tasks) != 0 ||
			guestResp.Summary.Participants != 3 || guestResp.Summary.Tasks != 6 {
			t.Fatalf("unexpected guest leaderboard response: %s", rec.Body.String())
		}
		// Export of a variant exam uses the variant table without per-task columns.
		rec = invokeHandler(s.handleLeaderboardExport, admin, http.MethodGet,
			fmt.Sprintf("/api/contests/%d/leaderboard/export?format=xlsx&tz=UTC", contestID), "", "id", contestIDStr)
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("leaderboard export: status %d, bytes %d, body %s", rec.Code, rec.Body.Len(), rec.Body.String())
		}
	})
}

func TestExamVariantContestSaveIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	ctx := context.Background()
	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Role: RoleAdmin}

	now := time.Now().UTC()
	body := map[string]any{
		"kind": "exam", "title": prefix + "-exam", "description": "",
		"startsAt": now.Add(-time.Hour).Format(time.RFC3339), "endsAt": now.Add(time.Hour).Format(time.RFC3339),
		"isPublished": true, "variantsEnabled": true,
	}
	rec := invokeHandler(s.handleContestSave, admin, http.MethodPost, "/api/admin/contests", jsonBody(t, body))
	if rec.Code != http.StatusOK {
		t.Fatalf("create variant exam: status %d, body %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
		t.Fatalf("decode created contest: %v, body %s", err, rec.Body.String())
	}
	contestIDStr := strconv.FormatInt(created.ID, 10)
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE id = $1", created.ID) })

	var enabled bool
	var variantCount int
	if err := pool.QueryRow(ctx, "SELECT variants_enabled FROM contests WHERE id = $1", created.ID).Scan(&enabled); err != nil || !enabled {
		t.Fatalf("created contest variants_enabled = %v, err %v; want true", enabled, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM exam_variants WHERE contest_id = $1", created.ID).Scan(&variantCount); err != nil || variantCount != 1 {
		t.Fatalf("created contest variants = %d, err %v; want 1", variantCount, err)
	}

	// Turning variants off while variants exist is refused.
	body["variantsEnabled"] = false
	rec = invokeHandler(s.handleContestSave, admin, http.MethodPut, "/api/admin/contests/x", jsonBody(t, body), "id", contestIDStr)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "contest_has_variants" {
		t.Fatalf("disable variants with variants: status %d, body %s", rec.Code, rec.Body.String())
	}

	// Removing the last empty variant allows turning variants off.
	var variantID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM exam_variants WHERE contest_id = $1", created.ID).Scan(&variantID); err != nil {
		t.Fatalf("read variant: %v", err)
	}
	rec = invokeHandler(s.handleVariantDelete, admin, http.MethodDelete, "/api/admin/variants/x", "",
		"id", strconv.FormatInt(variantID, 10))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete last variant: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleContestSave, admin, http.MethodPut, "/api/admin/contests/x", jsonBody(t, body), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable variants without variants: status %d, body %s", rec.Code, rec.Body.String())
	}

	// A regular exam task is saved without a variant.
	rec = invokeHandler(s.handleTaskSave, admin, http.MethodPost, "/api/admin/contests/x/tasks",
		jsonBody(t, map[string]any{"title": prefix + "-plain-task", "statement": "x", "points": 5, "kind": "text"}),
		"id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("create plain task: status %d, body %s", rec.Code, rec.Body.String())
	}
	var taskOut struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &taskOut); err != nil || taskOut.ID == 0 {
		t.Fatalf("decode plain task: %v, body %s", err, rec.Body.String())
	}
	taskID := taskOut.ID

	// Enabling variants moves the existing tasks into the first variant.
	body["variantsEnabled"] = true
	rec = invokeHandler(s.handleContestSave, admin, http.MethodPut, "/api/admin/contests/x", jsonBody(t, body), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("re-enable variants: status %d, body %s", rec.Code, rec.Body.String())
	}
	var taskVariant *int64
	var newVariantID int64
	if err := pool.QueryRow(ctx, "SELECT variant_id FROM tasks WHERE id = $1", taskID).Scan(&taskVariant); err != nil || taskVariant == nil {
		t.Fatalf("task variant after enabling variants = %v, err %v; want a variant", taskVariant, err)
	}
	if err := pool.QueryRow(ctx, "SELECT id FROM exam_variants WHERE contest_id = $1", created.ID).Scan(&newVariantID); err != nil || newVariantID != *taskVariant {
		t.Fatalf("first variant = %d, err %v; task variant = %d", newVariantID, err, *taskVariant)
	}

	// A variant exam cannot be turned into an olympiad.
	body["kind"] = "olympiad"
	rec = invokeHandler(s.handleContestSave, admin, http.MethodPut, "/api/admin/contests/x", jsonBody(t, body), "id", contestIDStr)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "contest_has_variants" {
		t.Fatalf("turn variant exam into olympiad: status %d, body %s", rec.Code, rec.Body.String())
	}
}

func TestExamVariantArchiveAddIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	ctx := context.Background()
	contestID := insertVariantContest(t, ctx, pool, prefix+"-archive-contest")
	contestIDStr := strconv.FormatInt(contestID, 10)
	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Role: RoleAdmin}

	var variantID int64
	if err := pool.QueryRow(ctx,
		"INSERT INTO exam_variants (contest_id, title, position) VALUES ($1, $2, 1) RETURNING id",
		contestID, prefix+"-variant").Scan(&variantID); err != nil {
		t.Fatalf("insert variant: %v", err)
	}
	var archiveID int64
	if err := pool.QueryRow(ctx,
		"INSERT INTO task_archive (title, statement, points, kind) VALUES ($1, 'Из архива', 7, 'text') RETURNING id",
		prefix+"-archive-task").Scan(&archiveID); err != nil {
		t.Fatalf("insert archive task: %v", err)
	}

	rec := invokeHandler(s.handleArchiveAdd, admin, http.MethodPost, "/api/admin/contests/x/tasks/from-archive",
		jsonBody(t, map[string]any{"archiveIds": []int64{archiveID}}), "id", contestIDStr)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "variant_required" {
		t.Fatalf("archive add without variant: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleArchiveAdd, admin, http.MethodPost, "/api/admin/contests/x/tasks/from-archive",
		jsonBody(t, map[string]any{"archiveIds": []int64{archiveID}, "variantId": int64(999999999)}), "id", contestIDStr)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "variant_not_found" {
		t.Fatalf("archive add with foreign variant: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleArchiveAdd, admin, http.MethodPost, "/api/admin/contests/x/tasks/from-archive",
		jsonBody(t, map[string]any{"archiveIds": []int64{archiveID}, "variantId": variantID}), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("archive add: status %d, body %s", rec.Code, rec.Body.String())
	}
	var result struct {
		Added []struct {
			TaskID int64 `json:"taskId"`
		} `json:"added"`
		Failed []any `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode archive add: %v", err)
	}
	if len(result.Added) != 1 || len(result.Failed) != 0 || result.Added[0].TaskID == 0 {
		t.Fatalf("unexpected archive add result: %s", rec.Body.String())
	}
	var taskVariant int64
	var position int
	if err := pool.QueryRow(ctx, "SELECT variant_id, position FROM tasks WHERE id = $1", result.Added[0].TaskID).
		Scan(&taskVariant, &position); err != nil {
		t.Fatalf("read added task: %v", err)
	}
	if taskVariant != variantID || position != 1 {
		t.Fatalf("added task variant=%d position=%d, want variant=%d position=1", taskVariant, position, variantID)
	}
}

func TestExamVariantSharedTasksIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	ctx := context.Background()
	contestID := insertVariantContest(t, ctx, pool, prefix+"-shared-contest")
	contestIDStr := strconv.FormatInt(contestID, 10)
	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Role: RoleAdmin}

	var v1, v2 int64
	if err := pool.QueryRow(ctx,
		"INSERT INTO exam_variants (contest_id, title, position) VALUES ($1, $2, 1) RETURNING id",
		contestID, prefix+"-V1").Scan(&v1); err != nil {
		t.Fatalf("insert v1: %v", err)
	}
	if err := pool.QueryRow(ctx,
		"INSERT INTO exam_variants (contest_id, title, position) VALUES ($1, $2, 2) RETURNING id",
		contestID, prefix+"-V2").Scan(&v2); err != nil {
		t.Fatalf("insert v2: %v", err)
	}

	// Create one task in two variants at once: two task copies share an archive record.
	rec := invokeHandler(s.handleTaskSave, admin, http.MethodPost, "/api/admin/contests/x/tasks",
		jsonBody(t, map[string]any{
			"title": prefix + "-shared", "statement": "Общее условие", "points": 10, "kind": "text",
			"variantIds": []int64{v1, v2},
		}), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("create shared task: status %d, body %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID  int64   `json:"id"`
		IDs []int64 `json:"ids"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || len(created.IDs) != 2 {
		t.Fatalf("created shared task = %+v, err = %v, body %s", created, err, rec.Body.String())
	}
	var archiveID int64
	if err := pool.QueryRow(ctx, "SELECT archive_id FROM tasks WHERE id = $1", created.ID).Scan(&archiveID); err != nil || archiveID == 0 {
		t.Fatalf("shared task archive_id = %d, err = %v", archiveID, err)
	}
	rows, err := pool.Query(ctx,
		`SELECT id, variant_id, position, title FROM tasks
		 WHERE contest_id = $1 AND archive_id = $2 ORDER BY variant_id`, contestID, archiveID)
	if err != nil {
		t.Fatalf("read shared task rows: %v", err)
	}
	var copies int
	var variants []int64
	for rows.Next() {
		var taskID, variantID int64
		var position int
		var title string
		if err := rows.Scan(&taskID, &variantID, &position, &title); err != nil {
			t.Fatalf("scan shared task: %v", err)
		}
		copies++
		variants = append(variants, variantID)
		if position != 1 || title != prefix+"-shared" {
			t.Fatalf("shared copy = task %d variant %d pos %d title %q", taskID, variantID, position, title)
		}
	}
	rows.Close()
	if copies != 2 || !containsInt64(variants, v1) || !containsInt64(variants, v2) {
		t.Fatalf("shared copies = %d variants = %v, want one copy in %d and %d", copies, variants, v1, v2)
	}

	// Staff see the shared task in both variants.
	rec = invokeHandler(s.handleContest, admin, http.MethodGet, fmt.Sprintf("/api/contests/%d", contestID), "", "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("staff contest: status %d, body %s", rec.Code, rec.Body.String())
	}
	var staff struct {
		Tasks []taskDTO `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &staff); err != nil || len(staff.Tasks) != 2 {
		t.Fatalf("staff tasks = %d, err = %v", len(staff.Tasks), err)
	}
	for _, task := range staff.Tasks {
		if task.ArchiveID == nil || *task.ArchiveID != archiveID || len(task.VariantIDs) != 2 ||
			!containsInt64(task.VariantIDs, v1) || !containsInt64(task.VariantIDs, v2) {
			t.Fatalf("staff shared task = %+v", task)
		}
	}

	// Editing one copy updates the shared content in every variant.
	rec = invokeHandler(s.handleTaskSave, admin, http.MethodPut, "/api/admin/tasks/x",
		jsonBody(t, map[string]any{
			"title": prefix + "-shared-updated", "statement": "Новое условие", "points": 12, "kind": "text",
			"variantIds": []int64{v1, v2},
		}), "id", strconv.FormatInt(created.ID, 10))
	if rec.Code != http.StatusOK {
		t.Fatalf("edit shared task: status %d, body %s", rec.Code, rec.Body.String())
	}
	var updated int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM tasks WHERE contest_id = $1 AND archive_id = $2 AND title = $3 AND points = 12`,
		contestID, archiveID, prefix+"-shared-updated").Scan(&updated); err != nil || updated != 2 {
		t.Fatalf("updated copies = %d, err = %v; want 2", updated, err)
	}
	var archiveTitle string
	if err := pool.QueryRow(ctx, "SELECT title FROM task_archive WHERE id = $1", archiveID).Scan(&archiveTitle); err != nil || archiveTitle != prefix+"-shared-updated" {
		t.Fatalf("archive title = %q, err = %v", archiveTitle, err)
	}

	// The same archive task can be added to several variants at once and is not duplicated.
	var addedArchiveID int64
	if err := pool.QueryRow(ctx,
		"INSERT INTO task_archive (title, statement, points, kind) VALUES ($1, 'Из архива', 7, 'text') RETURNING id",
		prefix+"-multi-archive").Scan(&addedArchiveID); err != nil {
		t.Fatalf("insert archive task: %v", err)
	}
	addPayload := map[string]any{"archiveIds": []int64{addedArchiveID}, "variantIds": []int64{v1, v2}}
	rec = invokeHandler(s.handleArchiveAdd, admin, http.MethodPost, "/api/admin/contests/x/tasks/from-archive",
		jsonBody(t, addPayload), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("archive add to two variants: status %d, body %s", rec.Code, rec.Body.String())
	}
	var addResult struct {
		Added  []any `json:"added"`
		Failed []any `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &addResult); err != nil || len(addResult.Added) != 2 || len(addResult.Failed) != 0 {
		t.Fatalf("archive add result = %s, err = %v", rec.Body.String(), err)
	}
	var addedRows int
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM tasks WHERE contest_id = $1 AND archive_id = $2",
		contestID, addedArchiveID).Scan(&addedRows); err != nil || addedRows != 2 {
		t.Fatalf("archive copies = %d, err = %v; want 2", addedRows, err)
	}
	// Re-adding the same task to the same variants does not create duplicates.
	rec = invokeHandler(s.handleArchiveAdd, admin, http.MethodPost, "/api/admin/contests/x/tasks/from-archive",
		jsonBody(t, addPayload), "id", contestIDStr)
	if rec.Code != http.StatusOK {
		t.Fatalf("repeat archive add: status %d, body %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &addResult); err != nil || len(addResult.Added) != 0 || len(addResult.Failed) != 0 {
		t.Fatalf("repeat archive add result = %s, err = %v", rec.Body.String(), err)
	}
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM tasks WHERE contest_id = $1 AND archive_id = $2",
		contestID, addedArchiveID).Scan(&addedRows); err != nil || addedRows != 2 {
		t.Fatalf("archive copies after repeat = %d, err = %v; want 2", addedRows, err)
	}
	// The archive list tells the interface which variants already contain the task.
	rec = invokeHandler(s.handleArchive, admin, http.MethodGet,
		fmt.Sprintf("/api/admin/archive?contestId=%d", contestID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("archive list: status %d, body %s", rec.Code, rec.Body.String())
	}
	var archiveList []archiveDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &archiveList); err != nil {
		t.Fatalf("decode archive list: %v", err)
	}
	found := false
	for _, a := range archiveList {
		if a.ID == addedArchiveID {
			found = true
			if !a.InContest || len(a.VariantIDs) != 2 || !containsInt64(a.VariantIDs, v1) || !containsInt64(a.VariantIDs, v2) {
				t.Fatalf("archive variant ids = %+v", a)
			}
		}
	}
	if !found {
		t.Fatalf("archive task %d not found in list", addedArchiveID)
	}

	// Removing a copy from a variant without results is allowed.
	rec = invokeHandler(s.handleTaskSave, admin, http.MethodPut, "/api/admin/tasks/x",
		jsonBody(t, map[string]any{
			"title": prefix + "-shared-updated", "statement": "Новое условие", "points": 12, "kind": "text",
			"variantIds": []int64{v2},
		}), "id", strconv.FormatInt(created.ID, 10))
	if rec.Code != http.StatusOK {
		t.Fatalf("remove copy from variant: status %d, body %s", rec.Code, rec.Body.String())
	}
	var left int
	var leftVariant int64
	if err := pool.QueryRow(ctx,
		"SELECT count(*), min(variant_id) FROM tasks WHERE contest_id = $1 AND archive_id = $2",
		contestID, archiveID).Scan(&left, &leftVariant); err != nil || left != 1 || leftVariant != v2 {
		t.Fatalf("remaining copies = %d variant = %d, err = %v; want 1 in %d", left, leftVariant, err, v2)
	}
	// A copy with a participant result cannot be removed from its variant.
	var remainingTaskID int64
	if err := pool.QueryRow(ctx,
		"SELECT id FROM tasks WHERE contest_id = $1 AND archive_id = $2", contestID, archiveID).Scan(&remainingTaskID); err != nil {
		t.Fatalf("remaining task: %v", err)
	}
	if _, err := pool.Exec(ctx,
		"INSERT INTO results (contest_id, user_id, task_id, auto_score) VALUES ($1, $2, $3, 5)",
		contestID, adminID, remainingTaskID); err != nil {
		t.Fatalf("insert result: %v", err)
	}
	rec = invokeHandler(s.handleTaskSave, admin, http.MethodPut, "/api/admin/tasks/x",
		jsonBody(t, map[string]any{
			"title": prefix + "-shared-updated", "statement": "Новое условие", "points": 12, "kind": "text",
			"variantIds": []int64{v1},
		}), "id", strconv.FormatInt(remainingTaskID, 10))
	if rec.Code != http.StatusConflict || responseError(t, rec) != "task_has_results" {
		t.Fatalf("remove copy with results: status %d, body %s", rec.Code, rec.Body.String())
	}
}

func containsInt64(list []int64, v int64) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}
