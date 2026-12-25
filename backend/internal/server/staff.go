package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"sqlcontest/internal/plagiarism"
	"sqlcontest/internal/sandbox"
)

type submissionRow struct {
	ID         int64           `json:"id"`
	TaskID     int64           `json:"taskId"`
	TaskTitle  string          `json:"taskTitle"`
	TaskPos    int             `json:"taskPosition"`
	Variant    string          `json:"variant,omitempty"`
	UserID     int64           `json:"userId"`
	UserName   string          `json:"userName"`
	Group      string          `json:"group"`
	DBMS       string          `json:"dbms"`
	Status     string          `json:"status"`
	Score      int             `json:"score"`
	DurationMs int             `json:"durationMs"`
	CreatedAt  time.Time       `json:"createdAt"`
	Suspicion  json.RawMessage `json:"suspicion,omitempty"` // flags derived from the editing telemetry
}

const submissionColumns = `s.id, s.task_id, t.title, t.position, COALESCE(v.title, ''), s.user_id, trim(u.last_name || ' ' || u.first_name || ' ' || u.middle_name),
	u.study_group, s.dbms, s.status, s.score, s.duration_ms, s.created_at, s.suspicion`

func (r *submissionRow) dest() []any {
	return []any{&r.ID, &r.TaskID, &r.TaskTitle, &r.TaskPos, &r.Variant, &r.UserID, &r.UserName, &r.Group, &r.DBMS, &r.Status, &r.Score, &r.DurationMs, &r.CreatedAt, &r.Suspicion}
}

