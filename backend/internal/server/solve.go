package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"sqlcontest/internal/sandbox"
)

const (
	storedRows   = 100 // rows of a result kept with a submission and sent to the browser
	maxAnswerLen = 20000
	taskCacheTTL = 15 * time.Second
)

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// taskInfo is everything needed to check a submission, cached in memory so
// that a submission costs no reads from the application database.
type taskInfo struct {
	ID, ContestID   int64
	SchemaID        *int64
	VariantID       *int64
	VariantsEnabled bool
	Kind            string
	Points          int
	OrderMatters    bool
	Solutions       map[string]string
	Checks          map[string]string            // script tasks: check scripts by DBMS
	Options         []choiceOption               // choice tasks
	Multiple        bool                         // choice tasks
	Expected        map[string]*sandbox.Result   // sql tasks
	ScriptExpected  map[string][]*sandbox.Result // script tasks: results of the check after the reference
	StartsAt        time.Time
	EndsAt          time.Time
	Published       bool
	MaxAttempts     *int
	Proctoring      bool              // the contest requires an active screen capture session
	DynamicScoring  bool              // correct solutions earn less after earlier solvers
	DynamicRates    []int             // percentages for the 1st, 2nd, 3rd and later solvers
	DBMS            []string          // where the schema is deployed
	Hashes          map[string]string // MD5 of the deployed schema script by DBMS
	until           time.Time
}

func (s *Server) loadTask(r *http.Request, id int64) (*taskInfo, error) {
	if v, ok := s.taskCache.Load(id); ok && time.Now().Before(v.(*taskInfo).until) {
		return v.(*taskInfo), nil
	}
	t := &taskInfo{ID: id, until: time.Now().Add(taskCacheTTL)}
	var solutions, checks, options, expected, dynamicRates []byte
	err := s.db.QueryRow(r.Context(),
		`SELECT t.contest_id, c.schema_id, t.kind, t.points, t.order_matters, t.solutions, t.checks, t.options, t.multiple,
		        t.expected, c.starts_at, c.ends_at, c.is_published, c.max_attempts, t.variant_id, c.variants_enabled,
		        c.proctoring_enabled, c.dynamic_scoring, c.dynamic_rates
		 FROM tasks t JOIN contests c ON c.id = t.contest_id WHERE t.id = $1`, id).
		Scan(&t.ContestID, &t.SchemaID, &t.Kind, &t.Points, &t.OrderMatters, &solutions, &checks, &options, &t.Multiple,
			&expected, &t.StartsAt, &t.EndsAt, &t.Published, &t.MaxAttempts, &t.VariantID, &t.VariantsEnabled, &t.Proctoring,
			&t.DynamicScoring, &dynamicRates)
	if err != nil {
		return nil, err
	}
	t.DynamicRates = parseDynamicRates(dynamicRates)
	if err := json.Unmarshal(solutions, &t.Solutions); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(checks, &t.Checks); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(options, &t.Options); err != nil {
		return nil, err
	}
	if t.Kind == "script" {
		err = json.Unmarshal(expected, &t.ScriptExpected)
	} else {
		err = json.Unmarshal(expected, &t.Expected)
	}
	if err != nil {
		return nil, err
	}
	if t.SchemaID != nil {
		if t.Hashes, err = s.schemaHashes(r.Context(), *t.SchemaID); err != nil {
			return nil, err
		}
		t.DBMS = hashDBMS(t.Hashes)
	}
	s.taskCache.Store(id, t)
	return t, nil
}

// manual reports whether the jury grades the task by hand.
func (t *taskInfo) manual() bool {
	return t.Kind == "text" || (t.Kind == "script" && len(t.Checks) == 0)
}

// taskDBMS lists the DBMS a participant may use for a task. An automatically
// checked script task offers the DBMS it has a reference script for: the
// expected results come from it.
func taskDBMS(kind string, deployed []string, solutions, checks map[string]string) []string {
	if kind != "script" || len(checks) == 0 {
		return deployed
	}
	out := []string{}
	for _, d := range deployed {
		if solutions[d] != "" {
			out = append(out, d)
		}
	}
	return out
}

