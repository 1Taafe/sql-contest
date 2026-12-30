package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"sqlcontest/internal/sandbox"
)

// Contest kinds. An exam (control work) may contain script tasks and limit
// the attempts per task; otherwise it works like an olympiad.
const (
	KindOlympiad = "olympiad"
	KindExam     = "exam"
)

// Dynamic scoring defaults for the 1st, 2nd, 3rd and all later solvers of a
// task. Contests keep their own percentages in dynamic_rates; the last one
// applies to everyone after the listed places. dynamicPoints calculates the
// awarded score.
var defaultDynamicRates = []int{100, 80, 60, 50}

func dynamicRatesValid(rates []int) bool {
	if len(rates) != 4 {
		return false
	}
	prev := 100
	for _, r := range rates {
		if r < 50 || r > 100 || r > prev {
			return false
		}
		prev = r
	}
	return true
}

func normalizeDynamicRates(rates []int) []int {
	if dynamicRatesValid(rates) {
		return append([]int(nil), rates...)
	}
	return append([]int(nil), defaultDynamicRates...)
}

func parseDynamicRates(raw []byte) []int {
	var rates []int
	_ = json.Unmarshal(raw, &rates)
	return normalizeDynamicRates(rates)
}

// dynamicPoints returns the score of a correct auto-checked solution when
// earlier participants have already solved the task. Percentages are rounded
// to the nearest whole point.
func dynamicPoints(points int, rates []int, earlier int) int {
	if points <= 0 {
		return 0
	}
	rates = normalizeDynamicRates(rates)
	if earlier < 0 {
		earlier = 0
	}
	if earlier >= len(rates) {
		earlier = len(rates) - 1
	}
	return (points*rates[earlier] + 50) / 100
}

type contestDTO struct {
	ID                    int64     `json:"id"`
	Kind                  string    `json:"kind"`
	Title                 string    `json:"title"`
	Description           string    `json:"description"`
	SchemaID              *int64    `json:"schemaId"`
	StartsAt              time.Time `json:"startsAt"`
	EndsAt                time.Time `json:"endsAt"`
	IsPublished           bool      `json:"isPublished"`
	MaxAttempts           *int      `json:"maxAttempts"` // per task; null is unlimited
	ProctoringEnabled     bool      `json:"proctoringEnabled"`
	ProctoringMode        string    `json:"proctoringMode"`
	ProctoringIntervalSec int       `json:"proctoringIntervalSec"`
	ProctoringQuality     string    `json:"proctoringQuality"`
	VariantsEnabled       bool      `json:"variantsEnabled"`
	DynamicScoring        bool      `json:"dynamicScoring"`
	DynamicRates          []int     `json:"dynamicRates"`
	Variants              int       `json:"variants"`
	TaskCount             int       `json:"taskCount"`
	Participants          int       `json:"participants"`
}

const contestColumns = `c.id, c.kind, c.title, c.description, c.schema_id, c.starts_at, c.ends_at, c.is_published, c.max_attempts,
	c.proctoring_enabled, c.proctoring_mode, c.proctoring_interval_sec, c.proctoring_quality, c.variants_enabled, c.dynamic_scoring, c.dynamic_rates,
	(SELECT count(*) FROM exam_variants v WHERE v.contest_id = c.id),
	(SELECT count(*) FROM tasks t WHERE t.contest_id = c.id),
	(SELECT count(DISTINCT r.user_id) FROM results r JOIN users u ON u.id = r.user_id WHERE r.contest_id = c.id AND u.role = 'participant')`

func scanContest(row pgx.Row) (*contestDTO, error) {
	c := &contestDTO{}
	var rates []byte
	if err := row.Scan(&c.ID, &c.Kind, &c.Title, &c.Description, &c.SchemaID, &c.StartsAt, &c.EndsAt, &c.IsPublished, &c.MaxAttempts,
		&c.ProctoringEnabled, &c.ProctoringMode, &c.ProctoringIntervalSec, &c.ProctoringQuality, &c.VariantsEnabled, &c.DynamicScoring, &rates,
		&c.Variants, &c.TaskCount, &c.Participants); err != nil {
		return nil, err
	}
	c.DynamicRates = parseDynamicRates(rates)
	return c, nil
}

