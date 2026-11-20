package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"sqlcontest/internal/config"
	"sqlcontest/internal/sandbox"
)

// limits restrict participant requests. The environment gives the defaults
// (QUERY_TIMEOUT, SCRIPT_TIMEOUT, MAX_ROWS, RUN_INTERVAL, SUBMIT_INTERVAL,
// SANDBOX_MAX_CONNS); an administrator can change them on the status page.
// Changed values are kept in the settings table, take precedence over the
// environment and apply at once. A limits value is not changed once it is in
// force: clone it first (MaxConns is a map).
type limits struct {
	QueryTimeoutMs   int64            `json:"queryTimeoutMs"`   // one query or one statement of a script
	ScriptTimeoutMs  int64            `json:"scriptTimeoutMs"`  // a whole script of a control work
	MaxRows          int64            `json:"maxRows"`          // rows read from a result
	RunIntervalMs    int64            `json:"runIntervalMs"`    // pause between trial runs of a user
	SubmitIntervalMs int64            `json:"submitIntervalMs"` // pause between submissions of a user
	MaxConns         map[string]int64 `json:"maxConns"`         // queries at once, by DBMS
}

// limitBounds are the values an administrator may set, [min, max] by JSON
// field; the values from the environment are not checked. A query must end well
// before the HTTP write timeout of the server (5 minutes).
var limitBounds = map[string][2]int64{
	"queryTimeoutMs":   {100, 120_000},
	"scriptTimeoutMs":  {1_000, 240_000},
	"maxRows":          {1, 100_000},
	"runIntervalMs":    {0, 600_000},
	"submitIntervalMs": {0, 600_000},
	// Each DBMS must accept that many connections of the reader besides its
	// other clients; the save warns when PostgreSQL would not.
	"maxConns": {1, sandbox.MaxConnsLimit},
}

// defaultLimits are the limits of the environment for the DBMS in use.
func defaultLimits(cfg *config.Config, dbms []string) limits {
	l := limits{
		QueryTimeoutMs: cfg.QueryTimeout.Milliseconds(), ScriptTimeoutMs: cfg.ScriptTimeout.Milliseconds(), MaxRows: int64(cfg.MaxRows),
		RunIntervalMs: cfg.RunInterval.Milliseconds(), SubmitIntervalMs: cfg.SubmitInterval.Milliseconds(),
		MaxConns: map[string]int64{},
	}
	for _, d := range dbms {
		l.MaxConns[d] = int64(cfg.SandboxMaxConns)
	}
	return l
}

func (l limits) clone() limits {
	l.MaxConns = maps.Clone(l.MaxConns)
	return l
}

func (l limits) byField() map[string]int64 {
	return map[string]int64{
		"queryTimeoutMs": l.QueryTimeoutMs, "scriptTimeoutMs": l.ScriptTimeoutMs, "maxRows": l.MaxRows,
		"runIntervalMs": l.RunIntervalMs, "submitIntervalMs": l.SubmitIntervalMs,
	}
}

// invalidField returns the first field out of its bounds, or "". MaxConns must
// hold exactly the DBMS in use.
func (l limits) invalidField(dbms []string) string {
	values := l.byField()
	fields := make([]string, 0, len(values))
	for f := range values {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	for _, f := range fields {
		if b := limitBounds[f]; values[f] < b[0] || values[f] > b[1] {
			return f
		}
	}
	b := limitBounds["maxConns"]
	for d, n := range l.MaxConns {
		if !slices.Contains(dbms, d) || n < b[0] || n > b[1] {
			return "maxConns"
		}
	}
	if len(l.MaxConns) != len(dbms) {
		return "maxConns"
	}
	return ""
}

func millis(v int64) time.Duration { return time.Duration(v) * time.Millisecond }

func (l limits) runInterval() time.Duration    { return millis(l.RunIntervalMs) }
func (l limits) submitInterval() time.Duration { return millis(l.SubmitIntervalMs) }

func (l limits) sandbox() sandbox.Limits {
	return sandbox.Limits{Timeout: millis(l.QueryTimeoutMs), ScriptTimeout: millis(l.ScriptTimeoutMs), MaxRows: int(l.MaxRows)}
}

// curLimits returns the limits in force.
func (s *Server) curLimits() limits { return *s.lim.Load() }

// loadLimits puts the limits saved by administrators over the defaults.
func (s *Server) loadLimits(ctx context.Context) error {
	l := s.defaultLimits
	var raw []byte
	err := s.db.QueryRow(ctx, "SELECT value FROM settings WHERE key = 'limits'").Scan(&raw)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return fmt.Errorf("load limits: %w", err)
	default:
		// Saved values over the defaults: a DBMS added since keeps its default,
		// a DBMS no longer in use is forgotten.
		saved := l.clone()
		err := json.Unmarshal(raw, &saved)
		maps.DeleteFunc(saved.MaxConns, func(d string, _ int64) bool { return !slices.Contains(s.sb.Names(), d) })
		if err != nil || saved.invalidField(s.sb.Names()) != "" {
			slog.Warn("ignoring the saved limits", "value", string(raw), "err", err)
			break
		}
		l = saved
		s.limitsSaved.Store(true)
	}
	s.setLimits(ctx, l)
	return nil
}