func (t *taskInfo) usableDBMS() []string { return taskDBMS(t.Kind, t.DBMS, t.Solutions, t.Checks) }

// checkFor returns the check script for the DBMS, or the one written for
// another DBMS when there is none: simple checks work in both.
func checkFor(checks map[string]string, dbms string) string {
	if c := checks[dbms]; c != "" {
		return c
	}
	for _, d := range []string{sandbox.Postgres, sandbox.Oracle} {
		if c := checks[d]; c != "" {
			return c
		}
	}
	return ""
}

// template is the deployed script of the schema the copies for scripts are built from.
func (s *Server) template(schemaID int64, dbms, hash string) sandbox.Template {
	return sandbox.Template{SchemaID: schemaID, Hash: hash, Load: func(ctx context.Context) (string, error) {
		var script string
		err := s.db.QueryRow(ctx, "SELECT script FROM db_schema_deployments WHERE schema_id = $1 AND dbms = $2 AND status = 'ok'",
			schemaID, dbms).Scan(&script)
		return script, err
	}}
}

// expectedFor returns the reference result for the DBMS the participant chose,
// falling back to the reference of another DBMS when no solution was given for it.
func (t *taskInfo) expectedFor(dbms string) *sandbox.Result {
	if e := t.Expected[dbms]; e != nil {
		return e
	}
	for _, d := range []string{sandbox.Postgres, sandbox.Oracle} {
		if e := t.Expected[d]; e != nil {
			return e
		}
	}
	return nil
}

// taskForUser loads the task and checks that the user may work with it now.
func (s *Server) taskForUser(w http.ResponseWriter, r *http.Request, u *User, submitting bool) *taskInfo {
	t, err := s.loadTask(r, pathID(r, "id"))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !t.Published && !u.IsStaff()) {
		fail(w, http.StatusNotFound, "not_found")
		return nil
	}
	if err != nil {
		internal(w, r, err)
		return nil
	}
	now := time.Now()
	switch {
	case submitting && u.Role != RoleParticipant:
		fail(w, http.StatusForbidden, "participants_only")
	case submitting && u.Course == nil:
		// The profile has not been completed after the first Google sign-in.
		fail(w, http.StatusForbidden, "profile_incomplete")
	case u.IsStaff():
		return t
	}
	blocked, err := s.participationBlocked(r.Context(), t.ContestID, u.ID)
	if err != nil {
		internal(w, r, err)
		return nil
	}
	if blocked {
		fail(w, http.StatusForbidden, "participation_blocked")
		return nil
	}
	finished, err := s.participationFinished(r.Context(), t.ContestID, u.ID)
	if err != nil {
		internal(w, r, err)
		return nil
	}
	if finished {
		fail(w, http.StatusForbidden, "participation_finished")
		return nil
	}
	switch {
	case now.Before(t.StartsAt):
		fail(w, http.StatusForbidden, "contest_not_started")
	case now.After(t.EndsAt):
		fail(w, http.StatusForbidden, "contest_finished")
	default:
		if t.Proctoring {
			fresh, err := s.hasFreshProctorSession(r.Context(), t.ContestID, u.ID)
			if err != nil {
				internal(w, r, err)
				return nil
			}
			if !fresh {
				fail(w, http.StatusForbidden, "proctoring_required")
				return nil
			}
		}
		if t.VariantsEnabled {
			// A participant may only work with the tasks of their own variant.
			var assigned *int64
			err := s.db.QueryRow(r.Context(),
				"SELECT variant_id FROM exam_assignments WHERE contest_id = $1 AND user_id = $2",
				t.ContestID, u.ID).Scan(&assigned)
			if errors.Is(err, pgx.ErrNoRows) {
				assigned = nil
			} else if err != nil {
				internal(w, r, err)
				return nil
			}
			if !variantAllowsTask(t.VariantsEnabled, assigned, t.VariantID) {
				fail(w, http.StatusNotFound, "not_found")
				return nil
			}
		}
		return t
	}
	return nil
}

type runOutcome struct {
	Result     *sandbox.Result `json:"result,omitempty"`
	DBError    string          `json:"dbError,omitempty"`   // message of the DBMS
	ErrorCode  string          `json:"errorCode,omitempty"` // timeout and the like
	DurationMs int64           `json:"durationMs"`
}

