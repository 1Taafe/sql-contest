package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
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
	ID, ContestID int64
	SchemaID      *int64
	Kind          string
	Points        int
	OrderMatters  bool
	Solutions     map[string]string
	Expected      map[string]*sandbox.Result
	StartsAt      time.Time
	EndsAt        time.Time
	Published     bool
	DBMS          []string
	until         time.Time
}

func (s *Server) loadTask(r *http.Request, id int64) (*taskInfo, error) {
	if v, ok := s.taskCache.Load(id); ok && time.Now().Before(v.(*taskInfo).until) {
		return v.(*taskInfo), nil
	}
	t := &taskInfo{ID: id, until: time.Now().Add(taskCacheTTL)}
	var solutions, expected []byte
	err := s.db.QueryRow(r.Context(),
		`SELECT t.contest_id, c.schema_id, t.kind, t.points, t.order_matters, t.solutions, t.expected, c.starts_at, c.ends_at, c.is_published
		 FROM tasks t JOIN contests c ON c.id = t.contest_id WHERE t.id = $1`, id).
		Scan(&t.ContestID, &t.SchemaID, &t.Kind, &t.Points, &t.OrderMatters, &solutions, &expected, &t.StartsAt, &t.EndsAt, &t.Published)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(solutions, &t.Solutions); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(expected, &t.Expected); err != nil {
		return nil, err
	}
	if t.SchemaID != nil {
		if t.DBMS, err = s.deployedDBMS(r, *t.SchemaID); err != nil {
			return nil, err
		}
	}
	s.taskCache.Store(id, t)
	return t, nil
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

func (t *taskInfo) hasDBMS(dbms string) bool {
	for _, d := range t.DBMS {
		if d == dbms {
			return true
		}
	}
	return false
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
	case now.Before(t.StartsAt):
		fail(w, http.StatusForbidden, "contest_not_started")
	case now.After(t.EndsAt):
		fail(w, http.StatusForbidden, "contest_finished")
	default:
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

type answerReq struct {
	DBMS      string            `json:"dbms"`
	Answer    string            `json:"answer"`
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
	if t.Kind != "sql" || t.SchemaID == nil || !t.hasDBMS(q.DBMS) {
		fail(w, http.StatusBadRequest, "dbms_unavailable")
		return
	}
	if !s.limiter.allow("run:"+itoa(u.ID), s.cfg.RunInterval) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if out, _, ok := s.execute(w, r, q.DBMS, *t.SchemaID, q.Answer); ok {
		writeJSON(w, http.StatusOK, out)
	}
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
	if t.Kind == "sql" && (t.SchemaID == nil || !t.hasDBMS(q.DBMS)) {
		fail(w, http.StatusBadRequest, "dbms_unavailable")
		return
	}
	if !s.limiter.allow("submit:"+itoa(u.ID), s.cfg.SubmitInterval) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}

	status, score, errText := "pending", 0, ""
	var out runOutcome
	var stored []byte
	if t.Kind == "sql" {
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
	} else {
		q.DBMS = ""
	}

	// Editing telemetry of the SQL editor: stored with the submission and
	// turned into suspicion flags for the jury. Never shown to participants.
	var telemetry, suspicion []byte
	if q.Telemetry != nil && t.Kind == "sql" {
		q.Telemetry.sane()
		telemetry = marshalJSON(q.Telemetry)
		if sus := computeSuspicion(q.Telemetry, len([]rune(q.Answer))); sus != nil {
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