// limitWarning tells the administrator about a DBMS that may not follow the
// new limits: "apply_failed" (Detail: the error; it gets them when it
// reconnects) or "too_many_conns" (PostgreSQL would give the queries only Room
// connections, so some of them would fail to connect).
type limitWarning struct {
	DBMS   string `json:"dbms"`
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
	Room   int    `json:"room,omitempty"`
}

// setLimits makes the limits current for new requests.
func (s *Server) setLimits(ctx context.Context, l limits) []limitWarning {
	s.lim.Store(&l)
	var warnings []limitWarning
	failed := func(dbms string, err error) {
		slog.Warn("cannot apply the limits", "dbms", dbms, "err", err)
		warnings = append(warnings, limitWarning{DBMS: dbms, Code: "apply_failed", Detail: err.Error()})
	}
	for dbms, err := range s.sb.SetLimits(ctx, l.sandbox()) {
		failed(dbms, err)
	}
	for dbms, n := range l.MaxConns {
		room, err := s.sb.SetMaxConns(ctx, dbms, int(n))
		switch {
		case err != nil:
			failed(dbms, err)
		case room >= 0 && int(n) > room:
			warnings = append(warnings, limitWarning{DBMS: dbms, Code: "too_many_conns", Room: room})
		}
	}
	sort.Slice(warnings, func(i, j int) bool { return warnings[i].DBMS+warnings[i].Code < warnings[j].DBMS+warnings[j].Code })
	return warnings
}

// limitsState is what the status page shows about the limits.
func (s *Server) limitsState() map[string]any {
	return map[string]any{
		"limits": s.curLimits(), "limitDefaults": s.defaultLimits, "limitsSaved": s.limitsSaved.Load(), "limitBounds": limitBounds,
	}
}

// maxExpectedRows is the longest reference result of the tasks that still take
// submissions: with fewer rows allowed, right answers would be too long.
func (s *Server) maxExpectedRows(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRow(ctx, `
		SELECT COALESCE(max(jsonb_array_length(r.value->'rows')), 0)
		FROM tasks t
		JOIN contests c ON c.id = t.contest_id
		CROSS JOIN LATERAL jsonb_each(CASE jsonb_typeof(t.expected) WHEN 'object' THEN t.expected ELSE '{}' END) e
		-- a query task keeps one result per DBMS, a script task a list of the check results
		CROSS JOIN LATERAL jsonb_array_elements(CASE jsonb_typeof(e.value) WHEN 'array' THEN e.value ELSE jsonb_build_array(e.value) END) r
		WHERE c.ends_at > now() AND jsonb_typeof(r.value->'rows') = 'array'`).Scan(&n)
	return n, err
}

func (s *Server) handleLimitsSave(w http.ResponseWriter, r *http.Request, u *User) {
	var l limits
	if !decode(w, r, &l) {
		return
	}
	if f := l.invalidField(s.sb.Names()); f != "" {
		fail(w, http.StatusBadRequest, "invalid_limits", f)
		return
	}
	need, err := s.maxExpectedRows(r.Context())
	if err != nil {
		internal(w, r, err)
		return
	}
	if l.MaxRows < need {
		fail(w, http.StatusConflict, "max_rows_below_expected", strconv.FormatInt(need, 10))
		return
	}
	body, _ := json.Marshal(l)
	if _, err := s.db.Exec(r.Context(), `
		INSERT INTO settings (key, value, updated_by) VALUES ('limits', $1::jsonb, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now(), updated_by = EXCLUDED.updated_by`,
		string(body), u.ID); err != nil {
		internal(w, r, err)
		return
	}
	s.limitsSaved.Store(true)
	s.respondLimits(w, r, l)
}

// handleLimitsReset returns to the limits of the environment.
func (s *Server) handleLimitsReset(w http.ResponseWriter, r *http.Request, _ *User) {
	if _, err := s.db.Exec(r.Context(), "DELETE FROM settings WHERE key = 'limits'"); err != nil {
		internal(w, r, err)
		return
	}
	s.limitsSaved.Store(false)
	s.respondLimits(w, r, s.defaultLimits.clone())
}

func (s *Server) respondLimits(w http.ResponseWriter, r *http.Request, l limits) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
	defer cancel()
	warnings := s.setLimits(ctx, l)
	st := s.limitsState()
	st["warnings"] = warnings
	slog.Info("limits changed", "limits", l, "saved", s.limitsSaved.Load())
	writeJSON(w, http.StatusOK, st)
}