// execute runs the query; ok is false when the request has already been answered.
func (s *Server) execute(w http.ResponseWriter, r *http.Request, dbms string, schemaID int64, query string) (out runOutcome, full *sandbox.Result, ok bool) {
	res, dur, err := s.sb.Run(r.Context(), dbms, schemaID, query)
	out.DurationMs = dur.Milliseconds()
	var qe *sandbox.QueryError
	var ve *sandbox.ValidationError
	switch {
	case err == nil:
		out.Result = res.Head(storedRows)
	case errors.As(err, &qe):
		out.DBError = qe.Msg
	case errors.As(err, &ve):
		out.ErrorCode = ve.Code
	case errors.Is(err, sandbox.ErrTimeout):
		out.ErrorCode = "query_timeout"
	case errors.Is(err, sandbox.ErrTooLarge):
		out.ErrorCode = "result_too_large"
	case errors.Is(err, sandbox.ErrBusy):
		fail(w, http.StatusServiceUnavailable, "dbms_busy")
		return out, nil, false
	case errors.Is(err, sandbox.ErrUnavailable):
		fail(w, http.StatusServiceUnavailable, "dbms_unavailable")
		return out, nil, false
	default:
		internal(w, r, err)
		return out, nil, false
	}
	return out, res, true
}

// scriptOutcome is what a script did, as sent to the browser and stored with
// a submission.
type scriptOutcome struct {
	Outputs      []sandbox.Output  `json:"outputs"`
	Check        []*sandbox.Result `json:"check,omitempty"` // results of the check script: staff only
	DBError      string            `json:"dbError,omitempty"`
	ErrorCode    string            `json:"errorCode,omitempty"`
	ErrorAt      int               `json:"errorAt,omitempty"`      // number of the failed statement, from 1
	ErrorInCheck bool              `json:"errorInCheck,omitempty"` // the failed statement belongs to the check script
	DurationMs   int64             `json:"durationMs"`
}

func newScriptOutcome(run *sandbox.ScriptRun) *scriptOutcome {
	out := &scriptOutcome{Outputs: run.Outputs, DurationMs: run.DurationMs}
	for _, res := range run.Check {
		out.Check = append(out.Check, res.Head(storedRows))
	}
	if run.Err == nil {
		return out
	}
	out.ErrorAt, out.ErrorInCheck = run.FailedAt+1, run.InCheck
	var qe *sandbox.QueryError
	var ve *sandbox.ValidationError
	switch {
	case errors.As(run.Err, &qe):
		out.DBError = qe.Msg
	case errors.As(run.Err, &ve):
		out.ErrorCode = ve.Code
	case errors.Is(run.Err, sandbox.ErrTimeout):
		out.ErrorCode = "query_timeout"
	case errors.Is(run.Err, sandbox.ErrTooLarge):
		out.ErrorCode = "result_too_large"
	default:
		out.ErrorCode = "internal"
	}
	return out
}

// runScript runs a script on a clean copy of the schema; ok is false when the
// request has already been answered.
func (s *Server) runScript(w http.ResponseWriter, r *http.Request, dbms string, schemaID int64, hash, script, check string) (*sandbox.ScriptRun, bool) {
	run, err := s.sb.RunScript(r.Context(), dbms, s.template(schemaID, dbms, hash), script, check)
	var ve *sandbox.ValidationError
	var ce *sandbox.CopyError
	switch {
	case err == nil:
		return run, true
	case errors.As(err, &ve):
		fail(w, http.StatusBadRequest, ve.Code)
	case errors.As(err, &ce):
		fail(w, http.StatusConflict, "copy_failed", ce.Msg)
	case errors.Is(err, sandbox.ErrBusy):
		fail(w, http.StatusServiceUnavailable, "dbms_busy")
	case errors.Is(err, sandbox.ErrUnavailable):
		fail(w, http.StatusServiceUnavailable, "dbms_unavailable")
	default:
		internal(w, r, err)
	}
	return nil, false
}

// busySet holds the users whose submission is being checked. One submission
// at a time per user keeps the limit of attempts exact.
type busySet struct {
	mu sync.Mutex
	m  map[int64]bool
}