// publicContestDTO is the part of a contest a guest may see. Internal schema
// links, proctoring settings, scoring rules and attempt limits stay private.
type publicContestDTO struct {
	ID                int64     `json:"id"`
	Kind              string    `json:"kind"`
	Title             string    `json:"title"`
	Description       string    `json:"description"`
	StartsAt          time.Time `json:"startsAt"`
	EndsAt            time.Time `json:"endsAt"`
	IsPublished       bool      `json:"isPublished"`
	ProctoringEnabled bool      `json:"proctoringEnabled"`
	TaskCount         int       `json:"taskCount"`
	Participants      int       `json:"participants"`
}

func (c *contestDTO) public() publicContestDTO {
	return publicContestDTO{
		ID: c.ID, Kind: c.Kind, Title: c.Title, Description: c.Description,
		StartsAt: c.StartsAt, EndsAt: c.EndsAt, IsPublished: c.IsPublished,
		ProctoringEnabled: c.ProctoringEnabled, TaskCount: c.TaskCount, Participants: c.Participants,
	}
}

func (s *Server) handleContests(w http.ResponseWriter, r *http.Request, u *User) {
	rows, err := s.db.Query(r.Context(), `SELECT `+contestColumns+` FROM contests c WHERE $1 OR c.is_published ORDER BY c.starts_at DESC`, u.IsStaff())
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []any{}
	for rows.Next() {
		c, err := scanContest(rows)
		if err != nil {
			internal(w, r, err)
			return
		}
		if u == nil {
			list = append(list, c.public())
		} else {
			list = append(list, c)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"now": time.Now(), "contests": list})
}

type taskDTO struct {
	ID            int64             `json:"id"`
	Position      int               `json:"position"`
	VariantID     *int64            `json:"variantId,omitempty"`
	VariantTitle  string            `json:"variantTitle,omitempty"`
	Title         string            `json:"title"`
	Statement     string            `json:"statement"`
	Points        int               `json:"points"`
	Kind          string            `json:"kind"`
	OrderMatters  bool              `json:"orderMatters"`
	Manual        bool              `json:"manual"`                  // graded by the jury
	DBMS          []string          `json:"dbms"`                    // the DBMS the task may be solved in
	Solutions     map[string]string `json:"solutions,omitempty"`     // staff only
	Checks        map[string]string `json:"checks,omitempty"`        // staff only: check scripts of a script task
	Options       []choiceOption    `json:"options,omitempty"`       // choice tasks; Correct is staff only
	Multiple      bool              `json:"multiple"`                // choice tasks: several answers may be correct
	Attempts      int               `json:"attempts"`                // submissions made by the user
	CurrentPoints *int              `json:"currentPoints,omitempty"` // dynamic scoring: reward for solving now
	My            *myResult         `json:"my,omitempty"`
	ArchiveID     *int64            `json:"archiveId,omitempty"`  // staff only
	VariantIDs    []int64           `json:"variantIds,omitempty"` // staff only: variants sharing this task
}

type myResult struct {
	Score   int    `json:"score"`
	Pending bool   `json:"pending"` // a text answer waits for manual grading
	Comment string `json:"comment,omitempty"`
}

