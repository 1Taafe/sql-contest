package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestContestCopyCreatesIndependentCopyWithVariants(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	ctx := context.Background()
	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	admin := &User{ID: adminID, Email: prefix + "-admin@example.test", Role: RoleAdmin}
	participantID := insertVariantUser(t, ctx, pool, prefix+"-student@example.test", RoleParticipant, "Студент")

	now := time.Now().UTC().Truncate(time.Second)
	starts := now.Add(-time.Hour)
	ends := now.Add(2 * time.Hour)
	var sourceID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO contests (kind, title, description, starts_at, ends_at, is_published, created_by, max_attempts,
		                       variants_enabled, proctoring_enabled, proctoring_interval_sec, dynamic_scoring,
		                       dynamic_rates, proctoring_mode, proctoring_quality)
		 VALUES ('exam', $1, 'Описание', $2, $3, true, $4, 3, true, true, 15, true, '[100, 70, 50, 40]'::jsonb, 'live', 'high')
		 RETURNING id`, prefix+"-source", starts, ends, adminID).Scan(&sourceID); err != nil {
		t.Fatalf("insert source contest: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, "DELETE FROM contests WHERE id = $1 OR title LIKE $2", sourceID, prefix+"%")
		_, _ = pool.Exec(bg, "DELETE FROM task_archive WHERE contest_title LIKE $1 OR title LIKE $2", prefix+"%", prefix+"%")
		_, _ = pool.Exec(bg, "DELETE FROM users WHERE id IN ($1, $2)", adminID, participantID)
	})

	var v1, v2 int64
	if err := pool.QueryRow(ctx, `INSERT INTO exam_variants (contest_id, title, position) VALUES ($1, $2, 1) RETURNING id`, sourceID, prefix+"-A").Scan(&v1); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO exam_variants (contest_id, title, position) VALUES ($1, $2, 2) RETURNING id`, sourceID, prefix+"-B").Scan(&v2); err != nil {
		t.Fatal(err)
	}
	var a1, a2 int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO task_archive (title, statement, points, kind, solutions, checks, options, multiple, contest_title, contest_kind)
		 VALUES ($1, $2, 5, 'choice', '{}'::jsonb, '{}'::jsonb, '[{"text":"Да","correct":true}]'::jsonb, false, $3, 'exam') RETURNING id`,
		prefix+"-task-1", "Условие 1", prefix+"-source").Scan(&a1); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO task_archive (title, statement, points, kind, order_matters, solutions, checks, options, multiple, contest_title, contest_kind)
		 VALUES ($1, $2, 10, 'sql', true, '{"postgres":"SELECT 1"}'::jsonb, '{}'::jsonb, '[]'::jsonb, false, $3, 'exam') RETURNING id`,
		prefix+"-task-2", "Условие 2", prefix+"-source").Scan(&a2); err != nil {
		t.Fatal(err)
	}
	insertTask := func(contestID, variantID, archiveID int64, position int, title string, points int, kind string, order bool, options string) {
		t.Helper()
		if _, err := pool.Exec(ctx,
			`INSERT INTO tasks (contest_id, position, variant_id, archive_id, title, statement, points, kind, order_matters,
			                    solutions, checks, expected, options, multiple)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, '{}'::jsonb, '{}'::jsonb, '{"postgres":[]}'::jsonb, $10::jsonb, false)`,
			contestID, position, variantID, archiveID, title, "Условие "+title, points, kind, order, options); err != nil {
			t.Fatalf("insert task %s: %v", title, err)
		}
	}
	insertTask(sourceID, v1, a1, 1, prefix+"-A1", 5, "choice", false, `[{"text":"Да","correct":true}]`)
	insertTask(sourceID, v1, a2, 2, prefix+"-A2", 10, "sql", true, `[]`)
	insertTask(sourceID, v2, a1, 1, prefix+"-B1", 5, "choice", false, `[{"text":"Да","correct":true}]`)
	insertTask(sourceID, v2, a2, 2, prefix+"-B2", 10, "sql", true, `[]`)

	// User activity that must not be copied.
	var taskID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM tasks WHERE contest_id = $1 AND variant_id = $2 ORDER BY position LIMIT 1", sourceID, v1).Scan(&taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO submissions (contest_id, task_id, user_id, answer, status, score) VALUES ($1, $2, $3, '"x"', 'wrong', 0)`,
		sourceID, taskID, participantID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO results (contest_id, user_id, task_id, auto_score) VALUES ($1, $2, $3, 3)`,
		sourceID, participantID, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO result_resets (contest_id, user_id, message) VALUES ($1, $2, 'reset')`,
		sourceID, participantID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO contest_finishes (contest_id, user_id) VALUES ($1, $2)`, sourceID, participantID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO exam_assignments (contest_id, user_id, variant_id) VALUES ($1, $2, $3)`, sourceID, participantID, v1); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO proctor_sessions (contest_id, user_id) VALUES ($1, $2)`, sourceID, participantID); err != nil {
		t.Fatal(err)
	}

	rec := invokeHandler(s.handleContestCopy, admin, http.MethodPost, "/api/admin/contests/x/copy", `{}`, "id", itoa(sourceID))
	if rec.Code != http.StatusOK {
		t.Fatalf("copy contest: status %d, body %s", rec.Code, rec.Body.String())
	}
	var copied struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &copied); err != nil || copied.ID == 0 {
		t.Fatalf("decode copy response: %v, body %s", err, rec.Body.String())
	}
	if copied.Title != prefix+"-source (копия)" {
		t.Fatalf("copied title = %q", copied.Title)
	}

	var got struct {
		kind, title, description, mode, quality string
		schemaID                                *int64
		startsAt, endsAt                        time.Time
		published, variants, proctoring         bool
		interval, maxAttempts                   int
		intervalSet, attemptsSet                bool
		dynamic                                 bool
		rates                                   []byte
		createdBy                               int64
	}
	if err := pool.QueryRow(ctx,
		`SELECT kind, title, description, schema_id, starts_at, ends_at, is_published, max_attempts,
		        variants_enabled, proctoring_enabled, proctoring_interval_sec, dynamic_scoring, dynamic_rates,
		        proctoring_mode, proctoring_quality, created_by
		 FROM contests WHERE id = $1`, copied.ID).
		Scan(&got.kind, &got.title, &got.description, &got.schemaID, &got.startsAt, &got.endsAt, &got.published,
			&got.maxAttempts, &got.variants, &got.proctoring, &got.interval, &got.dynamic, &got.rates,
			&got.mode, &got.quality, &got.createdBy); err != nil {
		t.Fatal(err)
	}
	if got.kind != "exam" || got.title != copied.Title || got.description != "Описание" ||
		!got.startsAt.Equal(starts) || !got.endsAt.Equal(ends) || !got.published || !got.variants ||
		!got.proctoring || got.interval != 15 || !got.dynamic || got.mode != "live" || got.quality != "high" ||
		got.maxAttempts != 3 || got.createdBy != adminID || string(got.rates) == "" {
		t.Fatalf("copied contest fields = %+v rates=%s", got, got.rates)
	}

	var newVariants []struct {
		id       int64
		title    string
		position int
	}
	rows, err := pool.Query(ctx, "SELECT id, title, position FROM exam_variants WHERE contest_id = $1 ORDER BY position", copied.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var v struct {
			id       int64
			title    string
			position int
		}
		if err := rows.Scan(&v.id, &v.title, &v.position); err != nil {
			t.Fatal(err)
		}
		newVariants = append(newVariants, v)
	}
	rows.Close()
	if len(newVariants) != 2 || newVariants[0].title != prefix+"-A" || newVariants[1].title != prefix+"-B" ||
		newVariants[0].position != 1 || newVariants[1].position != 2 ||
		newVariants[0].id == v1 || newVariants[1].id == v2 {
		t.Fatalf("copied variants = %+v", newVariants)
	}

	type taskCopy struct {
		position     int
		title        string
		points       int
		kind         string
		orderMatters bool
		archiveID    int64
		variantID    int64
		options      string
		expected     string
	}
	loadTasks := func(contestID int64) []taskCopy {
		t.Helper()
		rs, err := pool.Query(ctx,
			`SELECT position, title, points, kind, order_matters, archive_id, variant_id, options::text, expected::text
			 FROM tasks WHERE contest_id = $1 ORDER BY position, id`, contestID)
		if err != nil {
			t.Fatal(err)
		}
		defer rs.Close()
		var out []taskCopy
		for rs.Next() {
			var c taskCopy
			if err := rs.Scan(&c.position, &c.title, &c.points, &c.kind, &c.orderMatters, &c.archiveID, &c.variantID, &c.options, &c.expected); err != nil {
				t.Fatal(err)
			}
			out = append(out, c)
		}
		return out
	}
	srcTasks := loadTasks(sourceID)
	copyTasks := loadTasks(copied.ID)
	if len(copyTasks) != len(srcTasks) || len(copyTasks) != 4 {
		t.Fatalf("copied tasks count = %d, source = %d", len(copyTasks), len(srcTasks))
	}
	for i := range srcTasks {
		a, b := srcTasks[i], copyTasks[i]
		if a.position != b.position || a.title != b.title || a.points != b.points || a.kind != b.kind ||
			a.orderMatters != b.orderMatters || a.options != b.options || a.expected != b.expected {
			t.Fatalf("task %d differs: src=%+v copy=%+v", i, a, b)
		}
		if a.archiveID == b.archiveID {
			t.Fatalf("task %d shares archive id %d with source", i, a.archiveID)
		}
	}
	// Shared archive groups in variants stay shared in the copy. Tasks are
	// ordered by position, id: A1, B1 (position 1), A2, B2 (position 2).
	if copyTasks[0].archiveID != copyTasks[1].archiveID || copyTasks[2].archiveID != copyTasks[3].archiveID ||
		copyTasks[0].archiveID == copyTasks[2].archiveID {
		t.Fatalf("copied archive grouping = %+v", copyTasks)
	}
	if copyTasks[0].variantID != newVariants[0].id || copyTasks[2].variantID != newVariants[0].id ||
		copyTasks[1].variantID != newVariants[1].id || copyTasks[3].variantID != newVariants[1].id {
		t.Fatalf("copied task variants = %+v", copyTasks)
	}
	var archiveCount int
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM task_archive WHERE contest_title = $1 AND contest_kind = 'exam'", copied.Title).Scan(&archiveCount); err != nil || archiveCount != 2 {
		t.Fatalf("copied archive rows = %d, err = %v", archiveCount, err)
	}

	for table, query := range map[string]string{
		"submissions":      "SELECT count(*) FROM submissions WHERE contest_id = $1",
		"results":          "SELECT count(*) FROM results WHERE contest_id = $1",
		"result_resets":    "SELECT count(*) FROM result_resets WHERE contest_id = $1",
		"contest_finishes": "SELECT count(*) FROM contest_finishes WHERE contest_id = $1",
		"exam_assignments": "SELECT count(*) FROM exam_assignments WHERE contest_id = $1",
		"proctor_sessions": "SELECT count(*) FROM proctor_sessions WHERE contest_id = $1",
	} {
		var n int
		if err := pool.QueryRow(ctx, query, copied.ID).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s copied from source: count=%d err=%v", table, n, err)
		}
	}

	// A missing contest is 404, not a crash.
	rec = invokeHandler(s.handleContestCopy, admin, http.MethodPost, "/api/admin/contests/x/copy", `{}`, "id", "999999999")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("copy missing contest: status %d, body %s", rec.Code, rec.Body.String())
	}
}