func (b *busySet) begin(id int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m[id] {
		return false
	}
	b.m[id] = true
	return true
}

func (b *busySet) end(id int64) {
	b.mu.Lock()
	delete(b.m, id)
	b.mu.Unlock()
}

type answerReq struct {
	DBMS      string           `json:"dbms"`
	Answer    string           `json:"answer"`
	Telemetry *editorTelemetry `json:"telemetry,omitempty"` // how the query got into the editor
}

func (s *Server) handleRun(w http.ResponseWriter, r *http.Request, u *User) {
	var q answerReq
	if !decode(w, r, &q) {
		return
	}
	t := s.taskForUser(w, r, u, false)
	if t == nil {
		return
	}
	if t.Kind == "text" || t.Kind == "choice" || t.SchemaID == nil || !slices.Contains(t.usableDBMS(), q.DBMS) {
		fail(w, http.StatusBadRequest, "dbms_unavailable")
		return
	}
	if len(q.Answer) > maxAnswerLen {
		fail(w, http.StatusBadRequest, "query_too_long")
		return
	}
	if !s.limiter.allow("run:"+itoa(u.ID), s.curLimits().runInterval()) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if t.Kind == "script" {
		// A trial run executes the script alone: the check is not disclosed.
		if run, ok := s.runScript(w, r, q.DBMS, *t.SchemaID, t.Hashes[q.DBMS], q.Answer, ""); ok {
			writeJSON(w, http.StatusOK, newScriptOutcome(run))
		}
		return
	}
	if out, _, ok := s.execute(w, r, q.DBMS, *t.SchemaID, q.Answer); ok {
		writeJSON(w, http.StatusOK, out)
	}
}