type resetMessageDTO struct {
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

type schemaInfo struct {
	ID          int64                 `json:"id"`
	Name        string                `json:"name"`
	DiagramMode string                `json:"diagramMode"`
	Type        string                `json:"diagramType"`
	Mermaid     string                `json:"diagramMermaid,omitempty"`
	ImageURL    string                `json:"imageUrl,omitempty"`
	Diagrams    map[string]diagramDTO `json:"diagrams,omitempty"`
	DBMS        []string              `json:"dbms"`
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
	running := !now.Before(c.StartsAt) && !now.After(c.EndsAt)
	resp := map[string]any{"now": now}
	if u == nil {
		resp["contest"] = c.public()
	} else {
		resp["contest"] = c
	}

	var userID int64
	var blocked bool
	if u != nil {
		userID = u.ID
		var reset resetMessageDTO
		err := s.db.QueryRow(ctx,
			`SELECT message, created_at FROM result_resets
			 WHERE contest_id = $1 AND user_id = $2 ORDER BY id DESC LIMIT 1`, c.ID, userID).
			Scan(&reset.Message, &reset.CreatedAt)
		switch {
		case err == nil:
			blocked = true
			resp["resetMessage"] = reset
			if !u.IsStaff() {
				resp["participationBlocked"] = true
			}
		case !errors.Is(err, pgx.ErrNoRows):
			internal(w, r, err)
			return
		}
	}
	if blocked && u.IsStaff() {
		blocked = false // only participants are blocked by a reset
	}
	finished := false
	if u != nil && u.Role == RoleParticipant {
		finished, err = s.participationFinished(ctx, c.ID, u.ID)
		if err != nil {
			internal(w, r, err)
			return
		}
	}
	resp["participationFinished"] = finished
	proctorRequired := false
	if u != nil && u.Role == RoleParticipant && c.ProctoringEnabled && running && !blocked && !finished {
		fresh, err := s.hasFreshProctorSession(ctx, c.ID, u.ID)
		if err != nil {
			internal(w, r, err)
			return
		}
		proctorRequired = !fresh
	}
	resp["proctoringRequired"] = proctorRequired

	var assignedVariant *examVariantDTO
	var taskVariantID *int64
	if u != nil && !u.IsStaff() && c.VariantsEnabled && running && !blocked && !finished {
		// A variant is fixed at the first opening of the tasks page; the
		// overview page does not assign one yet. A participant must start
		// proctoring before the tasks page opens.
		if r.URL.Query().Get("tasks") == "1" && !proctorRequired {
			assignedVariant, err = s.ensureExamVariant(ctx, c.ID, u.ID)
			if errors.Is(err, errNoVariants) {
				fail(w, http.StatusConflict, "no_variants")
				return
			}
			if err != nil {
				internal(w, r, err)
				return
			}
		} else {
			assignedVariant, err = s.findExamVariant(ctx, c.ID, u.ID)
			if err != nil {
				internal(w, r, err)
				return
			}
		}
		if assignedVariant != nil {
			resp["variant"] = assignedVariant
			taskVariantID = &assignedVariant.ID
		}
	}

	var deployed []string
	var hashes map[string]string
	canSeeSchema := u.IsStaff() || (u != nil && running && !proctorRequired && !blocked && !finished)
	canSeeTasks := u.IsStaff() || (u != nil && running && !proctorRequired && !blocked && !finished && (!c.VariantsEnabled || assignedVariant != nil))
	if canSeeSchema || canSeeTasks {
		if c.SchemaID != nil {
			if hashes, err = s.schemaHashes(ctx, *c.SchemaID); err != nil {
				internal(w, r, err)
				return
			}
			deployed = hashDBMS(hashes)
		}
	}
	// Tasks and the schema open to signed-in users while the contest runs;
	// after it ends only staff can still see them.
	if canSeeTasks {
		rows, err := s.db.Query(ctx,
			`SELECT t.id, t.position, t.variant_id, COALESCE(v.title, ''), t.archive_id,
			        t.title, t.statement, t.points, t.kind, t.order_matters,
			        t.solutions, t.checks, t.options, t.multiple,
			        r.user_id IS NOT NULL, COALESCE(r.manual_score, r.auto_score, 0), r.manual_score IS NULL, COALESCE(r.comment, ''),
			        (SELECT count(*) FROM submissions s WHERE s.task_id = t.id AND s.user_id = $2),
			        (SELECT count(DISTINCT s.user_id) FROM submissions s WHERE s.task_id = t.id AND s.status = 'accepted')
			 FROM tasks t LEFT JOIN exam_variants v ON v.id = t.variant_id
			 LEFT JOIN results r ON r.task_id = t.id AND r.user_id = $2
			 WHERE t.contest_id = $1 AND ($3::bigint IS NULL OR t.variant_id = $3)
			 ORDER BY COALESCE(v.position, 0), t.position, t.id`, c.ID, userID, taskVariantID)
		if err != nil {
			internal(w, r, err)
			return
		}
		defer rows.Close()
		tasks := []*taskDTO{}
		staff := u.IsStaff()
		for rows.Next() {
			t := &taskDTO{}
			var solutions, checks, options []byte
			var attempted, noManual bool
			var accepted int
			var archiveID *int64
			my := myResult{}
			if err := rows.Scan(&t.ID, &t.Position, &t.VariantID, &t.VariantTitle, &archiveID, &t.Title, &t.Statement, &t.Points, &t.Kind,
				&t.OrderMatters, &solutions, &checks, &options, &t.Multiple, &attempted, &my.Score, &noManual, &my.Comment,
				&t.Attempts, &accepted); err != nil {
				internal(w, r, err)
				return
			}
			if staff {
				t.ArchiveID = archiveID
			}
			var sols, chks map[string]string
			_ = json.Unmarshal(solutions, &sols)
			_ = json.Unmarshal(checks, &chks)
			t.Manual = t.Kind == "text" || (t.Kind == "script" && len(chks) == 0)
			if c.DynamicScoring && !t.Manual && u != nil && !u.IsStaff() {
				pts := dynamicPoints(t.Points, c.DynamicRates, accepted)
				t.CurrentPoints = &pts
			}
			t.DBMS = []string{}
			if t.Kind == "sql" || t.Kind == "script" {
				t.DBMS = taskDBMS(t.Kind, deployed, sols, chks)
			}
			if u.IsStaff() {
				t.Solutions, t.Checks = sols, chks
			}
			if t.Kind == "choice" {
				_ = json.Unmarshal(options, &t.Options)
				if !u.IsStaff() {
					// Correct answers stay on the server until the jury reviews a submission.
					for i := range t.Options {
						t.Options[i].Correct = false
					}
				}
			}
			if attempted {
				my.Pending = t.Manual && noManual
				t.My = &my
			}
			tasks = append(tasks, t)
		}
		if err := rows.Err(); err != nil {
			internal(w, r, err)
			return
		}
		if staff && c.VariantsEnabled {
			groups := map[int64][]int64{}
			for _, t := range tasks {
				if t.ArchiveID == nil || t.VariantID == nil {
					continue
				}
				ids := groups[*t.ArchiveID]
				present := false
				for _, id := range ids {
					if id == *t.VariantID {
						present = true
						break
					}
				}
				if !present {
					groups[*t.ArchiveID] = append(ids, *t.VariantID)
				}
			}
			for _, t := range tasks {
				if t.ArchiveID == nil {
					continue
				}
				if ids := groups[*t.ArchiveID]; len(ids) > 0 {
					t.VariantIDs = append([]int64(nil), ids...)
				}
			}
		}
		resp["tasks"] = tasks
	}
	if canSeeSchema && c.SchemaID != nil {
		info := schemaInfo{ID: *c.SchemaID, DBMS: []string{}}
		var hasImage bool
		var updated time.Time
		if err := s.db.QueryRow(ctx, `SELECT name, diagram_mode, diagram_type, diagram_mermaid, diagram_image IS NOT NULL, updated_at FROM db_schemas WHERE id = $1`, *c.SchemaID).
			Scan(&info.Name, &info.DiagramMode, &info.Type, &info.Mermaid, &hasImage, &updated); err != nil {
			internal(w, r, err)
			return
		}
		if info.Type == "image" && hasImage {
			info.ImageURL = "/api/schemas/" + itoa(*c.SchemaID) + "/image?v=" + updated.Format("20060102150405")
		}
		if info.Type != "mermaid" {
			info.Mermaid = ""
		}
		if info.DiagramMode == "per-dbms" {
			rows, err := s.db.Query(ctx,
				`SELECT dbms, diagram_type, diagram_mermaid, diagram_image IS NOT NULL, updated_at
				 FROM db_schema_diagrams WHERE schema_id = $1`, *c.SchemaID)
			if err != nil {
				internal(w, r, err)
				return
			}
			info.Diagrams = map[string]diagramDTO{}
			for rows.Next() {
				var dbms string
				var d diagramDTO
				var perImage bool
				var perUpdated time.Time
				if err := rows.Scan(&dbms, &d.DiagramType, &d.DiagramMermaid, &perImage, &perUpdated); err != nil {
					rows.Close()
					internal(w, r, err)
					return
				}
				if d.DiagramType == "image" && perImage {
					d.ImageURL = "/api/schemas/" + itoa(*c.SchemaID) + "/image?dbms=" + dbms + "&v=" + perUpdated.Format("20060102150405")
				}
				if d.DiagramType != "mermaid" {
					d.DiagramMermaid = ""
				}
				info.Diagrams[dbms] = d
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				internal(w, r, err)
				return
			}
			rows.Close()
		}
		info.DBMS = deployed
		resp["schema"] = info
	}
	writeJSON(w, http.StatusOK, resp)
}

// schemaHashes returns the DBMS where the schema is deployed and that are
// configured, with the MD5 of the deployed script: copies of the schema for
// scripts are rebuilt when it changes.
func (s *Server) schemaHashes(ctx context.Context, schemaID int64) (map[string]string, error) {
	rows, err := s.db.Query(ctx, "SELECT dbms, md5(script) FROM db_schema_deployments WHERE schema_id = $1 AND status = 'ok'", schemaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var d, hash string
		if err := rows.Scan(&d, &hash); err != nil {
			return nil, err
		}
		if s.sb.Has(d) {
			out[d] = hash
		}
	}
	return out, rows.Err()
}

// hashDBMS lists the DBMS of schemaHashes in the order they are offered: PostgreSQL first.
func hashDBMS(hashes map[string]string) []string {
	out := []string{}
	for _, d := range []string{sandbox.Postgres, sandbox.Oracle} {
		if _, ok := hashes[d]; ok {
			out = append(out, d)
		}
	}
	return out
}

// participationBlocked reports whether staff reset the participant's results
// in the contest, which ends their participation there.
func (s *Server) participationBlocked(ctx context.Context, contestID, userID int64) (bool, error) {
	var blocked bool
	err := s.db.QueryRow(ctx,
		"SELECT EXISTS (SELECT 1 FROM result_resets WHERE contest_id = $1 AND user_id = $2)",
		contestID, userID).Scan(&blocked)
	return blocked, err
}

func (s *Server) handleSchemaImage(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r, "id")
	dbms := r.URL.Query().Get("dbms")
	var img []byte
	var mime string
	// Participants may see the diagram only while a contest using it is
	// running, they have not been removed from it, and they have an active
	// screen capture session with recent media when that contest requires proctoring.
	const access = `($2 OR EXISTS (
		         SELECT 1 FROM contests c
		          WHERE c.schema_id = d.id AND c.is_published
		            AND c.starts_at <= now() AND c.ends_at >= now()
		            AND NOT EXISTS (SELECT 1 FROM result_resets rr WHERE rr.contest_id = c.id AND rr.user_id = $3)
		            AND (NOT c.proctoring_enabled OR EXISTS (
		                  SELECT 1 FROM proctor_sessions ps
		                   WHERE ps.contest_id = c.id AND ps.user_id = $3 AND ps.ended_at IS NULL
		                     AND ps.last_seen_at > now() - ($4 * interval '1 second')
		                     AND ps.media_at IS NOT NULL
		                     AND ps.media_at > now() - CASE
		                           WHEN c.proctoring_mode IN ('video', 'live') THEN ($5 * interval '1 second')
		                           ELSE GREATEST($4, 2 * c.proctoring_interval_sec + 10) * interval '1 second'
		                         END))))`
	var err error
	if dbms == "" {
		err = s.db.QueryRow(r.Context(),
			`SELECT diagram_image, diagram_mime FROM db_schemas d WHERE d.id = $1 AND diagram_image IS NOT NULL AND `+access,
			id, u.IsStaff(), u.ID, int(proctorStaleAfter.Seconds()), int(proctorVideoMediaStaleAfter.Seconds())).Scan(&img, &mime)
	} else {
		err = s.db.QueryRow(r.Context(),
			`SELECT sd.diagram_image, sd.diagram_mime
			 FROM db_schema_diagrams sd JOIN db_schemas d ON d.id = sd.schema_id
			 WHERE sd.schema_id = $1 AND sd.dbms = $6 AND sd.diagram_type = 'image' AND sd.diagram_image IS NOT NULL AND `+access,
			id, u.IsStaff(), u.ID, int(proctorStaleAfter.Seconds()), int(proctorVideoMediaStaleAfter.Seconds()), dbms).Scan(&img, &mime)
	}
	if err != nil {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Content-Type", mime)
	if u.IsStaff() {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	} else {
		// Access is limited to a running contest: re-check it on every request.
		w.Header().Set("Cache-Control", "private, no-store")
	}
	_, _ = w.Write(img)
}

// --- leaderboard ---

type lbEntry struct {
	tasks           []lbTask
	rows            []*lbRow
	variantsEnabled bool
	until           time.Time
}

type lbCell struct {
	Score   int  `json:"score"`
	Manual  bool `json:"manual,omitempty"`
	Pending bool `json:"pending,omitempty"`
}

type lbRow struct {
	Place        int               `json:"place"`
	UserID       int64             `json:"userId"`
	Name         string            `json:"name,omitempty"`
	Course       *int              `json:"course,omitempty"`
	Group        string            `json:"group,omitempty"`
	Variant      string            `json:"variant,omitempty"`
	VariantTotal int               `json:"variantTotal,omitempty"`
	Cells        map[string]lbCell `json:"cells"` // by task id
	Total        int               `json:"total"`
	LastAt       *time.Time        `json:"lastAt,omitempty"`
	variantID    *int64
}

type lbTask struct {
	ID           int64  `json:"id"`
	Position     int    `json:"position"`
	Title        string `json:"title,omitempty"`
	Points       int    `json:"points,omitempty"`
	Kind         string `json:"kind,omitempty"`
	VariantID    *int64 `json:"variantId,omitempty"`
	VariantTitle string `json:"variantTitle,omitempty"`
}

// The table is requested by every open page every few seconds, so it is built
// at most once per lbTTL and served from memory. The cached data is always the
// full (staff) view; public responses are filtered per request so a guest can
// never receive a cached copy with names or task details.
const lbTTL = 3 * time.Second

func (s *Server) handleLeaderboard(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r, "id")
	ctx := r.Context()
	now := time.Now()
	var published, variantsEnabled bool
	var endsAt time.Time
	err := s.db.QueryRow(ctx, "SELECT is_published, variants_enabled, ends_at FROM contests WHERE id = $1", id).
		Scan(&published, &variantsEnabled, &endsAt)
	if err != nil || (!published && !u.IsStaff()) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}

	var tasks []lbTask
	var list []*lbRow
	if e, ok := s.lbCache.Load(id); ok && now.Before(e.(*lbEntry).until) {
		entry := e.(*lbEntry)
		tasks, list, variantsEnabled = entry.tasks, entry.rows, entry.variantsEnabled
	} else {
		tasks, list, err = s.buildLeaderboard(ctx, id)
		if err != nil {
			internal(w, r, err)
			return
		}
		if published { // drafts are visible to staff only and must not be served from the shared cache
			s.lbCache.Store(id, &lbEntry{tasks: tasks, rows: list, variantsEnabled: variantsEnabled, until: now.Add(lbTTL)})
		}
	}

	finished := now.After(endsAt)
	resp := map[string]any{"now": now, "variantsEnabled": variantsEnabled, "finished": finished}
	switch {
	case u.IsStaff() || finished:
		// Staff always see the full table; after the contest it is public.
		resp["tasks"] = tasks
		resp["rows"] = list
	default:
		// While the contest is running, neither task details nor personal data
		// of participants are public. Guests get aggregate counts only.
		resp["restricted"] = true
		if u == nil {
			resp["aggregated"] = true
			resp["tasks"] = []lbTask{}
			resp["rows"] = []*lbRow{}
			resp["summary"] = map[string]int{"participants": len(list), "tasks": len(tasks)}
		} else {
			hiddenTasks := make([]lbTask, len(tasks))
			for i, t := range tasks {
				hiddenTasks[i] = lbTask{ID: t.ID, Position: t.Position}
			}
			resp["tasks"] = hiddenTasks
			hiddenRows := make([]*lbRow, len(list))
			for i, row := range list {
				hidden := *row
				hidden.Name = ""
				hidden.Course = nil
				hidden.Group = ""
				hidden.Variant = ""
				hidden.VariantTotal = 0
				hidden.LastAt = nil
				hiddenRows[i] = &hidden
			}
			resp["rows"] = hiddenRows
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// buildLeaderboard returns the tasks of a contest and the ranked participants.
func (s *Server) buildLeaderboard(ctx context.Context, id int64) ([]lbTask, []*lbRow, error) {
	tasks := []lbTask{}
	variantTotals := map[int64]int{}
	rows, err := s.db.Query(ctx,
		`SELECT t.id, t.position, t.title, t.points, t.kind, t.variant_id, COALESCE(v.title, '')
		 FROM tasks t LEFT JOIN exam_variants v ON v.id = t.variant_id
		 WHERE t.contest_id = $1 ORDER BY COALESCE(v.position, 0), t.position, t.id`, id)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var t lbTask
		if err := rows.Scan(&t.ID, &t.Position, &t.Title, &t.Points, &t.Kind, &t.VariantID, &t.VariantTitle); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if t.VariantID != nil {
			variantTotals[*t.VariantID] += t.Points
		}
		tasks = append(tasks, t)
	}
	rows.Close()

	rows, err = s.db.Query(ctx,
		`SELECT r.user_id, u.last_name, u.first_name, u.middle_name, u.course, u.study_group, r.task_id,
		        COALESCE(r.manual_score, r.auto_score), r.manual_score IS NOT NULL,
		        (t.kind = 'text' OR (t.kind = 'script' AND t.checks = '{}'::jsonb)) AND r.manual_score IS NULL,
		        COALESCE(r.graded_at, r.achieved_at), COALESCE(a.variant_id, t.variant_id), COALESCE(v.title, tv.title, '')
		 FROM results r JOIN users u ON u.id = r.user_id JOIN tasks t ON t.id = r.task_id
		 LEFT JOIN exam_assignments a ON a.contest_id = r.contest_id AND a.user_id = r.user_id
		 LEFT JOIN exam_variants v ON v.id = a.variant_id
		 LEFT JOIN exam_variants tv ON tv.id = t.variant_id
		 WHERE r.contest_id = $1 AND u.role = 'participant'`, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	byUser := map[int64]*lbRow{}
	list := []*lbRow{}
	for rows.Next() {
		var uid, taskID int64
		var last, first, middle, group, variant string
		var variantID *int64
		var course *int
		var cell lbCell
		var at time.Time
		if err := rows.Scan(&uid, &last, &first, &middle, &course, &group, &taskID, &cell.Score, &cell.Manual, &cell.Pending, &at,
			&variantID, &variant); err != nil {
			return nil, nil, err
		}
		row := byUser[uid]
		if row == nil {
			row = &lbRow{UserID: uid, Name: strings.TrimSpace(last + " " + first + " " + middle), Course: course, Group: group,
				Variant: variant, Cells: map[string]lbCell{}, variantID: variantID}
			byUser[uid] = row
			list = append(list, row)
		}
		row.Cells[itoa(taskID)] = cell
		row.Total += cell.Score
		if cell.Score > 0 && (row.LastAt == nil || at.After(*row.LastAt)) {
			row.LastAt = &at
		}
	}
	for _, row := range list {
		if row.variantID != nil {
			row.VariantTotal = variantTotals[*row.variantID]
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
		Kind                  string    `json:"kind"`
		Title                 string    `json:"title"`
		Description           string    `json:"description"`
		SchemaID              *int64    `json:"schemaId"`
		StartsAt              time.Time `json:"startsAt"`
		EndsAt                time.Time `json:"endsAt"`
		IsPublished           bool      `json:"isPublished"`
		MaxAttempts           *int      `json:"maxAttempts"`
		ProctoringEnabled     bool      `json:"proctoringEnabled"`
		ProctoringMode        string    `json:"proctoringMode"`
		ProctoringIntervalSec int       `json:"proctoringIntervalSec"`
		ProctoringQuality     string    `json:"proctoringQuality"`
		VariantsEnabled       bool      `json:"variantsEnabled"`
		DynamicScoring        bool      `json:"dynamicScoring"`
		DynamicRates          []int     `json:"dynamicRates"`
	}
	if !decode(w, r, &q) {
		return
	}
	q.Title = strings.TrimSpace(q.Title)
	q.ProctoringQuality = strings.TrimSpace(q.ProctoringQuality)
	if q.Kind != KindExam {
		q.Kind, q.MaxAttempts, q.VariantsEnabled = KindOlympiad, nil, false
	}
	if q.ProctoringMode != "video" && q.ProctoringMode != "live" {
		q.ProctoringMode = "snapshots"
	}
	if q.ProctoringIntervalSec == 0 {
		q.ProctoringIntervalSec = 25
	}
	if len(q.DynamicRates) == 0 {
		q.DynamicRates = append([]int(nil), defaultDynamicRates...)
	}
	switch {
	case q.Title == "":
		fail(w, http.StatusBadRequest, "title_required")
		return
	case !q.EndsAt.After(q.StartsAt):
		fail(w, http.StatusBadRequest, "invalid_dates")
		return
	case q.MaxAttempts != nil && (*q.MaxAttempts < 1 || *q.MaxAttempts > 1000):
		fail(w, http.StatusBadRequest, "invalid_attempts")
		return
	case q.ProctoringIntervalSec < proctorMinIntervalSec || q.ProctoringIntervalSec > proctorMaxIntervalSec:
		fail(w, http.StatusBadRequest, "invalid_proctoring_interval")
		return
	case q.ProctoringQuality != "" && !validProctorVideoPreset(q.ProctoringQuality):
		fail(w, http.StatusBadRequest, "invalid_proctor_video_quality")
		return
	case !dynamicRatesValid(q.DynamicRates):
		fail(w, http.StatusBadRequest, "invalid_dynamic_rates")
		return
	}
	ratesJSON, err := json.Marshal(q.DynamicRates)
	if err != nil {
		internal(w, r, err)
		return
	}
	ctx := r.Context()
	id := pathID(r, "id")
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	schemaChanged := false
	if r.Method == http.MethodPost {
		err = tx.QueryRow(ctx,
			`INSERT INTO contests (kind, title, description, schema_id, starts_at, ends_at, is_published, max_attempts,
			                      proctoring_enabled, proctoring_mode, proctoring_interval_sec, proctoring_quality,
			                      variants_enabled, dynamic_scoring, dynamic_rates, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15::jsonb, $16) RETURNING id`,
			q.Kind, q.Title, q.Description, q.SchemaID, q.StartsAt, q.EndsAt, q.IsPublished, q.MaxAttempts,
			q.ProctoringEnabled, q.ProctoringMode, q.ProctoringIntervalSec, q.ProctoringQuality,
			q.VariantsEnabled, q.DynamicScoring, string(ratesJSON), u.ID).Scan(&id)
		if err == nil && q.VariantsEnabled {
			_, err = tx.Exec(ctx,
				`INSERT INTO exam_variants (contest_id, title, position) VALUES ($1, 'Вариант 1', 1)`, id)
		}
	} else {
		var oldSchema *int64
		var oldVariants bool
		err = tx.QueryRow(ctx, "SELECT schema_id, variants_enabled FROM contests WHERE id = $1 FOR UPDATE", id).
			Scan(&oldSchema, &oldVariants)
		if err == nil {
			// Scripts and variants are features of exams: an olympiad cannot keep them.
			var scripts bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM tasks WHERE contest_id = $1 AND kind = 'script')", id).Scan(&scripts); err == nil {
				if scripts && q.Kind != KindExam {
					fail(w, http.StatusBadRequest, "olympiad_scripts")
					return
				}
			}
			var variants int
			if err == nil {
				err = tx.QueryRow(ctx, "SELECT count(*) FROM exam_variants WHERE contest_id = $1", id).Scan(&variants)
			}
			if err == nil && oldVariants && !q.VariantsEnabled && variants > 0 {
				fail(w, http.StatusBadRequest, "contest_has_variants")
				return
			}
			if err == nil {
				schemaChanged = (oldSchema == nil) != (q.SchemaID == nil) ||
					(oldSchema != nil && q.SchemaID != nil && *oldSchema != *q.SchemaID)
				_, err = tx.Exec(ctx,
					`UPDATE contests SET kind = $2, title = $3, description = $4, schema_id = $5, starts_at = $6, ends_at = $7,
					        is_published = $8, max_attempts = $9, proctoring_enabled = $10, proctoring_mode = $11,
					        proctoring_interval_sec = $12, proctoring_quality = $13, variants_enabled = $14,
					        dynamic_scoring = $15, dynamic_rates = $16::jsonb
					 WHERE id = $1`,
					id, q.Kind, q.Title, q.Description, q.SchemaID, q.StartsAt, q.EndsAt, q.IsPublished, q.MaxAttempts,
					q.ProctoringEnabled, q.ProctoringMode, q.ProctoringIntervalSec, q.ProctoringQuality,
					q.VariantsEnabled, q.DynamicScoring, string(ratesJSON))
			}
			if err == nil && q.VariantsEnabled && !oldVariants && variants == 0 {
				// Turning variant mode on with existing tasks keeps them in the first variant.
				var variantID int64
				if err = tx.QueryRow(ctx,
					`INSERT INTO exam_variants (contest_id, title, position) VALUES ($1, 'Вариант 1', 1) RETURNING id`, id).
					Scan(&variantID); err == nil {
					_, err = tx.Exec(ctx, "UPDATE tasks SET variant_id = $2 WHERE contest_id = $1", id, variantID)
				}
			}
		}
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
	if err := tx.Commit(ctx); err != nil {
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
	id := pathID(r, "id")
	if _, err := s.db.Exec(r.Context(), "DELETE FROM contests WHERE id = $1", id); err != nil {
		internal(w, r, err)
		return
	}
	if err := s.removeProctorContestFiles(id); err != nil {
		slog.Warn("cannot remove proctoring files of a deleted contest", "contest", id, "err", err)
	}
	s.invalidate()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
