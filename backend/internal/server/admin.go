package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"sqlcontest/internal/sandbox"
)

const (
	maxScriptLen  = 10 << 20
	maxImageBytes = 3 << 20
	deployTimeout = 3 * time.Minute
)

// --- database schemas ---

type diagramInput struct {
	DiagramType    string  `json:"diagramType"`
	DiagramMermaid string  `json:"diagramMermaid"`
	DiagramImage   *string `json:"diagramImage"` // data URL; null keeps the stored image
}

type parsedDiagram struct {
	typ     string
	mermaid string
	img     []byte
	mime    string
}

type deploymentDTO struct {
	DBMS       string     `json:"dbms"`
	Script     string     `json:"script,omitempty"`
	Status     string     `json:"status"` // ok | error | pending
	Error      string     `json:"error,omitempty"`
	DeployedAt *time.Time `json:"deployedAt"`
}

type diagramDTO struct {
	DiagramType    string `json:"diagramType"`
	DiagramMermaid string `json:"diagramMermaid,omitempty"`
	ImageURL       string `json:"imageUrl,omitempty"`
}

type schemaDTO struct {
	ID             int64                 `json:"id"`
	Name           string                `json:"name"`
	Description    string                `json:"description"`
	DiagramMode    string                `json:"diagramMode"`
	DiagramType    string                `json:"diagramType"`
	DiagramMermaid string                `json:"diagramMermaid"`
	ImageURL       string                `json:"imageUrl,omitempty"`
	Diagrams       map[string]diagramDTO `json:"diagrams,omitempty"`
	Deployments    []deploymentDTO       `json:"deployments"`
	Contests       int                   `json:"contests"`
	UpdatedAt      time.Time             `json:"updatedAt"`
	Warnings       []string              `json:"warnings,omitempty"`
}

func (s *Server) loadSchemas(ctx context.Context, id int64, withScripts bool) ([]*schemaDTO, error) {
	rows, err := s.db.Query(ctx,
		`SELECT d.id, d.name, d.description, d.diagram_mode, d.diagram_type, d.diagram_mermaid, d.diagram_image IS NOT NULL, d.updated_at,
		        (SELECT count(*) FROM contests c WHERE c.schema_id = d.id)
		 FROM db_schemas d WHERE $1 = 0 OR d.id = $1 ORDER BY d.id DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []*schemaDTO{}
	byID := map[int64]*schemaDTO{}
	for rows.Next() {
		d := &schemaDTO{Deployments: []deploymentDTO{}}
		var hasImage bool
		if err := rows.Scan(&d.ID, &d.Name, &d.Description, &d.DiagramMode, &d.DiagramType, &d.DiagramMermaid, &hasImage, &d.UpdatedAt, &d.Contests); err != nil {
			return nil, err
		}
		if hasImage {
			d.ImageURL = "/api/schemas/" + itoa(d.ID) + "/image?v=" + d.UpdatedAt.Format("20060102150405")
		}
		list = append(list, d)
		byID[d.ID] = d
	}
	rows.Close()
	if withScripts {
		rows, err = s.db.Query(ctx,
			`SELECT schema_id, dbms, diagram_type, diagram_mermaid, diagram_image IS NOT NULL, updated_at
			 FROM db_schema_diagrams WHERE $1 = 0 OR schema_id = $1 ORDER BY dbms DESC`, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var sid int64
			var dbms string
			var d diagramDTO
			var hasImage bool
			var updated time.Time
			if err := rows.Scan(&sid, &dbms, &d.DiagramType, &d.DiagramMermaid, &hasImage, &updated); err != nil {
				rows.Close()
				return nil, err
			}
			if hasImage {
				d.ImageURL = "/api/schemas/" + itoa(sid) + "/image?dbms=" + dbms + "&v=" + updated.Format("20060102150405")
			}
			if target := byID[sid]; target != nil {
				if target.Diagrams == nil {
					target.Diagrams = map[string]diagramDTO{}
				}
				target.Diagrams[dbms] = d
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	rows, err = s.db.Query(ctx, `SELECT schema_id, dbms, script, status, error, deployed_at FROM db_schema_deployments WHERE $1 = 0 OR schema_id = $1 ORDER BY dbms DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sid int64
		var dep deploymentDTO
		if err := rows.Scan(&sid, &dep.DBMS, &dep.Script, &dep.Status, &dep.Error, &dep.DeployedAt); err != nil {
			return nil, err
		}
		if !withScripts {
			dep.Script = ""
		}
		if d := byID[sid]; d != nil {
			d.Deployments = append(d.Deployments, dep)
		}
	}
	return list, rows.Err()
}

func (s *Server) handleSchemas(w http.ResponseWriter, r *http.Request, _ *User) {
	list, err := s.loadSchemas(r.Context(), 0, false)
	if err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) writeSchema(w http.ResponseWriter, r *http.Request, id int64, warnings []string) {
	list, err := s.loadSchemas(context.WithoutCancel(r.Context()), id, true)
	if err != nil {
		internal(w, r, err)
		return
	}
	if len(list) == 0 {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	list[0].Warnings = warnings
	writeJSON(w, http.StatusOK, list[0])
}

func (s *Server) handleSchema(w http.ResponseWriter, r *http.Request, _ *User) {
	s.writeSchema(w, r, pathID(r, "id"), nil)
}

var imageMimes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true, "image/gif": true}

// parseDataURL decodes a "data:image/png;base64,..." string sent by the browser.
func parseDataURL(v string) ([]byte, string, bool) {
	head, data, ok := strings.Cut(v, ",")
	mime, isB64 := strings.CutSuffix(strings.TrimPrefix(head, "data:"), ";base64")
	if !ok || !isB64 || !imageMimes[mime] {
		return nil, "", false
	}
	img, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(img) == 0 || len(img) > maxImageBytes {
		return nil, "", false
	}
	return img, mime, true
}