func (s *Server) handleSubmissions(w http.ResponseWriter, r *http.Request, _ *User) {
	q := r.URL.Query()
	limit := min(max(queryInt(r, "limit", 50), 1), 200)
	args := []any{pathID(r, "id"), queryInt(r, "taskId", 0), queryInt(r, "userId", 0), q.Get("status"), "%" + strings.ToLower(strings.TrimSpace(q.Get("q"))) + "%"}
	where := ` FROM submissions s JOIN users u ON u.id = s.user_id JOIN tasks t ON t.id = s.task_id
		LEFT JOIN exam_variants v ON v.id = t.variant_id
		WHERE s.contest_id = $1 AND ($2 = 0 OR s.task_id = $2) AND ($3 = 0 OR s.user_id = $3) AND ($4 = '' OR s.status = $4)
		  AND lower(u.last_name || ' ' || u.first_name || ' ' || u.study_group || ' ' || COALESCE(u.email, '')) LIKE $5`
	var total int
	if err := s.db.QueryRow(r.Context(), "SELECT count(*)"+where, args...).Scan(&total); err != nil {
		internal(w, r, err)
		return
	}
	rows, err := s.db.Query(r.Context(), "SELECT "+submissionColumns+where+" ORDER BY s.id DESC LIMIT $6 OFFSET $7",
		append(args, limit, max(queryInt(r, "offset", 0), 0))...)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []submissionRow{}
	for rows.Next() {
		var row submissionRow
		if err := rows.Scan(row.dest()...); err != nil {
			internal(w, r, err)
			return
		}
		list = append(list, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": list})
}

// handleSubmission returns everything staff need to judge one submission: the
// participant's answer and its result next to the reference query and result.
func (s *Server) handleSubmission(w http.ResponseWriter, r *http.Request, _ *User) {
	var row submissionRow
	var answer, errText, statement, kind, comment string
	var result, solutions, checks, options, expected, telemetry []byte
	var points, autoScore int
	var manual *int
	var orderMatters, multiple bool
	dest := append(row.dest(), &answer, &errText, &result, &telemetry, &statement, &kind, &points, &orderMatters, &solutions, &checks, &options,
		&multiple, &expected, &autoScore, &manual, &comment)
	err := s.db.QueryRow(r.Context(),
		`SELECT `+submissionColumns+`, s.answer, s.error, s.result, s.telemetry, t.statement, t.kind, t.points, t.order_matters, t.solutions,
		        t.checks, t.options, t.multiple, t.expected, COALESCE(r.auto_score, 0), r.manual_score, COALESCE(r.comment, '')
		 FROM submissions s JOIN users u ON u.id = s.user_id JOIN tasks t ON t.id = s.task_id
		 LEFT JOIN exam_variants v ON v.id = t.variant_id
		 LEFT JOIN results r ON r.task_id = s.task_id AND r.user_id = s.user_id
		 WHERE s.id = $1`, pathID(r, "id")).Scan(dest...)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	var sols, chks map[string]string
	_ = json.Unmarshal(solutions, &sols)
	_ = json.Unmarshal(checks, &chks)
	taskResp := map[string]any{"statement": statement, "kind": kind, "points": points, "orderMatters": orderMatters,
		"manual": kind == "text" || (kind == "script" && len(chks) == 0)}
	if kind == "choice" {
		var opts []choiceOption
		_ = json.Unmarshal(options, &opts)
		taskResp["options"] = opts
		taskResp["multiple"] = multiple
	}
	resp := map[string]any{
		"submission": row, "answer": answer, "error": errText, "result": json.RawMessage(orNull(result)),
		"task":      taskResp,
		"grade":     map[string]any{"autoScore": autoScore, "manualScore": manual, "comment": comment},
		"telemetry": json.RawMessage(orNull(telemetry)), // editing telemetry behind the suspicion flags
	}
	switch kind {
	case "script":
		// The reference script, the check and its results after the reference:
		// the participant's check results are stored with the submission.
		var exp map[string][]*sandbox.Result
		_ = json.Unmarshal(expected, &exp)
		ref := map[string]any{"dbms": row.DBMS, "sql": sols[row.DBMS], "check": checkFor(chks, row.DBMS)}
		if e := exp[row.DBMS]; e != nil {
			heads := make([]*sandbox.Result, len(e))
			for i, res := range e {
				heads[i] = res.Head(storedRows)
			}
			ref["results"] = heads
		}
		resp["reference"] = ref
	case "sql":
		var exp map[string]*sandbox.Result
		_ = json.Unmarshal(expected, &exp)
		// Show the reference for the participant's DBMS, or the one actually compared with.
		refDBMS := row.DBMS
		if exp[refDBMS] == nil {
			for _, d := range []string{sandbox.Postgres, sandbox.Oracle} {
				if exp[d] != nil {
					refDBMS = d
					break
				}
			}
		}
		resp["reference"] = map[string]any{"dbms": refDBMS, "sql": sols[refDBMS], "result": exp[refDBMS].Head(storedRows)}
	}
	writeJSON(w, http.StatusOK, resp)
}

func orNull(b []byte) []byte {
	if len(b) == 0 {
		return []byte("null")
	}
	return b
}

// handleGrade sets or clears the manual score of a participant for a task.
func (s *Server) handleGrade(w http.ResponseWriter, r *http.Request, u *User) {
	var q struct {
		Score   *int   `json:"score"` // null returns to the automatic score
		Comment string `json:"comment"`
	}
	if !decode(w, r, &q) {
		return
	}
	if q.Score != nil && (*q.Score < 0 || *q.Score > 100000) {
		fail(w, http.StatusBadRequest, "invalid_score")
		return
	}
	contestID, userID, taskID := pathID(r, "id"), pathID(r, "userId"), pathID(r, "taskId")
	tag, err := s.db.Exec(r.Context(),
		`INSERT INTO results (contest_id, user_id, task_id, auto_score, manual_score, comment, graded_by, graded_at)
		 SELECT t.contest_id, p.id, t.id, 0, $4, $5, $6, now() FROM tasks t, users p
		 WHERE t.id = $3 AND t.contest_id = $1 AND p.id = $2
		 ON CONFLICT (contest_id, user_id, task_id) DO UPDATE
		 SET manual_score = EXCLUDED.manual_score, comment = EXCLUDED.comment, graded_by = EXCLUDED.graded_by, graded_at = now()`,
		contestID, userID, taskID, q.Score, strings.TrimSpace(q.Comment), u.ID)
	if err != nil {
		internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	s.lbCache.Delete(contestID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleResetParticipantResults zeroes all results of one participant in a
// contest and ends their participation there. Submissions stay for the jury,
// results keep zero scores with the staff comment, and the participant sees
// the message on the contest page.
func (s *Server) handleResetParticipantResults(w http.ResponseWriter, r *http.Request, u *User) {
	var q struct {
		Message string `json:"message"`
	}
	if !decodeLimit(w, r, &q, 4096) {
		return
	}
	message := strings.TrimSpace(q.Message)
	if message == "" {
		fail(w, http.StatusBadRequest, "reset_message_required")
		return
	}
	if utf8.RuneCountInString(message) > 1000 {
		fail(w, http.StatusBadRequest, "reset_message_too_long")
		return
	}
	ctx := r.Context()
	contestID, userID := pathID(r, "id"), pathID(r, "userId")
	var exists bool
	if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM contests WHERE id = $1)", contestID).Scan(&exists); err != nil {
		internal(w, r, err)
		return
	}
	if !exists {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	var role string
	err := s.db.QueryRow(ctx, "SELECT role FROM users WHERE id = $1", userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (role != RoleParticipant || userID == u.ID)) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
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
	// Serialize with submissions: a submission already running finishes and is
	// zeroed, while a later one sees the reset and is rejected.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
		fmt.Sprintf("reset:%d:%d", contestID, userID)); err != nil {
		internal(w, r, err)
		return
	}
	results, err := tx.Exec(ctx,
		`UPDATE results
		    SET auto_score = 0, manual_score = 0, comment = $3, graded_by = $4, graded_at = now()
		  WHERE contest_id = $1 AND user_id = $2`,
		contestID, userID, message, u.ID)
	if err != nil {
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx,
		"INSERT INTO result_resets (contest_id, user_id, message, created_by) VALUES ($1, $2, $3, $4)",
		contestID, userID, message, u.ID); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	s.lbCache.Delete(contestID)
	slog.Info("participant results reset", "contest", contestID, "user", userID, "by", u.ID,
		"results", results.RowsAffected())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "zeroedResults": results.RowsAffected(),
	})
}

// --- plagiarism report ---

type plagSide struct {
	SubmissionID int64     `json:"submissionId"`
	UserID       int64     `json:"userId"`
	UserName     string    `json:"userName"`
	Group        string    `json:"group"`
	SQL          string    `json:"sql"`
	CreatedAt    time.Time `json:"createdAt"`
}

type plagPair struct {
	TaskID    int64    `json:"taskId"`
	TaskTitle string   `json:"taskTitle"`
	TaskPos   int      `json:"taskPosition"`
	A         plagSide `json:"a"` // the earlier submission
	B         plagSide `json:"b"`
	AOthers   int      `json:"aOthers"` // how many more participants sent the same solution as A
	BOthers   int      `json:"bOthers"`
	Text      float64  `json:"text"`
	Structure float64  `json:"structure"`
	Score     float64  `json:"score"`
	Tokens    int      `json:"tokens"`
}

// plagGroup is a set of participants whose solutions are the same up to
// formatting, letter case, comments and literal values.
type plagGroup struct {
	TaskID    int64      `json:"taskId"`
	TaskTitle string     `json:"taskTitle"`
	TaskPos   int        `json:"taskPosition"`
	Tokens    int        `json:"tokens"`
	Identical bool       `json:"identical"` // the same character for character
	Members   []plagSide `json:"members"`   // one submission per participant, the earliest first
}

const plagPerUserTask = 3 // latest accepted submissions of a participant considered per task

// handlePlagiarism builds the similarity report for accepted SQL solutions (queries and scripts).
// Within a task, equal solutions are merged into groups first, and then the
// groups are compared pairwise: with 100 participants that is at most a few
// thousand cheap comparisons per task, done on demand only.
func (s *Server) handlePlagiarism(w http.ResponseWriter, r *http.Request, _ *User) {
	threshold := 0.8
	if v, err := strconv.ParseFloat(r.URL.Query().Get("threshold"), 64); err == nil && v >= 0.3 && v <= 1 {
		threshold = v
	}
	rows, err := s.db.Query(r.Context(),
		`SELECT id, task_id, title, position, user_id, name, study_group, answer, created_at FROM (
		   SELECT s.id, s.task_id, t.title, t.position, s.user_id, trim(u.last_name || ' ' || u.first_name || ' ' || u.middle_name) AS name,
		          u.study_group, s.answer, s.created_at,
		          row_number() OVER (PARTITION BY s.task_id, s.user_id ORDER BY s.id DESC) AS n
		   FROM submissions s JOIN users u ON u.id = s.user_id JOIN tasks t ON t.id = s.task_id
		   WHERE s.contest_id = $1 AND s.status = 'accepted' AND t.kind IN ('sql', 'script') AND u.role = 'participant') x
		 WHERE n <= $2 ORDER BY task_id, id`, pathID(r, "id"), plagPerUserTask)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	type cluster struct {
		taskID  int64
		title   string
		pos     int
		fp      plagiarism.Fingerprint
		members []plagSide // ordered by time; one per participant
		users   map[int64]bool
	}
	var clusters []*cluster
	index := map[string]*cluster{}
	for rows.Next() {
		var side plagSide
		var taskID int64
		var title string
		var pos int
		if err := rows.Scan(&side.SubmissionID, &taskID, &title, &pos, &side.UserID, &side.UserName, &side.Group, &side.SQL, &side.CreatedAt); err != nil {
			internal(w, r, err)
			return
		}
		fp := plagiarism.New(side.SQL)
		key := itoa(taskID) + ":" + fp.Normalized
		c := index[key]
		if c == nil {
			c = &cluster{taskID: taskID, title: title, pos: pos, fp: fp, users: map[int64]bool{}}
			index[key] = c
			clusters = append(clusters, c)
		}
		if !c.users[side.UserID] {
			c.users[side.UserID] = true
			c.members = append(c.members, side)
		}
	}

	groups := []plagGroup{}
	pairs := []plagPair{}
	best := map[[3]int64]int{} // task and two participants -> index of their most similar pair
	for i, a := range clusters {
		if len(a.members) > 1 {
			g := plagGroup{TaskID: a.taskID, TaskTitle: a.title, TaskPos: a.pos, Tokens: a.fp.Tokens, Members: a.members, Identical: true}
			for _, m := range a.members[1:] {
				if strings.TrimSpace(m.SQL) != strings.TrimSpace(a.members[0].SQL) {
					g.Identical = false
				}
			}
			groups = append(groups, g)
		}
		for _, b := range clusters[i+1:] {
			if a.taskID != b.taskID {
				break // clusters are ordered by task
			}
			// Take the earliest submissions of two different participants.
			sa, sb := a.members[0], b.members[0]
			if sa.UserID == sb.UserID {
				switch {
				case len(b.members) > 1:
					sb = b.members[1]
				case len(a.members) > 1:
					sa = a.members[1]
				default:
					continue // two attempts of the same participant
				}
			}
			text, structure := plagiarism.Compare(a.fp, b.fp)
			// Identical structure alone is weaker evidence than identical text:
			// it also happens when aliases differ in honest solutions.
			score := max(text, 0.9*structure)
			if score < threshold {
				continue
			}
			p := plagPair{
				TaskID: a.taskID, TaskTitle: a.title, TaskPos: a.pos, A: sa, B: sb, AOthers: len(a.members) - 1, BOthers: len(b.members) - 1,
				Text: round2(text), Structure: round2(structure), Score: round2(score), Tokens: min(a.fp.Tokens, b.fp.Tokens),
			}
			if p.B.SubmissionID < p.A.SubmissionID {
				p.A, p.B, p.AOthers, p.BOthers = p.B, p.A, p.BOthers, p.AOthers
			}
			key := [3]int64{a.taskID, min(sa.UserID, sb.UserID), max(sa.UserID, sb.UserID)}
			if at, ok := best[key]; !ok {
				best[key] = len(pairs)
				pairs = append(pairs, p)
			} else if pairs[at].Score < p.Score {
				pairs[at] = p
			}
		}
	}
	// Long matching queries are more telling than short ones; a solution shared
	// by most participants of a simple task is usually just the natural answer.
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Tokens != groups[j].Tokens {
			return groups[i].Tokens > groups[j].Tokens
		}
		return len(groups[i].Members) < len(groups[j].Members)
	})
	sort.SliceStable(pairs, func(i, j int) bool {
		if pairs[i].Score != pairs[j].Score {
			return pairs[i].Score > pairs[j].Score
		}
		return pairs[i].Tokens > pairs[j].Tokens
	})
	if len(pairs) > 500 {
		pairs = pairs[:500]
	}
	writeJSON(w, http.StatusOK, map[string]any{"threshold": threshold, "groups": groups, "pairs": pairs})
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
