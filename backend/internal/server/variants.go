package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// --- variants of exams ---

type examVariantDTO struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	Position      int    `json:"position"`
	TaskCount     int    `json:"taskCount"`
	AssignedCount int    `json:"assignedCount"`
}

type variantParticipantDTO struct {
	UserID    int64  `json:"userId"`
	Name      string `json:"name"`
	Group     string `json:"group"`
	Course    *int   `json:"course"`
	VariantID *int64 `json:"variantId"`
}

var errNoVariants = errors.New("no variants")

// uniqueInt64 returns the values without duplicates, preserving their order.
func uniqueInt64(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// variantAllowsTask reports whether a participant with the given assignment
// may work with a task. Outside variant exams every task is available; in a
// variant exam a task belongs to exactly one variant and only its own tasks
// are open to the participant assigned to it.
func variantAllowsTask(variantsEnabled bool, assigned, taskVariant *int64) bool {
	if !variantsEnabled {
		return true
	}
	return assigned != nil && taskVariant != nil && *assigned == *taskVariant
}

// findExamVariant returns the variant assigned to the participant, if any.
func (s *Server) findExamVariant(ctx context.Context, contestID, userID int64) (*examVariantDTO, error) {
	v := &examVariantDTO{}
	err := s.db.QueryRow(ctx,
		`SELECT v.id, v.title, v.position FROM exam_assignments a
		 JOIN exam_variants v ON v.id = a.variant_id
		 WHERE a.contest_id = $1 AND a.user_id = $2`, contestID, userID).
		Scan(&v.ID, &v.Title, &v.Position)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return v, nil
}

// ensureExamVariant returns the participant's variant, assigning one at
// random when none is set. The contest row is locked so concurrent opens see
// the same distribution; a variant with the fewest assigned participants is
// chosen, which keeps the variants balanced as participants arrive.
func (s *Server) ensureExamVariant(ctx context.Context, contestID, userID int64) (*examVariantDTO, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var enabled bool
	if err := tx.QueryRow(ctx, "SELECT variants_enabled FROM contests WHERE id = $1 FOR UPDATE", contestID).Scan(&enabled); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, pgx.ErrNoRows
		}
		return nil, err
	}
	if !enabled {
		return nil, errNoVariants
	}
	v := &examVariantDTO{}
	err = tx.QueryRow(ctx,
		`SELECT v.id, v.title, v.position FROM exam_assignments a
		 JOIN exam_variants v ON v.id = a.variant_id
		 WHERE a.contest_id = $1 AND a.user_id = $2`, contestID, userID).
		Scan(&v.ID, &v.Title, &v.Position)
	if err == nil {
		return v, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	err = tx.QueryRow(ctx,
		`SELECT v.id, v.title, v.position
		 FROM exam_variants v
		 LEFT JOIN exam_assignments a ON a.contest_id = v.contest_id AND a.variant_id = v.id
		 WHERE v.contest_id = $1
		 GROUP BY v.id
		 ORDER BY count(a.user_id) ASC, random()
		 LIMIT 1`, contestID).Scan(&v.ID, &v.Title, &v.Position)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoVariants
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO exam_assignments (contest_id, user_id, variant_id) VALUES ($1, $2, $3)
		 ON CONFLICT (contest_id, user_id) DO NOTHING`,
		contestID, userID, v.ID); err != nil {
		return nil, err
	}
	// If someone assigned a variant concurrently, their choice wins.
	if err := tx.QueryRow(ctx,
		`SELECT v.id, v.title, v.position FROM exam_assignments a
		 JOIN exam_variants v ON v.id = a.variant_id
		 WHERE a.contest_id = $1 AND a.user_id = $2`, contestID, userID).
		Scan(&v.ID, &v.Title, &v.Position); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return v, nil
}

func (s *Server) handleVariantsAdmin(w http.ResponseWriter, r *http.Request, _ *User) {
	ctx := r.Context()
	contestID := pathID(r, "id")
	var enabled bool
	err := s.db.QueryRow(ctx, "SELECT variants_enabled FROM contests WHERE id = $1", contestID).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	rows, err := s.db.Query(ctx,
		`SELECT v.id, v.title, v.position,
		        (SELECT count(*) FROM tasks t WHERE t.variant_id = v.id),
		        (SELECT count(*) FROM exam_assignments a WHERE a.variant_id = v.id)
		 FROM exam_variants v WHERE v.contest_id = $1 ORDER BY v.position, v.id`, contestID)
	if err != nil {
		internal(w, r, err)
		return
	}
	variants := []examVariantDTO{}
	for rows.Next() {
		var v examVariantDTO
		if err := rows.Scan(&v.ID, &v.Title, &v.Position, &v.TaskCount, &v.AssignedCount); err != nil {
			rows.Close()
			internal(w, r, err)
			return
		}
		variants = append(variants, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		internal(w, r, err)
		return
	}
	rows, err = s.db.Query(ctx,
		`SELECT u.id, trim(u.last_name || ' ' || u.first_name || ' ' || u.middle_name), u.study_group, u.course, a.variant_id
		 FROM users u LEFT JOIN exam_assignments a ON a.contest_id = $1 AND a.user_id = u.id
		 WHERE u.role = 'participant'
		 ORDER BY u.study_group, u.last_name, u.first_name, u.id`, contestID)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	participants := []variantParticipantDTO{}
	for rows.Next() {
		var p variantParticipantDTO
		if err := rows.Scan(&p.UserID, &p.Name, &p.Group, &p.Course, &p.VariantID); err != nil {
			internal(w, r, err)
			return
		}
		participants = append(participants, p)
	}
	if err := rows.Err(); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"contestId":       contestID,
		"variantsEnabled": enabled,
		"variants":        variants,
		"participants":    participants,
	})
}

func (s *Server) variantsContest(ctx context.Context, contestID int64) (kind string, enabled bool, err error) {
	err = s.db.QueryRow(ctx, "SELECT kind, variants_enabled FROM contests WHERE id = $1", contestID).Scan(&kind, &enabled)
	return kind, enabled, err
}

func (s *Server) handleVariantCreate(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct {
		Title string `json:"title"`
	}
	if !decode(w, r, &q) {
		return
	}
	q.Title = strings.TrimSpace(q.Title)
	if q.Title == "" {
		fail(w, http.StatusBadRequest, "title_required")
		return
	}
	if len([]rune(q.Title)) > 200 {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	ctx := r.Context()
	contestID := pathID(r, "id")
	kind, enabled, err := s.variantsContest(ctx, contestID)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if kind != KindExam || !enabled {
		fail(w, http.StatusBadRequest, "variants_disabled")
		return
	}
	var v examVariantDTO
	err = s.db.QueryRow(ctx,
		`INSERT INTO exam_variants (contest_id, title, position)
		 VALUES ($1, $2, COALESCE((SELECT max(position) FROM exam_variants WHERE contest_id = $1), 0) + 1)
		 RETURNING id, title, position`, contestID, q.Title).Scan(&v.ID, &v.Title, &v.Position)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		fail(w, http.StatusBadRequest, "variant_title_taken")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	s.invalidate()
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleVariantUpdate(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct {
		Title string `json:"title"`
	}
	if !decode(w, r, &q) {
		return
	}
	q.Title = strings.TrimSpace(q.Title)
	if q.Title == "" {
		fail(w, http.StatusBadRequest, "title_required")
		return
	}
	if len([]rune(q.Title)) > 200 {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	var v examVariantDTO
	err := s.db.QueryRow(r.Context(),
		`UPDATE exam_variants SET title = $2 WHERE id = $1 RETURNING id, title, position`,
		pathID(r, "id"), q.Title).Scan(&v.ID, &v.Title, &v.Position)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		fail(w, http.StatusBadRequest, "variant_title_taken")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	s.invalidate()
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleVariantDelete(w http.ResponseWriter, r *http.Request, _ *User) {
	ctx := r.Context()
	variantID := pathID(r, "id")
	var contestID int64
	err := s.db.QueryRow(ctx, "SELECT contest_id FROM exam_variants WHERE id = $1", variantID).Scan(&contestID)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	var hasTasks bool
	if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM tasks WHERE variant_id = $1)", variantID).Scan(&hasTasks); err != nil {
		internal(w, r, err)
		return
	}
	if hasTasks {
		fail(w, http.StatusConflict, "variant_not_empty")
		return
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM exam_variants WHERE id = $1", variantID); err != nil {
		internal(w, r, err)
		return
	}
	s.invalidate()
	s.lbCache.Delete(contestID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleVariantAssign(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct {
		VariantID *int64 `json:"variantId"` // null returns the participant to random assignment
	}
	if !decode(w, r, &q) {
		return
	}
	ctx := r.Context()
	contestID, userID := pathID(r, "id"), pathID(r, "userId")
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	// Lock the contest like the automatic assignment does, so a manual
	// choice and a simultaneous first opening cannot overwrite each other.
	var kind string
	var enabled bool
	err = tx.QueryRow(ctx, "SELECT kind, variants_enabled FROM contests WHERE id = $1 FOR UPDATE", contestID).Scan(&kind, &enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if kind != KindExam || !enabled {
		fail(w, http.StatusBadRequest, "variants_disabled")
		return
	}
	var role string
	err = tx.QueryRow(ctx, "SELECT role FROM users WHERE id = $1", userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if role != RoleParticipant {
		fail(w, http.StatusBadRequest, "participants_only")
		return
	}
	if q.VariantID == nil {
		if _, err := tx.Exec(ctx, "DELETE FROM exam_assignments WHERE contest_id = $1 AND user_id = $2", contestID, userID); err != nil {
			internal(w, r, err)
			return
		}
	} else {
		var belongs bool
		if err := tx.QueryRow(ctx,
			"SELECT EXISTS (SELECT 1 FROM exam_variants WHERE id = $1 AND contest_id = $2)",
			*q.VariantID, contestID).Scan(&belongs); err != nil {
			internal(w, r, err)
			return
		}
		if !belongs {
			fail(w, http.StatusBadRequest, "variant_not_found")
			return
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO exam_assignments (contest_id, user_id, variant_id) VALUES ($1, $2, $3)
			 ON CONFLICT (contest_id, user_id) DO UPDATE SET variant_id = EXCLUDED.variant_id, assigned_at = now()`,
			contestID, userID, *q.VariantID); err != nil {
			internal(w, r, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	s.lbCache.Delete(contestID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
