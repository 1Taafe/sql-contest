package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type contestDTO struct {
	ID           int64     `json:"id"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	SchemaID     *int64    `json:"schemaId"`
	StartsAt     time.Time `json:"startsAt"`
	EndsAt       time.Time `json:"endsAt"`
	IsPublished  bool      `json:"isPublished"`
	TaskCount    int       `json:"taskCount"`
	Participants int       `json:"participants"`
}

const contestColumns = `c.id, c.title, c.description, c.schema_id, c.starts_at, c.ends_at, c.is_published,
	(SELECT count(*) FROM tasks t WHERE t.contest_id = c.id),
	(SELECT count(DISTINCT r.user_id) FROM results r JOIN users u ON u.id = r.user_id WHERE r.contest_id = c.id AND u.role = 'participant')`

func scanContest(row pgx.Row) (*contestDTO, error) {
	c := &contestDTO{}
	return c, row.Scan(&c.ID, &c.Title, &c.Description, &c.SchemaID, &c.StartsAt, &c.EndsAt, &c.IsPublished, &c.TaskCount, &c.Participants)
}

func (s *Server) handleContests(w http.ResponseWriter, r *http.Request, u *User) {
	rows, err := s.db.Query(r.Context(), `SELECT `+contestColumns+` FROM contests c WHERE $1 OR c.is_published ORDER BY c.starts_at DESC`, u.IsStaff())
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []*contestDTO{}
	for rows.Next() {
		c, err := scanContest(rows)
		if err != nil {
			internal(w, r, err)
			return
		}
		list = append(list, c)
	}
	writeJSON(w, http.StatusOK, map[string]any{"now": time.Now(), "contests": list})
}

type taskDTO struct {
	ID           int64             `json:"id"`
	Position     int               `json:"position"`
	Title        string            `json:"title"`
	Statement    string            `json:"statement"`
	Points       int               `json:"points"`
	Kind         string            `json:"kind"`
	OrderMatters bool              `json:"orderMatters"`
	Solutions    map[string]string `json:"solutions,omitempty"` // staff only
	My           *myResult         `json:"my,omitempty"`
}

type myResult struct {
	Score   int    `json:"score"`
	Pending bool   `json:"pending"` // a text answer waits for manual grading
	Comment string `json:"comment,omitempty"`
}

type schemaInfo struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Type     string   `json:"diagramType"`
	Mermaid  string   `json:"diagramMermaid,omitempty"`
	ImageURL string   `json:"imageUrl,omitempty"`
	DBMS     []string `json:"dbms"`
}

func (s *Server) handleContest(w http.ResponseWriter, r *http.Request, u *User) {
	ctx := r.Context()
	c, err := scanContest(s.db.QueryRow(ctx, `SELECT `+contestColumns+` FROM contests c WHERE c.id = $1`, pathID(r, "id")))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !c.IsPublished && !u.IsStaff()) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	now := time.Now()
	resp := map[string]any{"now": now, "contest": c}
	// Tasks and the schema open to signed-in users when the contest starts.
	if u.IsStaff() || (u != nil && !now.Before(c.StartsAt)) {
		rows, err := s.db.Query(ctx,
			`SELECT t.id, t.position, t.title, t.statement, t.points, t.kind, t.order_matters, t.solutions,
			        r.user_id IS NOT NULL, COALESCE(r.manual_score, r.auto_score, 0), r.manual_score IS NULL, COALESCE(r.comment, '')
			 FROM tasks t LEFT JOIN results r ON r.task_id = t.id AND r.user_id = $2
			 WHERE t.contest_id = $1 ORDER BY t.position, t.id`, c.ID, u.ID)
		if err != nil {
			internal(w, r, err)
			return
		}
		defer rows.Close()
		tasks := []*taskDTO{}
		for rows.Next() {
			t := &taskDTO{}
			var solutions []byte
			var attempted, noManual bool
			my := myResult{}
			if err := rows.Scan(&t.ID, &t.Position, &t.Title, &t.Statement, &t.Points, &t.Kind, &t.OrderMatters, &solutions,
				&attempted, &my.Score, &noManual, &my.Comment); err != nil {
				internal(w, r, err)
				return
			}
			if u.IsStaff() {
				_ = json.Unmarshal(solutions, &t.Solutions)
			}
			if attempted {
				my.Pending = t.Kind == "text" && noManual
				t.My = &my
			}
			tasks = append(tasks, t)
		}
		resp["tasks"] = tasks

		if c.SchemaID != nil {
			info := schemaInfo{ID: *c.SchemaID, DBMS: []string{}}
			var hasImage bool
			var updated time.Time
			if err := s.db.QueryRow(ctx, `SELECT name, diagram_type, diagram_mermaid, diagram_image IS NOT NULL, updated_at FROM db_schemas WHERE id = $1`, *c.SchemaID).
				Scan(&info.Name, &info.Type, &info.Mermaid, &hasImage, &updated); err != nil {
				internal(w, r, err)
				return
			}
			if info.Type == "image" && hasImage {
				info.ImageURL = "/api/schemas/" + itoa(*c.SchemaID) + "/image?v=" + updated.Format("20060102150405")
			}
			if info.Type != "mermaid" {
				info.Mermaid = ""
			}
			if info.DBMS, err = s.deployedDBMS(r, *c.SchemaID); err != nil {
				internal(w, r, err)
				return
			}
			resp["schema"] = info
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// deployedDBMS lists the DBMS where the schema is deployed and that are configured.
func (s *Server) deployedDBMS(r *http.Request, schemaID int64) ([]string, error) {
	rows, err := s.db.Query(r.Context(), "SELECT dbms FROM db_schema_deployments WHERE schema_id = $1 AND status = 'ok' ORDER BY dbms DESC", schemaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		if s.sb.Has(d) {
			out = append(out, d)
		}
	}
	return out, rows.Err()
}

func (s *Server) handleSchemaImage(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r, "id")
	var img []byte
	var mime string
	// Participants may see the diagram only once a contest using it has started.
	err := s.db.QueryRow(r.Context(),
		`SELECT diagram_image, diagram_mime FROM db_schemas d WHERE d.id = $1 AND diagram_image IS NOT NULL
		   AND ($2 OR EXISTS (SELECT 1 FROM contests c WHERE c.schema_id = d.id AND c.is_published AND c.starts_at <= now()))`,
		id, u.IsStaff()).Scan(&img, &mime)
	if err != nil {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(img)
}

// --- leaderboard ---

type lbEntry struct {
	body  []byte
	until time.Time
}

type lbCell struct {
	Score   int  `json:"score"`
	Manual  bool `json:"manual,omitempty"`
	Pending bool `json:"pending,omitempty"`
}

type lbRow struct {
	Place  int               `json:"place"`
	UserID int64             `json:"userId"`
	Name   string            `json:"name"`
	Course *int              `json:"course"`
	Group  string            `json:"group"`
	Cells  map[string]lbCell `json:"cells"` // by task id
	Total  int               `json:"total"`
	LastAt *time.Time        `json:"lastAt"`
}

type lbTask struct {
	ID       int64  `json:"id"`
	Position int    `json:"position"`
	Title    string `json:"title"`
	Points   int    `json:"points"`
	Kind     string `json:"kind"`
}

// The table is requested by every open page every few seconds, so it is built
// at most once per lbTTL and served from memory.
const lbTTL = 3 * time.Second

func (s *Server) handleLeaderboard(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r, "id")
	if e, ok := s.lbCache.Load(id); ok && time.Now().Before(e.(*lbEntry).until) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(e.(*lbEntry).body)
		return
	}
	ctx := r.Context()
	var published bool
	if err := s.db.QueryRow(ctx, "SELECT is_published FROM contests WHERE id = $1", id).Scan(&published); err != nil || (!published && !u.IsStaff()) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	tasks, list, err := s.buildLeaderboard(ctx, id)
	if err != nil {
		internal(w, r, err)
		return
	}
	body, _ := json.Marshal(map[string]any{"now": time.Now(), "tasks": tasks, "rows": list})
	if published { // drafts are visible to staff only and must not be served from the shared cache
		s.lbCache.Store(id, &lbEntry{body: body, until: time.Now().Add(lbTTL)})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// buildLeaderboard returns the tasks of a contest and the ranked participants.
func (s *Server) buildLeaderboard(ctx context.Context, id int64) ([]lbTask, []*lbRow, error) {
	tasks := []lbTask{}
	rows, err := s.db.Query(ctx, "SELECT id, position, title, points, kind FROM tasks WHERE contest_id = $1 ORDER BY position, id", id)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var t lbTask
		if err := rows.Scan(&t.ID, &t.Position, &t.Title, &t.Points, &t.Kind); err != nil {
			rows.Close()
			return nil, nil, err
		}
		tasks = append(tasks, t)
	}
	rows.Close()

	rows, err = s.db.Query(ctx,
		`SELECT r.user_id, u.last_name, u.first_name, u.middle_name, u.course, u.study_group, r.task_id,
		        COALESCE(r.manual_score, r.auto_score), r.manual_score IS NOT NULL, t.kind = 'text' AND r.manual_score IS NULL,
		        COALESCE(r.graded_at, r.achieved_at)
		 FROM results r JOIN users u ON u.id = r.user_id JOIN tasks t ON t.id = r.task_id
		 WHERE r.contest_id = $1 AND u.role = 'participant'`, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	byUser := map[int64]*lbRow{}
	list := []*lbRow{}
	for rows.Next() {
		var uid, taskID int64
		var last, first, middle, group string
		var course *int
		var cell lbCell
		var at time.Time
		if err := rows.Scan(&uid, &last, &first, &middle, &course, &group, &taskID, &cell.Score, &cell.Manual, &cell.Pending, &at); err != nil {
			return nil, nil, err
		}
		row := byUser[uid]
		if row == nil {
			row = &lbRow{UserID: uid, Name: strings.TrimSpace(last + " " + first + " " + middle), Course: course, Group: group, Cells: map[string]lbCell{}}
			byUser[uid] = row
			list = append(list, row)
		}
		row.Cells[itoa(taskID)] = cell
		row.Total += cell.Score
		if cell.Score > 0 && (row.LastAt == nil || at.After(*row.LastAt)) {
			row.LastAt = &at
		}
	}
	// More points first; on a tie, whoever reached the total earlier.
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.Total != b.Total {
			return a.Total > b.Total
		}
		if a.LastAt != nil && b.LastAt != nil && !a.LastAt.Equal(*b.LastAt) {
			return a.LastAt.Before(*b.LastAt)
		}
		return a.Name < b.Name
	})
	for i, row := range list {
		row.Place = i + 1
		if i > 0 && row.Total == list[i-1].Total {
			row.Place = list[i-1].Place
		}
	}
	return tasks, list, rows.Err()
}

// --- administration of contests ---

func (s *Server) handleContestSave(w http.ResponseWriter, r *http.Request, u *User) {
	var q struct {
		Title       string    `json:"title"`
		Description string    `json:"description"`
		SchemaID    *int64    `json:"schemaId"`
		StartsAt    time.Time `json:"startsAt"`
		EndsAt      time.Time `json:"endsAt"`
		IsPublished bool      `json:"isPublished"`
	}
	if !decode(w, r, &q) {
		return
	}
	q.Title = strings.TrimSpace(q.Title)
	if q.Title == "" {
		fail(w, http.StatusBadRequest, "title_required")
		return
	}
	if !q.EndsAt.After(q.StartsAt) {
		fail(w, http.StatusBadRequest, "invalid_dates")
		return
	}
	ctx := r.Context()
	id := pathID(r, "id")
	var err error
	schemaChanged := false
	if r.Method == http.MethodPost {
		err = s.db.QueryRow(ctx,
			`INSERT INTO contests (title, description, schema_id, starts_at, ends_at, is_published, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			q.Title, q.Description, q.SchemaID, q.StartsAt, q.EndsAt, q.IsPublished, u.ID).Scan(&id)
	} else {
		err = s.db.QueryRow(ctx,
			`UPDATE contests c SET title = $2, description = $3, schema_id = $4, starts_at = $5, ends_at = $6, is_published = $7
			 FROM (SELECT schema_id FROM contests WHERE id = $1) old
			 WHERE c.id = $1 RETURNING old.schema_id IS DISTINCT FROM c.schema_id`,
			id, q.Title, q.Description, q.SchemaID, q.StartsAt, q.EndsAt, q.IsPublished).Scan(&schemaChanged)
	}
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		fail(w, http.StatusNotFound, "not_found")
		return
	case errors.As(err, &pgErr) && pgErr.Code == "23503":
		fail(w, http.StatusBadRequest, "no_schema")
		return
	case err != nil:
		internal(w, r, err)
		return
	}
	s.invalidate()
	resp := map[string]any{"id": id}
	if schemaChanged && q.SchemaID != nil {
		// Reference results belong to the previous schema: rebuild them.
		resp["warnings"] = s.recomputeExpected(ctx, *q.SchemaID)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleContestDelete(w http.ResponseWriter, r *http.Request, _ *User) {
	if _, err := s.db.Exec(r.Context(), "DELETE FROM contests WHERE id = $1", pathID(r, "id")); err != nil {
		internal(w, r, err)
		return
	}
	s.invalidate()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
