package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// handleContestCopy creates a complete independent copy of an olympiad or exam:
// settings, schedule, variants, tasks and archive records are cloned, while
// user submissions, results, resets, finishes and proctoring data are not.
func (s *Server) handleContestCopy(w http.ResponseWriter, r *http.Request, u *User) {
	ctx := r.Context()
	sourceID := pathID(r, "id")
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)

	var src struct {
		Kind                  string
		Title                 string
		Description           string
		SchemaID              *int64
		StartsAt              time.Time
		EndsAt                time.Time
		IsPublished           bool
		MaxAttempts           *int
		VariantsEnabled       bool
		ProctoringEnabled     bool
		ProctoringIntervalSec int
		DynamicScoring        bool
		DynamicRates          []byte
		ProctoringMode        string
		ProctoringQuality     string
	}
	err = tx.QueryRow(ctx,
		`SELECT kind, title, description, schema_id, starts_at, ends_at, is_published, max_attempts,
		        variants_enabled, proctoring_enabled, proctoring_interval_sec, dynamic_scoring, dynamic_rates,
		        proctoring_mode, proctoring_quality
		 FROM contests WHERE id = $1 FOR SHARE`, sourceID).
		Scan(&src.Kind, &src.Title, &src.Description, &src.SchemaID, &src.StartsAt, &src.EndsAt, &src.IsPublished,
			&src.MaxAttempts, &src.VariantsEnabled, &src.ProctoringEnabled, &src.ProctoringIntervalSec,
			&src.DynamicScoring, &src.DynamicRates, &src.ProctoringMode, &src.ProctoringQuality)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	newTitle := src.Title + " (копия)"

	// Copy variants first so task.variant_id can be remapped.
	type variantRow struct {
		id       int64
		title    string
		position int
	}
	var variants []variantRow
	vRows, err := tx.Query(ctx,
		"SELECT id, title, position FROM exam_variants WHERE contest_id = $1 ORDER BY position, id", sourceID)
	if err != nil {
		internal(w, r, err)
		return
	}
	for vRows.Next() {
		var v variantRow
		if err := vRows.Scan(&v.id, &v.title, &v.position); err != nil {
			vRows.Close()
			internal(w, r, err)
			return
		}
		variants = append(variants, v)
	}
	vRows.Close()
	if err := vRows.Err(); err != nil {
		internal(w, r, err)
		return
	}

	var newContestID int64
	err = tx.QueryRow(ctx,
		`INSERT INTO contests (
		   title, description, schema_id, starts_at, ends_at, is_published, created_by, kind,
		   max_attempts, variants_enabled, proctoring_enabled, proctoring_interval_sec,
		   dynamic_scoring, dynamic_rates, proctoring_mode, proctoring_quality
		 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb, $15, $16)
		 RETURNING id`,
		newTitle, src.Description, src.SchemaID, src.StartsAt, src.EndsAt, src.IsPublished, u.ID, src.Kind,
		src.MaxAttempts, src.VariantsEnabled, src.ProctoringEnabled, src.ProctoringIntervalSec,
		src.DynamicScoring, string(src.DynamicRates), src.ProctoringMode, src.ProctoringQuality).Scan(&newContestID)
	if err != nil {
		internal(w, r, err)
		return
	}

	variantMap := make(map[int64]int64, len(variants))
	for _, v := range variants {
		var newID int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO exam_variants (contest_id, title, position) VALUES ($1, $2, $3) RETURNING id`,
			newContestID, v.title, v.position).Scan(&newID); err != nil {
			internal(w, r, err)
			return
		}
		variantMap[v.id] = newID
	}

	type taskRow struct {
		position     int
		variantID    *int64
		archiveID    *int64
		title        string
		statement    string
		points       int
		kind         string
		orderMatters bool
		solutions    []byte
		checks       []byte
		expected     []byte
		options      []byte
		multiple     bool
	}
	var tasks []taskRow
	tRows, err := tx.Query(ctx,
		`SELECT position, variant_id, archive_id, title, statement, points, kind, order_matters,
		        solutions, checks, expected, options, multiple
		 FROM tasks WHERE contest_id = $1 ORDER BY position, id`, sourceID)
	if err != nil {
		internal(w, r, err)
		return
	}
	for tRows.Next() {
		var t taskRow
		if err := tRows.Scan(&t.position, &t.variantID, &t.archiveID, &t.title, &t.statement, &t.points, &t.kind,
			&t.orderMatters, &t.solutions, &t.checks, &t.expected, &t.options, &t.multiple); err != nil {
			tRows.Close()
			internal(w, r, err)
			return
		}
		tasks = append(tasks, t)
	}
	tRows.Close()
	if err := tRows.Err(); err != nil {
		internal(w, r, err)
		return
	}

	archiveIDs := make(map[int64]int64)
	for _, t := range tasks {
		var newVariantID *int64
		if t.variantID != nil {
			mapped, ok := variantMap[*t.variantID]
			if !ok {
				internal(w, r, errors.New("copied task references an unknown variant"))
				return
			}
			newVariantID = &mapped
		}
		var newArchiveID int64
		if t.archiveID != nil {
			if mapped, ok := archiveIDs[*t.archiveID]; ok {
				newArchiveID = mapped
			}
		}
		if newArchiveID == 0 {
			if err := tx.QueryRow(ctx,
				`INSERT INTO task_archive (
				   title, statement, points, kind, order_matters, solutions, checks, options, multiple,
				   contest_title, contest_kind, schema_id, created_at, updated_at
				 ) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8::jsonb, $9, $10, $11, $12, now(), now())
				 RETURNING id`,
				t.title, t.statement, t.points, t.kind, t.orderMatters, string(t.solutions), string(t.checks),
				string(t.options), t.multiple, newTitle, src.Kind, src.SchemaID).Scan(&newArchiveID); err != nil {
				internal(w, r, err)
				return
			}
			if t.archiveID != nil {
				archiveIDs[*t.archiveID] = newArchiveID
			}
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO tasks (
			   contest_id, position, title, statement, points, kind, order_matters,
			   solutions, checks, expected, options, multiple, archive_id, variant_id
			 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::jsonb, $10::jsonb, $11::jsonb, $12, $13, $14)`,
			newContestID, t.position, t.title, t.statement, t.points, t.kind, t.orderMatters,
			string(t.solutions), string(t.checks), string(t.expected), string(t.options), t.multiple,
			newArchiveID, newVariantID); err != nil {
			internal(w, r, err)
			return
		}
	}

	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	s.invalidate()
	writeJSON(w, http.StatusOK, map[string]any{"id": newContestID, "title": newTitle})
}