// countAttempts returns how many submissions the participant has made for the task.
func countAttempts(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, taskID, userID int64) (int, error) {
	var n int
	err := q.QueryRow(ctx, "SELECT count(*) FROM submissions WHERE task_id = $1 AND user_id = $2", taskID, userID).Scan(&n)
	return n, err
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request, u *User) {
	var q answerReq
	if !decode(w, r, &q) {
		return
	}
	t := s.taskForUser(w, r, u, true)
	if t == nil {
		return
	}
	if strings.TrimSpace(q.Answer) == "" {
		fail(w, http.StatusBadRequest, "empty_query")
		return
	}
	if len(q.Answer) > maxAnswerLen {
		fail(w, http.StatusBadRequest, "query_too_long")
		return
	}
	if t.Kind != "text" && t.Kind != "choice" && (t.SchemaID == nil || !slices.Contains(t.usableDBMS(), q.DBMS)) {
		fail(w, http.StatusBadRequest, "dbms_unavailable")
		return
	}
	var selectedChoices []int
	if t.Kind == "choice" {
		var ok bool
		if selectedChoices, ok = parseChoiceAnswer(q.Answer, len(t.Options), t.Multiple); !ok {
			fail(w, http.StatusBadRequest, "choice_answer_invalid")
			return
		}
		canonical, _ := json.Marshal(selectedChoices)
		q.Answer = string(canonical)
	}
	if !s.limiter.allow("submit:"+itoa(u.ID), s.curLimits().submitInterval()) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if !s.submitting.begin(u.ID) {
		fail(w, http.StatusTooManyRequests, "submission_in_progress")
		return
	}
	defer s.submitting.end(u.ID)
	attempts := 0
	if t.MaxAttempts != nil {
		var err error
		if attempts, err = countAttempts(r.Context(), s.db, t.ID, u.ID); err != nil {
			internal(w, r, err)
			return
		}
		if attempts >= *t.MaxAttempts {
			fail(w, http.StatusForbidden, "attempts_exhausted")
			return
		}
	}

	status, score, errText := "pending", 0, ""
	var out runOutcome
	var script *scriptOutcome
	var stored []byte
	switch t.Kind {
	case "choice":
		q.DBMS = ""
		if choiceCorrect(t.Options, selectedChoices) {
			status, score = "accepted", t.Points
		} else {
			status, errText = "wrong", "choice_mismatch"
		}
	case "script":
		check := ""
		if !t.manual() {
			check = checkFor(t.Checks, q.DBMS)
		}
		run, ok := s.runScript(w, r, q.DBMS, *t.SchemaID, t.Hashes[q.DBMS], q.Answer, check)
		if !ok {
			return
		}
		script = newScriptOutcome(run)
		out.DurationMs = run.DurationMs
		switch {
		case t.manual():
			errText = script.DBError + script.ErrorCode
		case run.Err != nil && !run.InCheck:
			status, errText = "error", script.DBError+script.ErrorCode
		case run.Err != nil:
			// The answer ran, but the check could not: e.g. the function it
			// calls has another name or signature.
			status, errText = "wrong", "check_failed"
		default:
			expected := t.ScriptExpected[q.DBMS]
			if expected == nil {
				fail(w, http.StatusConflict, "task_not_ready")
				return
			}
			if same, reason := sandbox.CompareAll(expected, run.Check, t.OrderMatters); same {
				status, score = "accepted", t.Points
			} else {
				status, errText = "wrong", reason
			}
		}
		stored, _ = json.Marshal(script)
	case "sql":
		var full *sandbox.Result
		var ok bool
		if out, full, ok = s.execute(w, r, q.DBMS, *t.SchemaID, q.Answer); !ok {
			return
		}
		switch {
		case out.ErrorCode != "" || out.DBError != "":
			status, errText = "error", out.DBError+out.ErrorCode
		default:
			expected := t.expectedFor(q.DBMS)
			if expected == nil {
				fail(w, http.StatusConflict, "task_not_ready")
				return
			}
			if same, reason := sandbox.Compare(expected, full, t.OrderMatters); same {
				status, score = "accepted", t.Points
			} else {
				status, errText = "wrong", reason
			}
			stored, _ = json.Marshal(out.Result)
		}
	default:
		q.DBMS = ""
	}

	// Answer and page-leave telemetry: stored with the submission and turned
	// into suspicion flags for the jury. Never shown to participants.
	var telemetry, suspicion []byte
	if q.Telemetry != nil {
		q.Telemetry.sane()
		telemetry = marshalJSON(q.Telemetry)
		if sus := computeSuspicion(q.Telemetry, len([]rune(q.Answer)), t.Kind); sus != nil {
			suspicion = marshalJSON(sus)
		}
	}

	// The submission is saved even if the client has gone away meanwhile.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer cancel()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	// A reset and a submission of the same participant are serialized: a
	// submission either lands before the reset is zeroed, or is rejected.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
		fmt.Sprintf("reset:%d:%d", t.ContestID, u.ID)); err != nil {
		internal(w, r, err)
		return
	}
	var blocked bool
	if err := tx.QueryRow(ctx,
		"SELECT EXISTS (SELECT 1 FROM result_resets WHERE contest_id = $1 AND user_id = $2)",
		t.ContestID, u.ID).Scan(&blocked); err != nil {
		internal(w, r, err)
		return
	}
	if blocked {
		fail(w, http.StatusForbidden, "participation_blocked")
		return
	}
	if status == "accepted" && t.DynamicScoring && !t.manual() {
		// Serialize correct answers of a task so two simultaneous submissions
		// cannot both claim the same place in the scoring order.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
			fmt.Sprintf("score:%d", t.ID)); err != nil {
			internal(w, r, err)
			return
		}
		var earlier int
		if err := tx.QueryRow(ctx,
			`SELECT count(DISTINCT user_id) FROM submissions
			 WHERE task_id = $1 AND status = 'accepted' AND user_id <> $2`,
			t.ID, u.ID).Scan(&earlier); err != nil {
			internal(w, r, err)
			return
		}
		score = dynamicPoints(t.Points, t.DynamicRates, earlier)
	}
	if t.MaxAttempts != nil {
		// Recount under a lock: the attempts must not be exceeded whatever happens.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", fmt.Sprintf("attempts:%d:%d", t.ID, u.ID)); err != nil {
			internal(w, r, err)
			return
		}
		if attempts, err = countAttempts(ctx, tx, t.ID, u.ID); err != nil {
			internal(w, r, err)
			return
		}
		if attempts >= *t.MaxAttempts {
			fail(w, http.StatusForbidden, "attempts_exhausted")
			return
		}
	}
	var id int64
	var created time.Time
	err = tx.QueryRow(ctx,
		`INSERT INTO submissions (contest_id, task_id, user_id, dbms, answer, status, score, error, result, duration_ms, telemetry, suspicion)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10, $11::jsonb, $12::jsonb) RETURNING id, created_at`,
		t.ContestID, t.ID, u.ID, q.DBMS, q.Answer, status, score, errText, nullable(stored), out.DurationMs,
		nullable(telemetry), nullable(suspicion)).Scan(&id, &created)
	if err != nil {
		internal(w, r, err)
		return
	}
	// Keep the best automatic score and the moment it was first reached.
	if _, err := tx.Exec(ctx,
		`INSERT INTO results (contest_id, user_id, task_id, auto_score, achieved_at) VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (contest_id, user_id, task_id) DO UPDATE
		 SET auto_score = EXCLUDED.auto_score, achieved_at = EXCLUDED.achieved_at WHERE EXCLUDED.auto_score > results.auto_score`,
		t.ContestID, u.ID, t.ID, score, created); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	s.lbCache.Delete(t.ContestID)

	resp := map[string]any{"id": id, "status": status, "score": score, "createdAt": created, "durationMs": out.DurationMs}
	if t.MaxAttempts != nil {
		resp["attempts"] = attempts + 1
	}
	if script != nil {
		// What the participant's own statements did; the results of the check stay hidden.
		script.Check = nil
		resp["script"] = script
	}
	// Participants see their own result and DBMS errors, but not why an answer is wrong.
	if out.Result != nil {
		resp["result"] = out.Result
	}
	if out.DBError != "" {
		resp["dbError"] = out.DBError
	}
	if out.ErrorCode != "" {
		resp["errorCode"] = out.ErrorCode
	}
	writeJSON(w, http.StatusOK, resp)
}

