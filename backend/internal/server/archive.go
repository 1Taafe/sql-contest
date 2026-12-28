package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sqlcontest/internal/sandbox"
)

// --- archive of tasks ---

// archiveDTO is a task of the archive. The list cuts the condition and leaves
// the reference solutions out; the other handlers get a record whole.
type archiveDTO struct {
	ID           int64             `json:"id"`
	Title        string            `json:"title"`
	Statement    string            `json:"statement"`
	Points       int               `json:"points"`
	Kind         string            `json:"kind"`
	Manual       bool              `json:"manual"` // graded by the jury
	DBMS         []string          `json:"dbms"`   // the DBMS the task has reference scripts for
	OrderMatters bool              `json:"orderMatters"`
	Solutions    map[string]string `json:"solutions,omitempty"`
	Checks       map[string]string `json:"checks,omitempty"`  // check scripts of a script task
	Options      []choiceOption    `json:"options,omitempty"` // choice tasks
	Multiple     bool              `json:"multiple"`          // choice tasks
	ContestTitle string            `json:"contestTitle"`      // the contest the record came from
	ContestKind  string            `json:"contestKind"`
	SchemaID     *int64            `json:"schemaId"`
	SchemaName   string            `json:"schemaName,omitempty"`
	InContest    bool              `json:"inContest"`            // already added to the contest asked about
	VariantIDs   []int64           `json:"variantIds,omitempty"` // variants of the contest that already have this task
	UpdatedAt    time.Time         `json:"updatedAt"`
}

// archiveFrom is where the records are read from, joined with the name of the schema.
const archiveFrom = ` FROM task_archive a LEFT JOIN db_schemas d ON d.id = a.schema_id`

// archiveListColumns are the columns of the list, the condition cut short.
const archiveListColumns = `a.id, a.title, left(a.statement, 300), a.points, a.kind, a.order_matters, a.solutions, a.checks,
	a.options, a.multiple, a.contest_title, a.contest_kind, a.schema_id, COALESCE(d.name, ''), a.updated_at`

// archiveColumns are the columns of a whole record.
const archiveColumns = `a.id, a.title, a.statement, a.points, a.kind, a.order_matters, a.solutions, a.checks,
	a.options, a.multiple, a.contest_title, a.contest_kind, a.schema_id, COALESCE(d.name, ''), a.updated_at`

func scanArchive(row pgx.Row) (*archiveDTO, error) {
	a := &archiveDTO{DBMS: []string{}}
	var sols, chks, opts, variantIDs []byte
	if err := row.Scan(&a.ID, &a.Title, &a.Statement, &a.Points, &a.Kind, &a.OrderMatters, &sols, &chks, &opts, &a.Multiple,
		&a.ContestTitle, &a.ContestKind, &a.SchemaID, &a.SchemaName, &a.UpdatedAt, &a.InContest, &variantIDs); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(sols, &a.Solutions)
	_ = json.Unmarshal(chks, &a.Checks)
	_ = json.Unmarshal(variantIDs, &a.VariantIDs)
	if a.Kind == "choice" {
		_ = json.Unmarshal(opts, &a.Options)
	}
	a.Manual = a.Kind == "text" || (a.Kind == "script" && len(a.Checks) == 0)
	if a.Kind == "sql" || a.Kind == "script" {
		for _, d := range []string{sandbox.Postgres, sandbox.Oracle} {
			if a.Solutions[d] != "" || a.Checks[d] != "" {
				a.DBMS = append(a.DBMS, d)
			}
		}
	}
	return a, nil
}

// content is the task as it is added to a contest.
func (a *archiveDTO) content() taskContent {
	return taskContent{
		Title: a.Title, Statement: a.Statement, Points: a.Points, Kind: a.Kind, OrderMatters: a.OrderMatters,
		Solutions: a.Solutions, Checks: a.Checks, Options: a.Options, Multiple: a.Multiple,
	}
}

// handleArchive lists the tasks of the archive by search, kind and schema.
// With contestId every record says whether it is already in that contest.
func (s *Server) handleArchive(w http.ResponseWriter, r *http.Request, _ *User) {
	rows, err := s.db.Query(r.Context(),
		`SELECT `+archiveListColumns+`,
		        $4 <> 0 AND EXISTS (SELECT 1 FROM tasks t WHERE t.archive_id = a.id AND t.contest_id = $4),
		        COALESCE((SELECT jsonb_agg(DISTINCT t.variant_id) FROM tasks t
		                  WHERE t.archive_id = a.id AND t.contest_id = $4 AND t.variant_id IS NOT NULL), '[]'::jsonb)`+archiveFrom+`
		 WHERE ($1 = '' OR position(lower($1) IN lower(a.title) || E'\n' || lower(a.statement)) > 0)
		   AND ($2 = '' OR a.kind = $2) AND ($3 = 0 OR a.schema_id = $3)
		 ORDER BY a.id DESC LIMIT 2000`,
		strings.TrimSpace(r.URL.Query().Get("q")), r.URL.Query().Get("kind"), queryInt(r, "schemaId", 0), queryInt(r, "contestId", 0))
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []*archiveDTO{}
	for rows.Next() {
		a, err := scanArchive(rows)
		if err != nil {
			internal(w, r, err)
			return
		}
		a.Solutions, a.Checks = nil, nil
		list = append(list, a)
	}
	writeJSON(w, http.StatusOK, list)
}