func (s *Server) handleSchemaSave(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct {
		Name           string                  `json:"name"`
		Description    string                  `json:"description"`
		DiagramMode    string                  `json:"diagramMode"`
		DiagramType    string                  `json:"diagramType"`
		DiagramMermaid string                  `json:"diagramMermaid"`
		DiagramImage   *string                 `json:"diagramImage"` // data URL; null keeps the stored image
		Diagrams       map[string]diagramInput `json:"diagrams"`
		Scripts        map[string]string       `json:"scripts"`
	}
	if !decode(w, r, &q) {
		return
	}
	q.Name = strings.TrimSpace(q.Name)
	if q.Name == "" {
		fail(w, http.StatusBadRequest, "title_required")
		return
	}
	if q.DiagramMode != "per-dbms" {
		q.DiagramMode = "single"
	}
	var img []byte
	var mime string
	perDBMS := map[string]parsedDiagram{}
	if q.DiagramMode == "single" {
		if q.DiagramType != "image" && q.DiagramType != "mermaid" {
			q.DiagramType = "none"
		}
		if q.DiagramImage != nil {
			var ok bool
			if img, mime, ok = parseDataURL(*q.DiagramImage); !ok {
				fail(w, http.StatusBadRequest, "invalid_image")
				return
			}
		}
	} else {
		q.DiagramType, q.DiagramMermaid = "none", ""
		for _, dbms := range []string{sandbox.Postgres, sandbox.Oracle} {
			in, ok := q.Diagrams[dbms]
			if !ok {
				continue
			}
			d := parsedDiagram{typ: in.DiagramType, mermaid: in.DiagramMermaid}
			if d.typ != "image" && d.typ != "mermaid" {
				d.typ = "none"
			}
			if in.DiagramImage != nil {
				var parsed bool
				if d.img, d.mime, parsed = parseDataURL(*in.DiagramImage); !parsed {
					fail(w, http.StatusBadRequest, "invalid_image")
					return
				}
			}
			perDBMS[dbms] = d
		}
	}
	for _, script := range q.Scripts {
		if len(script) > maxScriptLen {
			fail(w, http.StatusBadRequest, "script_too_long")
			return
		}
	}

	// Deployment may outlive an impatient client; never leave it half done.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), deployTimeout)
	defer cancel()
	id := pathID(r, "id")
	var err error
	if r.Method == http.MethodPost {
		if q.DiagramMode == "single" {
			err = s.db.QueryRow(ctx,
				`INSERT INTO db_schemas (name, description, diagram_mode, diagram_type, diagram_mermaid, diagram_image, diagram_mime)
				 VALUES ($1, $2, 'single', $3, $4, $5, $6) RETURNING id`, q.Name, q.Description, q.DiagramType, q.DiagramMermaid, img, mime).Scan(&id)
		} else {
			err = s.db.QueryRow(ctx,
				`INSERT INTO db_schemas (name, description, diagram_mode) VALUES ($1, $2, 'per-dbms') RETURNING id`,
				q.Name, q.Description).Scan(&id)
		}
	} else if q.DiagramMode == "single" {
		err = s.db.QueryRow(ctx,
			`UPDATE db_schemas SET name = $2, description = $3, diagram_mode = 'single', diagram_type = $4, diagram_mermaid = $5,
			        diagram_image = COALESCE($6, diagram_image), diagram_mime = CASE WHEN $6::bytea IS NULL THEN diagram_mime ELSE $7 END,
			        updated_at = now()
			 WHERE id = $1 RETURNING id`, id, q.Name, q.Description, q.DiagramType, q.DiagramMermaid, img, mime).Scan(&id)
	} else {
		err = s.db.QueryRow(ctx,
			`UPDATE db_schemas SET name = $2, description = $3, diagram_mode = 'per-dbms', updated_at = now()
			 WHERE id = $1 RETURNING id`, id, q.Name, q.Description).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if q.DiagramMode == "per-dbms" {
		for _, dbms := range []string{sandbox.Postgres, sandbox.Oracle} {
			d, ok := perDBMS[dbms]
			if !ok {
				continue
			}
			if _, err := s.db.Exec(ctx,
				`INSERT INTO db_schema_diagrams (schema_id, dbms, diagram_type, diagram_mermaid, diagram_image, diagram_mime, updated_at)
				 VALUES ($1, $2, $3, $4, $5, $6, now())
				 ON CONFLICT (schema_id, dbms) DO UPDATE SET
				        diagram_type = EXCLUDED.diagram_type,
				        diagram_mermaid = EXCLUDED.diagram_mermaid,
				        diagram_image = COALESCE(EXCLUDED.diagram_image, db_schema_diagrams.diagram_image),
				        diagram_mime = CASE WHEN EXCLUDED.diagram_image IS NULL THEN db_schema_diagrams.diagram_mime ELSE EXCLUDED.diagram_mime END,
				        updated_at = now()`,
				id, dbms, d.typ, d.mermaid, d.img, d.mime); err != nil {
				internal(w, r, err)
				return
			}
		}
	}

	// Deploy only what has changed: redeploying drops and recreates the tables.
	current := map[string]deploymentDTO{}
	if list, err := s.loadSchemas(ctx, id, true); err == nil && len(list) == 1 {
		for _, d := range list[0].Deployments {
			current[d.DBMS] = d
		}
	}
	changed := false
	for _, dbms := range []string{sandbox.Postgres, sandbox.Oracle} {
		script := strings.TrimSpace(q.Scripts[dbms])
		cur, exists := current[dbms]
		switch {
		case script == "" && exists:
			if err := s.sb.Drop(ctx, dbms, id); err != nil {
				slog.Warn("cannot drop schema", "dbms", dbms, "schema", id, "err", err)
			}
			if _, err := s.db.Exec(ctx, "DELETE FROM db_schema_deployments WHERE schema_id = $1 AND dbms = $2", id, dbms); err != nil {
				internal(w, r, err)
				return
			}
			changed = true
		case script != "" && (!exists || cur.Script != script || cur.Status != "ok"):
			if err := s.deploy(ctx, id, dbms, script); err != nil {
				internal(w, r, err)
				return
			}
			changed = true
		}
	}
	var warnings []string
	if changed {
		warnings = s.recomputeExpected(ctx, id)
	}
	s.invalidate()
	s.writeSchema(w, r, id, warnings)
}

// deploy runs the script in the DBMS and records the outcome. The returned
// error concerns the application database only: a failed script is an outcome.
func (s *Server) deploy(ctx context.Context, schemaID int64, dbms, script string) error {
	status, errText := "ok", ""
	if err := s.sb.Deploy(ctx, dbms, schemaID, script); err != nil {
		status, errText = "error", err.Error()
		if errors.Is(err, sandbox.ErrUnavailable) {
			errText = "СУБД не подключена или недоступна"
		}
		slog.Warn("schema deployment failed", "dbms", dbms, "schema", schemaID, "err", err)
	}
	_, err := s.db.Exec(ctx,
		`INSERT INTO db_schema_deployments (schema_id, dbms, script, status, error, deployed_at) VALUES ($1, $2, $3, $4, $5, now())
		 ON CONFLICT (schema_id, dbms) DO UPDATE SET script = EXCLUDED.script, status = EXCLUDED.status, error = EXCLUDED.error, deployed_at = now()`,
		schemaID, dbms, script, status, errText)
	return err
}

// handleSchemaDeploy redeploys the stored scripts, e.g. after a DBMS was recreated.
func (s *Server) handleSchemaDeploy(w http.ResponseWriter, r *http.Request, _ *User) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), deployTimeout)
	defer cancel()
	id := pathID(r, "id")
	list, err := s.loadSchemas(ctx, id, true)
	if err != nil {
		internal(w, r, err)
		return
	}
	if len(list) == 0 {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	for _, d := range list[0].Deployments {
		if err := s.deploy(ctx, id, d.DBMS, d.Script); err != nil {
			internal(w, r, err)
			return
		}
	}
	warnings := s.recomputeExpected(ctx, id)
	s.invalidate()
	s.writeSchema(w, r, id, warnings)
}