func nullable(b []byte) *string {
	if b == nil {
		return nil
	}
	s := string(b)
	return &s
}

type mySubmission struct {
	ID        int64     `json:"id"`
	DBMS      string    `json:"dbms"`
	Answer    string    `json:"answer"`
	Status    string    `json:"status"`
	Score     int       `json:"score"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Server) handleMySubmissions(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.IsStaff() {
		var contestID int64
		var proctoring bool
		var startsAt, endsAt time.Time
		err := s.db.QueryRow(r.Context(),
			`SELECT c.id, c.proctoring_enabled, c.starts_at, c.ends_at
			 FROM tasks t JOIN contests c ON c.id = t.contest_id WHERE t.id = $1`, pathID(r, "id")).
			Scan(&contestID, &proctoring, &startsAt, &endsAt)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			internal(w, r, err)
			return
		}
		if err == nil {
			blocked, err := s.participationBlocked(r.Context(), contestID, u.ID)
			if err != nil {
				internal(w, r, err)
				return
			}
			if blocked {
				fail(w, http.StatusForbidden, "participation_blocked")
				return
			}
		}
		if err == nil && proctoring {
			now := time.Now()
			if !now.Before(startsAt) && !now.After(endsAt) {
				fresh, err := s.hasFreshProctorSession(r.Context(), contestID, u.ID)
				if err != nil {
					internal(w, r, err)
					return
				}
				if !fresh {
					fail(w, http.StatusForbidden, "proctoring_required")
					return
				}
			}
		}
	}
	rows, err := s.db.Query(r.Context(),
		`SELECT id, dbms, answer, status, score, CASE WHEN status = 'error' THEN error ELSE '' END, created_at
		 FROM submissions WHERE task_id = $1 AND user_id = $2 ORDER BY id DESC LIMIT 50`, pathID(r, "id"), u.ID)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []mySubmission{}
	for rows.Next() {
		var m mySubmission
		if err := rows.Scan(&m.ID, &m.DBMS, &m.Answer, &m.Status, &m.Score, &m.Error, &m.CreatedAt); err != nil {
			internal(w, r, err)
			return
		}
		list = append(list, m)
	}
	writeJSON(w, http.StatusOK, list)
}