// handleArchiveTask returns one task of the archive with its reference solutions.
func (s *Server) handleArchiveTask(w http.ResponseWriter, r *http.Request, _ *User) {
	a, err := scanArchive(s.db.QueryRow(r.Context(), `SELECT `+archiveColumns+`, false, '[]'::jsonb`+archiveFrom+` WHERE a.id = $1`, pathID(r, "id")))
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// handleArchiveDelete removes a task from the archive. The tasks of the
// contests that came from it stay where they are.
func (s *Server) handleArchiveDelete(w http.ResponseWriter, r *http.Request, _ *User) {
	if _, err := s.db.Exec(r.Context(), "DELETE FROM task_archive WHERE id = $1", pathID(r, "id")); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleArchiveAdd adds tasks of the archive to the contest. A task that does
// not fit the contest — a script in an olympiad, a reference solution that
// fails on another schema — is reported instead of added; the others are added.
// In a variant exam one archive task may be added to several variants at once:
// every variant gets its own task copy sharing the same archive record.
func (s *Server) handleArchiveAdd(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct {
		ArchiveIDs []int64 `json:"archiveIds"`
		VariantID  *int64  `json:"variantId"`
		VariantIDs []int64 `json:"variantIds"`
	}
	if !decode(w, r, &q) {
		return
	}
	if len(q.ArchiveIDs) == 0 || len(q.ArchiveIDs) > 100 {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	ctx := r.Context()
	contestID := pathID(r, "id")
	var schemaID *int64
	var contestKind string
	var variantsEnabled bool
	if err := s.db.QueryRow(ctx, "SELECT schema_id, kind, variants_enabled FROM contests WHERE id = $1", contestID).
		Scan(&schemaID, &contestKind, &variantsEnabled); err != nil {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	var variantIDs []int64
	if variantsEnabled {
		variantIDs = q.VariantIDs
		if len(variantIDs) == 0 && q.VariantID != nil {
			variantIDs = []int64{*q.VariantID}
		}
		variantIDs = uniqueInt64(variantIDs)
		if len(variantIDs) == 0 {
			fail(w, http.StatusBadRequest, "variant_required")
			return
		}
		if len(variantIDs) > 100 {
			fail(w, http.StatusBadRequest, "bad_request")
			return
		}
		var belongs int
		if err := s.db.QueryRow(ctx,
			"SELECT count(*) FROM exam_variants WHERE contest_id = $1 AND id = ANY($2::bigint[])",
			contestID, variantIDs).Scan(&belongs); err != nil {
			internal(w, r, err)
			return
		}
		if belongs != len(variantIDs) {
			fail(w, http.StatusBadRequest, "variant_not_found")
			return
		}
	}
	byID := map[int64]*archiveDTO{}
	rows, err := s.db.Query(ctx, `SELECT `+archiveColumns+`, false, '[]'::jsonb`+archiveFrom+` WHERE a.id = ANY($1)`, q.ArchiveIDs)
	if err != nil {
		internal(w, r, err)
		return
	}
	for rows.Next() {
		a, err := scanArchive(rows)
		if err != nil {
			rows.Close()
			internal(w, r, err)
			return
		}
		byID[a.ID] = a
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		internal(w, r, err)
		return
	}

	type addedTask struct {
		ArchiveID int64 `json:"archiveId"`
		TaskID    int64 `json:"taskId"`
	}
	type refusedTask struct {
		ArchiveID int64  `json:"archiveId"`
		Title     string `json:"title"`
		Code      string `json:"code"`
		Detail    string `json:"detail,omitempty"`
	}
	added, refused := []addedTask{}, []refusedTask{}
	type ready struct {
		archiveID     int64
		content       taskContent
		sol, chk, exp []byte
	}
	var list []ready
	seen := map[int64]bool{}
	for _, id := range q.ArchiveIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		a := byID[id]
		if a == nil {
			refused = append(refused, refusedTask{ArchiveID: id, Code: "not_found"})
			continue
		}
		c := a.content()
		expected, serr := s.prepareTask(ctx, contestKind, schemaID, &c)
		if serr != nil {
			refused = append(refused, refusedTask{ArchiveID: id, Title: a.Title, Code: serr.code, Detail: serr.detail})
			continue
		}
		c.VariantID = nil
		sol, _ := json.Marshal(c.Solutions)
		chk, _ := json.Marshal(c.Checks)
		exp, _ := json.Marshal(expected)
		list = append(list, ready{archiveID: id, content: c, sol: sol, chk: chk, exp: exp})
	}
	if len(list) > 0 {
		// The references ran before the transaction: they may take a while.
		tx, err := s.db.Begin(ctx)
		if err != nil {
			internal(w, r, err)
			return
		}
		defer tx.Rollback(ctx)
		for _, it := range list {
			archiveID := it.archiveID
			if variantsEnabled {
				for _, vid := range variantIDs {
					var exists bool
					if err := tx.QueryRow(ctx,
						`SELECT EXISTS (SELECT 1 FROM tasks
						 WHERE contest_id = $1 AND archive_id = $2 AND variant_id = $3)`,
						contestID, archiveID, vid).Scan(&exists); err != nil {
						internal(w, r, err)
						return
					}
					if exists {
						continue
					}
					content := it.content
					v := vid
					content.VariantID = &v
					taskID, err := insertTask(ctx, tx, contestID, &content, it.sol, it.chk, it.exp, nil, &archiveID)
					if err != nil {
						internal(w, r, err)
						return
					}
					added = append(added, addedTask{ArchiveID: archiveID, TaskID: taskID})
				}
				continue
			}
			content := it.content
			content.VariantID = nil
			taskID, err := insertTask(ctx, tx, contestID, &content, it.sol, it.chk, it.exp, nil, &archiveID)
			if err != nil {
				internal(w, r, err)
				return
			}
			added = append(added, addedTask{ArchiveID: archiveID, TaskID: taskID})
		}
		if err := tx.Commit(ctx); err != nil {
			internal(w, r, err)
			return
		}
		s.invalidate()
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": added, "failed": refused})
}