func (s *Server) handleSchemaDelete(w http.ResponseWriter, r *http.Request, _ *User) {
	id := pathID(r, "id")
	_, err := s.db.Exec(r.Context(), "DELETE FROM db_schemas WHERE id = $1", id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		fail(w, http.StatusConflict, "schema_in_use")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	for _, dbms := range s.sb.Names() {
		if err := s.sb.Drop(context.WithoutCancel(r.Context()), dbms, id); err != nil {
			slog.Warn("cannot drop schema", "dbms", dbms, "schema", id, "err", err)
		}
	}
	s.invalidate()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleSchemaQuery lets the administrator try a query while writing a task.
func (s *Server) handleSchemaQuery(w http.ResponseWriter, r *http.Request, _ *User) {
	var q answerReq
	if !decode(w, r, &q) {
		return
	}
	if out, _, ok := s.execute(w, r, q.DBMS, pathID(r, "id"), q.Answer); ok {
		writeJSON(w, http.StatusOK, out)
	}
}

// handleSchemaScript lets the administrator try the reference script of a
// script task together with its check, as a submission would be checked.
func (s *Server) handleSchemaScript(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct {
		DBMS   string `json:"dbms"`
		Script string `json:"script"`
		Check  string `json:"check"`
	}
	if !decode(w, r, &q) {
		return
	}
	id := pathID(r, "id")
	hashes, err := s.schemaHashes(r.Context(), id)
	if err != nil {
		internal(w, r, err)
		return
	}
	hash, ok := hashes[q.DBMS]
	if !ok {
		fail(w, http.StatusBadRequest, "dbms_unavailable")
		return
	}
	if run, ok := s.runScript(w, r, q.DBMS, id, hash, q.Script, q.Check); ok {
		writeJSON(w, http.StatusOK, newScriptOutcome(run))
	}
}

// --- tasks ---

// solutionError describes why a reference solution cannot be used.
type solutionError struct{ code, detail string }

// computeExpected runs the reference solutions and returns their results,
// which submissions are later compared with.
func (s *Server) computeExpected(ctx context.Context, schemaID int64, solutions map[string]string) (map[string]*sandbox.Result, *solutionError) {
	expected := map[string]*sandbox.Result{}
	for dbms, query := range solutions {
		res, _, err := s.sb.Run(ctx, dbms, schemaID, query)
		var ve *sandbox.ValidationError
		switch {
		case errors.As(err, &ve):
			return nil, &solutionError{ve.Code, dbms}
		case errors.Is(err, sandbox.ErrUnavailable):
			return nil, &solutionError{"dbms_unavailable", dbms}
		case err != nil:
			return nil, &solutionError{"solution_failed", dbms + ": " + err.Error()}
		case res.Truncated:
			return nil, &solutionError{"solution_too_many_rows", dbms}
		}
		expected[dbms] = res
	}
	return expected, nil
}

// scriptErrorText describes the failure of a statement of a script for the administrator.
func scriptErrorText(run *sandbox.ScriptRun) string {
	part := "решение"
	if run.InCheck {
		part = "проверочный скрипт"
	}
	out := newScriptOutcome(run)
	return fmt.Sprintf("%s, команда №%d: %s", part, run.FailedAt+1, out.DBError+out.ErrorCode)
}

// computeScriptExpected runs the reference script of a script task for each
// DBMS followed by the check script and returns the results of the check:
// a submission passes when the check gives the same after the participant's
// script. A task without check scripts is graded by hand; its reference
// scripts are only verified to run.
func (s *Server) computeScriptExpected(ctx context.Context, schemaID int64, solutions, checks map[string]string) (map[string][]*sandbox.Result, *solutionError) {
	hashes, err := s.schemaHashes(ctx, schemaID)
	if err != nil {
		return nil, &solutionError{"internal", err.Error()}
	}
	expected := map[string][]*sandbox.Result{}
	for _, dbms := range []string{sandbox.Postgres, sandbox.Oracle} {
		script := solutions[dbms]
		if script == "" {
			continue
		}
		hash, ok := hashes[dbms]
		if !ok {
			return nil, &solutionError{"dbms_unavailable", dbms}
		}
		check := checkFor(checks, dbms)
		tpl := s.template(schemaID, dbms, hash)
		run, err := s.sb.RunScript(ctx, dbms, tpl, script, check)
		var ve *sandbox.ValidationError
		var ce *sandbox.CopyError
		switch {
		case errors.As(err, &ve):
			return nil, &solutionError{ve.Code, dbms}
		case errors.As(err, &ce):
			return nil, &solutionError{"copy_failed", dbms + ": " + ce.Msg}
		case errors.Is(err, sandbox.ErrUnavailable), errors.Is(err, sandbox.ErrBusy):
			return nil, &solutionError{"dbms_unavailable", dbms}
		case err != nil:
			return nil, &solutionError{"solution_failed", dbms + ": " + err.Error()}
		case run.Err != nil:
			return nil, &solutionError{"solution_failed", dbms + ", " + scriptErrorText(run)}
		case check != "" && len(run.Check) == 0:
			return nil, &solutionError{"check_no_results", dbms}
		}
		for _, res := range run.Check {
			if res.Truncated {
				return nil, &solutionError{"solution_too_many_rows", dbms}
			}
		}
		if check != "" {
			expected[dbms] = run.Check
		}
		// The task is ready: let the first participants find the copies built.
		s.sb.WarmCopies(dbms, tpl)
	}
	return expected, nil
}

// recomputeExpected rebuilds the reference results of all tasks that use the
// schema after its data may have changed. Returns human-readable warnings.
func (s *Server) recomputeExpected(ctx context.Context, schemaID int64) []string {
	rows, err := s.db.Query(ctx,
		`SELECT t.id, t.title, c.title, t.kind, t.solutions, t.checks FROM tasks t JOIN contests c ON c.id = t.contest_id
		 WHERE c.schema_id = $1 AND t.kind IN ('sql', 'script') ORDER BY c.id, t.position`, schemaID)
	if err != nil {
		return []string{err.Error()}
	}
	type item struct {
		id                   int64
		title, contest, kind string
		solutions, checks    map[string]string
	}
	var items []item
	for rows.Next() {
		var it item
		var sols, checks []byte
		if err := rows.Scan(&it.id, &it.title, &it.contest, &it.kind, &sols, &checks); err == nil &&
			json.Unmarshal(sols, &it.solutions) == nil && json.Unmarshal(checks, &it.checks) == nil {
			items = append(items, it)
		}
	}
	rows.Close()
	var warnings []string
	for _, it := range items {
		var expected any
		var serr *solutionError
		if it.kind == "script" {
			expected, serr = s.computeScriptExpected(ctx, schemaID, it.solutions, it.checks)
		} else {
			expected, serr = s.computeExpected(ctx, schemaID, it.solutions)
		}
		if serr != nil {
			// Keep nothing stale: the task rejects submissions until it is fixed.
			expected = map[string]any{}
			warnings = append(warnings, fmt.Sprintf("«%s» / «%s»: %s %s", it.contest, it.title, serr.code, serr.detail))
		}
		body, _ := json.Marshal(expected)
		if _, err := s.db.Exec(ctx, "UPDATE tasks SET expected = $2::jsonb WHERE id = $1", it.id, string(body)); err != nil {
			warnings = append(warnings, err.Error())
		}
	}
	return warnings
}

// taskContent is what a task consists of: what the administrator fills in
// and what the archive of tasks keeps.
type taskContent struct {
	Title        string            `json:"title"`
	Statement    string            `json:"statement"`
	Points       int               `json:"points"`
	Kind         string            `json:"kind"`
	OrderMatters bool              `json:"orderMatters"`
	Solutions    map[string]string `json:"solutions"`
	Checks       map[string]string `json:"checks"`    // script tasks
	Options      []choiceOption    `json:"options"`   // choice tasks
	Multiple     bool              `json:"multiple"`  // choice tasks: several answers may be correct
	VariantID    *int64            `json:"variantId"` // variant of an exam (null outside variant exams)
}

// prepareTask drops the empty reference solutions and check scripts of the
// task, and those of the DBMS where the schema of the contest is not deployed
// (participants cannot solve there, and the editors offer just the deployed
// ones), then runs the references on the schema, returning their results. The
// contest must suit the kind of the task: scripts are for exams only and SQL
// needs a schema.
func (s *Server) prepareTask(ctx context.Context, contestKind string, schemaID *int64, c *taskContent) (any, *solutionError) {
	solutions := map[string]string{}
	checks := map[string]string{}
	var expected any = map[string]*sandbox.Result{}
	if c.Kind == "text" {
		c.Solutions, c.Checks, c.Options, c.Multiple = solutions, checks, []choiceOption{}, false
		return expected, nil
	}
	if c.Kind == "choice" {
		options, serr := normalizeChoiceOptions(c.Options, c.Multiple)
		if serr != nil {
			return nil, serr
		}
		c.Solutions, c.Checks, c.Options = solutions, checks, options
		return expected, nil
	}
	if c.Kind == "script" && contestKind != KindExam {
		return nil, &solutionError{"script_exam_only", ""}
	}
	if schemaID == nil {
		return nil, &solutionError{"no_schema", ""}
	}
	deployed, err := s.schemaHashes(ctx, *schemaID)
	if err != nil {
		return nil, &solutionError{"internal", err.Error()}
	}
	keep := func(all map[string]string) map[string]string {
		out := map[string]string{}
		for dbms, text := range all {
			if deployed[dbms] != "" && strings.TrimSpace(text) != "" {
				out[dbms] = text
			}
		}
		return out
	}
	solutions = keep(c.Solutions)
	if c.Kind == "script" {
		checks = keep(c.Checks)
		if len(checks) > 0 && len(solutions) == 0 {
			return nil, &solutionError{"solution_required", ""}
		}
		exp, serr := s.computeScriptExpected(ctx, *schemaID, solutions, checks)
		if serr != nil {
			return nil, serr
		}
		expected = exp
	} else {
		if len(solutions) == 0 {
			return nil, &solutionError{"solution_required", ""}
		}
		exp, serr := s.computeExpected(ctx, *schemaID, solutions)
		if serr != nil {
			return nil, serr
		}
		expected = exp
	}
	c.Solutions, c.Checks, c.Options, c.Multiple = solutions, checks, []choiceOption{}, false
	return expected, nil
}

// insertTask adds a task to the contest, after the last one unless a position
// is given, and links it to its record in the archive when it has one.
func insertTask(ctx context.Context, tx pgx.Tx, contestID int64, c *taskContent, sol, chk, exp []byte, position *int, archiveID *int64) (int64, error) {
	opts, _ := json.Marshal(c.Options)
	var id int64
	err := tx.QueryRow(ctx,
		`INSERT INTO tasks (contest_id, position, title, statement, points, kind, order_matters, solutions, checks, expected, options, multiple, archive_id, variant_id)
		 VALUES ($1, COALESCE($2, (SELECT COALESCE(max(position), 0) + 1 FROM tasks
		                          WHERE contest_id = $1 AND variant_id IS NOT DISTINCT FROM $14::bigint)),
		         $3, $4, $5, $6, $7, $8::jsonb, $9::jsonb, $10::jsonb, $11::jsonb, $12, $13, $14)
		 RETURNING id`, contestID, position, c.Title, c.Statement, c.Points, c.Kind, c.OrderMatters, string(sol), string(chk), string(exp),
		string(opts), c.Multiple, archiveID, c.VariantID).Scan(&id)
	return id, err
}

// archiveInsert puts a task into the archive of tasks and returns the id of its record.
func archiveInsert(ctx context.Context, tx pgx.Tx, c *taskContent, sol, chk []byte, contestTitle, contestKind string, schemaID *int64) (int64, error) {
	opts, _ := json.Marshal(c.Options)
	var id int64
	err := tx.QueryRow(ctx,
		`INSERT INTO task_archive (title, statement, points, kind, order_matters, solutions, checks, options, multiple, contest_title, contest_kind, schema_id)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8::jsonb, $9, $10, $11, $12) RETURNING id`,
		c.Title, c.Statement, c.Points, c.Kind, c.OrderMatters, string(sol), string(chk), string(opts), c.Multiple,
		contestTitle, contestKind, schemaID).Scan(&id)
	return id, err
}

func (s *Server) handleTaskSave(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct {
		taskContent
		Position   *int    `json:"position"`
		VariantIDs []int64 `json:"variantIds"`
	}
	if !decode(w, r, &q) {
		return
	}
	q.Title = strings.TrimSpace(q.Title)
	switch {
	case q.Title == "":
		fail(w, http.StatusBadRequest, "title_required")
		return
	case q.Kind != "sql" && q.Kind != "script" && q.Kind != "text" && q.Kind != "choice":
		fail(w, http.StatusBadRequest, "bad_request")
		return
	case q.Points < 0 || q.Points > 100000:
		fail(w, http.StatusBadRequest, "invalid_score")
		return
	}
	ctx := r.Context()
	creating := r.Method == http.MethodPost
	id := pathID(r, "id")
	contestID := id
	var existingVariant *int64
	var existingArchiveID *int64
	if !creating {
		if err := s.db.QueryRow(ctx, "SELECT contest_id, variant_id, archive_id FROM tasks WHERE id = $1", id).
			Scan(&contestID, &existingVariant, &existingArchiveID); err != nil {
			fail(w, http.StatusNotFound, "not_found")
			return
		}
	}
	var schemaID *int64
	var contestKind, contestTitle string
	var variantsEnabled bool
	if err := s.db.QueryRow(ctx, "SELECT schema_id, kind, title, variants_enabled FROM contests WHERE id = $1", contestID).
		Scan(&schemaID, &contestKind, &contestTitle, &variantsEnabled); err != nil {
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
		first := variantIDs[0]
		q.VariantID = &first
	} else {
		q.VariantID = nil
	}

	expected, serr := s.prepareTask(ctx, contestKind, schemaID, &q.taskContent)
	if serr != nil {
		fail(w, http.StatusBadRequest, serr.code, serr.detail)
		return
	}
	sol, _ := json.Marshal(q.Solutions)
	chk, _ := json.Marshal(q.Checks)
	opt, _ := json.Marshal(q.Options)
	exp, _ := json.Marshal(expected)

	// The task and its record in the archive are saved together.
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	if creating {
		var archiveID int64
		if archiveID, err = archiveInsert(ctx, tx, &q.taskContent, sol, chk, contestTitle, contestKind, schemaID); err != nil {
			internal(w, r, err)
			return
		}
		ids := make([]int64, 0, max(1, len(variantIDs)))
		if variantsEnabled {
			for _, vid := range variantIDs {
				content := q.taskContent
				v := vid
				content.VariantID = &v
				taskID, err := insertTask(ctx, tx, contestID, &content, sol, chk, exp, q.Position, &archiveID)
				if err != nil {
					internal(w, r, err)
					return
				}
				ids = append(ids, taskID)
			}
		} else {
			content := q.taskContent
			content.VariantID = nil
			taskID, err := insertTask(ctx, tx, contestID, &content, sol, chk, exp, q.Position, &archiveID)
			if err != nil {
				internal(w, r, err)
				return
			}
			ids = append(ids, taskID)
		}
		if err := tx.Commit(ctx); err != nil {
			internal(w, r, err)
			return
		}
		s.invalidate()
		writeJSON(w, http.StatusOK, map[string]any{"id": ids[0], "ids": ids})
		return
	}

	if !variantsEnabled {
		if _, err = tx.Exec(ctx,
			`UPDATE tasks SET position = COALESCE($2, position), title = $3, statement = $4, points = $5, kind = $6, order_matters = $7,
			        solutions = $8::jsonb, checks = $9::jsonb, expected = $10::jsonb, options = $11::jsonb, multiple = $12,
			        variant_id = $13 WHERE id = $1`,
			id, q.Position, q.Title, q.Statement, q.Points, q.Kind, q.OrderMatters, string(sol), string(chk), string(exp),
			string(opt), q.Multiple, q.VariantID); err == nil {
			// A task removed from the archive has no record to update.
			_, err = tx.Exec(ctx,
				`UPDATE task_archive SET title = $2, statement = $3, points = $4, kind = $5, order_matters = $6, solutions = $7::jsonb,
				        checks = $8::jsonb, options = $9::jsonb, multiple = $10, contest_title = $11, contest_kind = $12,
				        schema_id = $13, updated_at = now()
				 WHERE id = (SELECT archive_id FROM tasks WHERE id = $1)`,
				id, q.Title, q.Statement, q.Points, q.Kind, q.OrderMatters, string(sol), string(chk), string(opt), q.Multiple,
				contestTitle, contestKind, schemaID)
		}
		if err != nil {
			internal(w, r, err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			internal(w, r, err)
			return
		}
		s.invalidate()
		writeJSON(w, http.StatusOK, map[string]any{"id": id})
		return
	}

	// A task can belong to several variants. Copies share one archive record,
	// which also identifies the whole group when it is edited.
	archiveID := existingArchiveID
	if archiveID == nil {
		var createdArchiveID int64
		if createdArchiveID, err = archiveInsert(ctx, tx, &q.taskContent, sol, chk, contestTitle, contestKind, schemaID); err != nil {
			internal(w, r, err)
			return
		}
		archiveID = &createdArchiveID
		if _, err = tx.Exec(ctx, "UPDATE tasks SET archive_id = $2 WHERE id = $1", id, *archiveID); err != nil {
			internal(w, r, err)
			return
		}
	}
	groupRows, err := tx.Query(ctx,
		"SELECT id, variant_id FROM tasks WHERE contest_id = $1 AND archive_id = $2", contestID, *archiveID)
	if err != nil {
		internal(w, r, err)
		return
	}
	type groupTask struct {
		id        int64
		variantID *int64
	}
	var group []groupTask
	for groupRows.Next() {
		var g groupTask
		if err := groupRows.Scan(&g.id, &g.variantID); err != nil {
			groupRows.Close()
			internal(w, r, err)
			return
		}
		group = append(group, g)
	}
	groupRows.Close()
	if err := groupRows.Err(); err != nil {
		internal(w, r, err)
		return
	}
	selected := make(map[int64]bool, len(variantIDs))
	for _, vid := range variantIDs {
		selected[vid] = true
	}
	existingVariants := make(map[int64]bool, len(group))
	for _, g := range group {
		if g.variantID == nil {
			continue
		}
		if selected[*g.variantID] {
			existingVariants[*g.variantID] = true
			continue
		}
		var inUse bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM submissions WHERE task_id = $1) OR EXISTS (SELECT 1 FROM results WHERE task_id = $1)`,
			g.id).Scan(&inUse); err != nil {
			internal(w, r, err)
			return
		}
		if inUse {
			fail(w, http.StatusConflict, "task_has_results")
			return
		}
		if _, err := tx.Exec(ctx, "DELETE FROM tasks WHERE id = $1", g.id); err != nil {
			internal(w, r, err)
			return
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE tasks SET title = $2, statement = $3, points = $4, kind = $5, order_matters = $6,
		        solutions = $7::jsonb, checks = $8::jsonb, expected = $9::jsonb, options = $10::jsonb, multiple = $11
		 WHERE contest_id = $1 AND archive_id = $12`,
		contestID, q.Title, q.Statement, q.Points, q.Kind, q.OrderMatters, string(sol), string(chk), string(exp),
		string(opt), q.Multiple, *archiveID); err != nil {
		internal(w, r, err)
		return
	}
	for _, vid := range variantIDs {
		if existingVariants[vid] {
			continue
		}
		content := q.taskContent
		v := vid
		content.VariantID = &v
		if _, err := insertTask(ctx, tx, contestID, &content, sol, chk, exp, q.Position, archiveID); err != nil {
			internal(w, r, err)
			return
		}
	}
	if q.Position != nil && existingVariant != nil && selected[*existingVariant] {
		if _, err := tx.Exec(ctx, "UPDATE tasks SET position = $2 WHERE id = $1", id, *q.Position); err != nil {
			internal(w, r, err)
			return
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE task_archive SET title = $2, statement = $3, points = $4, kind = $5, order_matters = $6, solutions = $7::jsonb,
		        checks = $8::jsonb, options = $9::jsonb, multiple = $10, contest_title = $11, contest_kind = $12,
		        schema_id = $13, updated_at = now()
		 WHERE id = $1`,
		*archiveID, q.Title, q.Statement, q.Points, q.Kind, q.OrderMatters, string(sol), string(chk), string(opt), q.Multiple,
		contestTitle, contestKind, schemaID); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	s.invalidate()
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) handleTaskDelete(w http.ResponseWriter, r *http.Request, _ *User) {
	if _, err := s.db.Exec(r.Context(), "DELETE FROM tasks WHERE id = $1", pathID(r, "id")); err != nil {
		internal(w, r, err)
		return
	}
	s.invalidate()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- users and invites ---

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request, _ *User) {
	rows, err := s.db.Query(r.Context(), `SELECT `+userColumns+` FROM users u ORDER BY u.role, u.last_name, u.first_name, u.id LIMIT 5000`)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []*User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			internal(w, r, err)
			return
		}
		list = append(list, u)
	}
	writeJSON(w, http.StatusOK, list)
}

// userChange is one changed field in the history of a user account.
type userChange struct {
	Field string `json:"field"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}

// handleUserUpdate changes any of the role, access, name, course and group of
// a user and records what changed in user_changes.
func (s *Server) handleUserUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	var q struct {
		IsActive   *bool   `json:"isActive"`
		Role       *string `json:"role"`
		LastName   *string `json:"lastName"`
		FirstName  *string `json:"firstName"`
		MiddleName *string `json:"middleName"`
		// Absent fields are left as they are; course may be set to null.
		Course  json.RawMessage `json:"course"`
		Group   *string         `json:"group"`
		Comment string          `json:"comment"`
	}
	if !decode(w, r, &q) {
		return
	}
	id := pathID(r, "id")
	if id == u.ID && (q.Role != nil || q.IsActive != nil) {
		fail(w, http.StatusBadRequest, "cannot_modify_self")
		return
	}
	if q.Role != nil && *q.Role != RoleParticipant && *q.Role != RoleObserver && *q.Role != RoleAdmin {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	q.Comment = strings.TrimSpace(q.Comment)
	if len(q.Comment) > 1000 {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}

	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	old, err := scanUser(tx.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	// Administrators may not lock each other out: with a single admin left
	// there would be no one to undo it.
	if q.IsActive != nil && !*q.IsActive && old.Role == RoleAdmin {
		fail(w, http.StatusForbidden, "cannot_block_admin")
		return
	}
	next := *old
	trim := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	trim(&next.LastName, q.LastName)
	trim(&next.FirstName, q.FirstName)
	trim(&next.MiddleName, q.MiddleName)
	trim(&next.Group, q.Group)
	courseSet := len(q.Course) > 0
	if courseSet {
		next.Course = nil
		if string(q.Course) != "null" && json.Unmarshal(q.Course, &next.Course) != nil {
			fail(w, http.StatusBadRequest, "invalid_course")
			return
		}
	}
	if q.Role != nil {
		next.Role = *q.Role
	}
	if q.IsActive != nil {
		next.IsActive = *q.IsActive
	}
	// The same rules as at registration; staff may have no course and group.
	switch {
	case next.LastName == "" || next.FirstName == "" || len(next.LastName) > 100 || len(next.FirstName) > 100 || len(next.MiddleName) > 100:
		fail(w, http.StatusBadRequest, "invalid_name")
		return
	case next.Course != nil && (*next.Course < 1 || *next.Course > 6), next.Course == nil && next.Role == RoleParticipant && courseSet:
		fail(w, http.StatusBadRequest, "invalid_course")
		return
	case len(next.Group) > 50, next.Group == "" && next.Role == RoleParticipant && q.Group != nil:
		fail(w, http.StatusBadRequest, "invalid_group")
		return
	}

	changes := []userChange{}
	diff := func(field string, a, b any) {
		if a != b {
			changes = append(changes, userChange{field, a, b})
		}
	}
	course := func(c *int) any {
		if c == nil {
			return nil
		}
		return *c
	}
	diff("lastName", old.LastName, next.LastName)
	diff("firstName", old.FirstName, next.FirstName)
	diff("middleName", old.MiddleName, next.MiddleName)
	diff("course", course(old.Course), course(next.Course))
	diff("group", old.Group, next.Group)
	diff("role", old.Role, next.Role)
	diff("isActive", old.IsActive, next.IsActive)
	if len(changes) == 0 {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET last_name = $2, first_name = $3, middle_name = $4, course = $5, study_group = $6, role = $7, is_active = $8 WHERE id = $1`,
		id, next.LastName, next.FirstName, next.MiddleName, next.Course, next.Group, next.Role, next.IsActive); err != nil {
		internal(w, r, err)
		return
	}
	body, _ := json.Marshal(changes)
	if _, err := tx.Exec(ctx, "INSERT INTO user_changes (user_id, changed_by, changes, comment) VALUES ($1, $2, $3::jsonb, $4)",
		id, u.ID, string(body), q.Comment); err != nil {
		internal(w, r, err)
		return
	}
	if !next.IsActive {
		if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1", id); err != nil {
			internal(w, r, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	s.sessions.clear()
	s.lbCache.Clear()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleAdminResetPassword replaces the password of a user with a generated
// one. The new password is returned once to the administrator and is stored
// only as a bcrypt hash.
func (s *Server) handleAdminResetPassword(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r, "id")
	ctx := r.Context()
	var exists bool
	if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)", id).Scan(&exists); err != nil {
		internal(w, r, err)
		return
	}
	if !exists {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	password := newRandomPassword()
	hash, err := s.hashPassword(password)
	if err != nil {
		internal(w, r, err)
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "UPDATE users SET password_hash = $2 WHERE id = $1", id, hash); err != nil {
		internal(w, r, err)
		return
	}
	changes, _ := json.Marshal([]userChange{{Field: "password", New: "reset"}})
	if _, err := tx.Exec(ctx, "INSERT INTO user_changes (user_id, changed_by, changes) VALUES ($1, $2, $3::jsonb)",
		id, u.ID, string(changes)); err != nil {
		internal(w, r, err)
		return
	}
	// End the sessions of the account: if the administrator resets their own
	// password, only the current session is kept so the page does not break.
	if id == u.ID {
		if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
			key := sha256.Sum256([]byte(c.Value))
			if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1 AND token_hash <> $2", id, key[:]); err != nil {
				internal(w, r, err)
				return
			}
		}
	} else if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1", id); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	s.sessions.clear()
	writeJSON(w, http.StatusOK, map[string]string{"password": password})
}

// handleAdminSendPasswordReset emails a one-time password-reset link to the
// user. The password itself is not changed until the user follows the link.
func (s *Server) handleAdminSendPasswordReset(w http.ResponseWriter, r *http.Request, u *User) {
	if s.cfg.SMTPHost == "" {
		fail(w, http.StatusBadRequest, "mail_disabled")
		return
	}
	id := pathID(r, "id")
	var email string
	var active bool
	err := s.db.QueryRow(r.Context(), "SELECT COALESCE(email, ''), is_active FROM users WHERE id = $1", id).Scan(&email, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if email == "" {
		fail(w, http.StatusBadRequest, "email_not_set")
		return
	}
	if !active {
		fail(w, http.StatusBadRequest, "account_blocked")
		return
	}
	if !s.limiter.allow("mail:"+strings.ToLower(email), 2*time.Minute) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if err := s.sendPasswordReset(r.Context(), id, email); err != nil {
		slog.Error("admin password reset email failed", "err", err)
		fail(w, http.StatusBadGateway, "email_send_failed")
		return
	}
	slog.Info("password reset email sent by admin", "user", id, "by", u.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type userChangeDTO struct {
	ID        int64           `json:"id"`
	UserID    int64           `json:"userId"`
	UserName  string          `json:"userName"`
	UserEmail string          `json:"userEmail"`
	ByName    string          `json:"byName"`
	At        time.Time       `json:"at"`
	Changes   json.RawMessage `json:"changes"`
	Comment   string          `json:"comment"`
}

// handleUserChanges returns the newest changes, of one user when userId is set.
func (s *Server) handleUserChanges(w http.ResponseWriter, r *http.Request, _ *User) {
	userID := queryInt(r, "userId", 0)
	rows, err := s.db.Query(r.Context(),
		`SELECT c.id, c.user_id, concat_ws(' ', NULLIF(u.last_name, ''), NULLIF(u.first_name, ''), NULLIF(u.middle_name, '')), COALESCE(u.email, ''),
		        COALESCE(concat_ws(' ', NULLIF(b.last_name, ''), NULLIF(b.first_name, ''), NULLIF(b.middle_name, '')), ''),
		        c.changed_at, c.changes, c.comment
		 FROM user_changes c JOIN users u ON u.id = c.user_id LEFT JOIN users b ON b.id = c.changed_by
		 WHERE $1 = 0 OR c.user_id = $1
		 ORDER BY c.id DESC LIMIT 2000`, userID)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []userChangeDTO{}
	for rows.Next() {
		var c userChangeDTO
		if err := rows.Scan(&c.ID, &c.UserID, &c.UserName, &c.UserEmail, &c.ByName, &c.At, &c.Changes, &c.Comment); err != nil {
			internal(w, r, err)
			return
		}
		list = append(list, c)
	}
	writeJSON(w, http.StatusOK, list)
}

type inviteDTO struct {
	ID        int64      `json:"id"`
	Code      string     `json:"code"`
	Role      string     `json:"role"`
	CreatedAt time.Time  `json:"createdAt"`
	UsedAt    *time.Time `json:"usedAt"`
	UsedBy    *string    `json:"usedBy"`
}

func (s *Server) handleInvites(w http.ResponseWriter, r *http.Request, _ *User) {
	rows, err := s.db.Query(r.Context(),
		`SELECT i.id, CASE WHEN i.used_at IS NULL THEN i.code ELSE '' END, i.role, i.created_at, i.used_at, COALESCE(u.email, '')
		 FROM invites i LEFT JOIN users u ON u.id = i.used_by ORDER BY i.id DESC LIMIT 500`)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []inviteDTO{}
	for rows.Next() {
		var i inviteDTO
		if err := rows.Scan(&i.ID, &i.Code, &i.Role, &i.CreatedAt, &i.UsedAt, &i.UsedBy); err != nil {
			internal(w, r, err)
			return
		}
		list = append(list, i)
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleInviteCreate(w http.ResponseWriter, r *http.Request, u *User) {
	var q struct{ Role string }
	if !decode(w, r, &q) {
		return
	}
	if q.Role != RoleParticipant && q.Role != RoleObserver && q.Role != RoleAdmin {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	code := newInviteCode()
	if _, err := s.db.Exec(r.Context(), "INSERT INTO invites (code, role, created_by) VALUES ($1, $2, $3)", code, q.Role, u.ID); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"code": code, "role": q.Role})
}

func (s *Server) handleInviteDelete(w http.ResponseWriter, r *http.Request, _ *User) {
	if _, err := s.db.Exec(r.Context(), "DELETE FROM invites WHERE id = $1 AND used_at IS NULL", pathID(r, "id")); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- system status ---

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request, _ *User) {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	st := s.db.Stat()
	var users, sessions int
	_ = s.db.QueryRow(r.Context(), "SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM sessions WHERE expires_at > now())").Scan(&users, &sessions)
	out := s.limitsState()
	out["proctorRetention"] = s.proctorRetentionState()
	out["proctorVideoQuality"] = s.proctorVideoQualityState()
	out["proctor"] = s.proctorMetrics(r.Context())
	out["dbms"] = s.sb.Status()
	out["app"] = map[string]any{
		"goroutines": runtime.NumGoroutine(), "memoryMb": float64(mem.Sys) / (1 << 20), "heapMb": float64(mem.HeapAlloc) / (1 << 20),
		"cpus": runtime.NumCPU(), "dbConns": st.TotalConns(), "dbBusyConns": st.AcquiredConns(), "dbMaxConns": st.MaxConns(),
		"users": users, "sessions": sessions,
	}
	writeJSON(w, http.StatusOK, out)
}
