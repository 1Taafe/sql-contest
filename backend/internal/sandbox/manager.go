// Package sandbox runs participants' SELECT queries in the contest DBMS under
// read-only accounts, runs their scripts on disposable copies of the schemas
// and deploys the contest database schemas there.
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

const (
	Postgres = "postgres"
	Oracle   = "oracle"

	maxResultBytes   = 2 << 20
	queueWait        = 20 * time.Second
	copyBuildTimeout = 3 * time.Minute
)

var (
	ErrTimeout     = errors.New("query timeout")
	ErrTooLarge    = errors.New("result too large")
	ErrBusy        = errors.New("dbms is busy")
	ErrUnavailable = errors.New("dbms is unavailable")
)

// QueryError is an error reported by the DBMS for the user's SQL text.
type QueryError struct{ Msg string }

func (e *QueryError) Error() string { return e.Msg }

// CopyError means that a copy of a schema for scripts cannot be built from the
// deployment script, e.g. because the script needs more than the owner of a
// copy may do.
type CopyError struct{ Msg string }

func (e *CopyError) Error() string { return e.Msg }

// Limits of participant queries and scripts. An administrator may change them
// while the server runs (SetLimits); every query reads the current ones.
type Limits struct {
	Timeout       time.Duration // one query or one statement of a script
	ScriptTimeout time.Duration // a whole script
	MaxRows       int
}

// limitsRef holds the current limits for the manager and the engines.
type limitsRef struct{ p atomic.Pointer[Limits] }

func newLimitsRef(l Limits) *limitsRef {
	r := &limitsRef{}
	r.p.Store(&l)
	return r
}

func (r *limitsRef) get() Limits               { return *r.p.Load() }
func (r *limitsRef) set(l Limits) (old Limits) { return *r.p.Swap(&l) }

type scriptLimits struct {
	timeout time.Duration // the whole run
	maxRows int
}

type engine interface {
	// bootstrap connects to the DBMS and prepares the read-only account. It is
	// retried until it succeeds, so it must be idempotent.
	bootstrap(ctx context.Context) error
	deploy(ctx context.Context, ns, script string) error
	drop(ctx context.Context, ns string) error
	run(ctx context.Context, ns, query string, maxRows int) (*Result, error)
	ping(ctx context.Context) (version string, err error)
	poolStats() (open, inUse int)
	namespace(schemaID int64) string

	// runScript runs the statements on copy slot of the schema; dirty means
	// that the copy must be rebuilt (prepareCopy) before it is used again.
	runScript(ctx context.Context, tpl Template, slot int, script, check []string, lim scriptLimits) (run *ScriptRun, dirty bool, err error)
	// prepareCopy builds the copy if it is missing, stale or dirty.
	prepareCopy(ctx context.Context, tpl Template, slot int) error
	dropCopies(ctx context.Context, schemaID int64) error

	// applyLimits brings the backstops of the timeout kept inside the DBMS
	// (set at bootstrap) in line with the current limits.
	applyLimits(ctx context.Context) error
	// setMaxConns keeps n, the queries at once, for sizing the reader pool at
	// bootstrap; applyMaxConns resizes the pool of the ready engine. room is
	// how many connections the DBMS would still give the reader, -1 if unknown.
	setMaxConns(n int)
	applyMaxConns(ctx context.Context) (room int, err error)
}

type slot struct {
	name   string
	eng    engine
	gate   *gate    // queries running at once
	copies chan int // free copy slots for scripts

	ready   atomic.Bool
	lastErr atomic.Value // string
	version atomic.Value // string
	pingMs  atomic.Int64

	queued, active                    atomic.Int64
	total, failed, timeouts, totalDur atomic.Int64
}

type Options struct {
	PGAdminURL, PGReaderUser, PGReaderPassword    string
	PGWriterUser                                  string // prefix of the roles running scripts
	OraAdminURL, OraReaderUser, OraReaderPassword string
	MaxConns                                      int
	Timeout                                       time.Duration // one query or one statement of a script
	MaxRows                                       int
	ScriptSlots                                   int           // copies of each schema: scripts run at the same time per DBMS
	ScriptTimeout                                 time.Duration // a whole script
}

type Manager struct {
	slots   []*slot
	lim     *limitsRef
	warming sync.Map // DBMS, schema and script hash of the copies being built by WarmCopies
}

// NewManager creates the manager; Options give the initial limits.
func NewManager(o Options) *Manager {
	o.ScriptSlots = max(o.ScriptSlots, 1)
	lim := newLimitsRef(Limits{Timeout: o.Timeout, ScriptTimeout: o.ScriptTimeout, MaxRows: o.MaxRows})
	m := &Manager{lim: lim}
	add := func(name string, e engine) {
		e.setMaxConns(o.MaxConns)
		s := &slot{name: name, eng: e, gate: newGate(o.MaxConns), copies: make(chan int, o.ScriptSlots)}
		for i := 1; i <= o.ScriptSlots; i++ {
			s.copies <- i
		}
		s.lastErr.Store("подключение…")
		s.version.Store("")
		m.slots = append(m.slots, s)
	}
	if o.PGAdminURL != "" {
		add(Postgres, &pgEngine{adminURL: o.PGAdminURL, readerUser: o.PGReaderUser, readerPass: o.PGReaderPassword, lim: lim,
			writerUser: o.PGWriterUser, slots: o.ScriptSlots, writerPass: map[copyKey]string{}, pgCopies: map[copyKey]*pgCopy{}})
	}
	if o.OraAdminURL != "" {
		add(Oracle, &oraEngine{adminURL: o.OraAdminURL, readerUser: o.OraReaderUser, readerPass: o.OraReaderPassword, lim: lim,
			slots: o.ScriptSlots, oraCopies: map[copyKey]*oraCopy{}})
	}
	return m
}

// SetMaxConns changes how many queries run at once in the DBMS. Running
// queries finish; with fewer places, new ones wait until fewer run. room is
// how many connections the ready DBMS would still give the queries, -1 if it
// is not known: with less room than places, some queries would not connect.
func (m *Manager) SetMaxConns(ctx context.Context, dbms string, n int) (room int, err error) {
	s := m.slot(dbms)
	if s == nil {
		return -1, ErrUnavailable
	}
	s.gate.resize(n)
	s.eng.setMaxConns(n)
	if !s.ready.Load() {
		return -1, nil // bootstrap sizes the pool
	}
	return s.eng.applyMaxConns(ctx)
}

// Limits returns the current limits.
func (m *Manager) Limits() Limits { return m.lim.get() }

// SetLimits changes the limits; queries and scripts already running keep the
// old ones. When the timeout changes, its backstops inside the ready DBMS
// follow (role settings in PostgreSQL, profiles in Oracle); a DBMS that is not
// ready gets them when it connects. The result holds the DBMS that failed.
func (m *Manager) SetLimits(ctx context.Context, l Limits) map[string]error {
	if old := m.lim.set(l); old.Timeout == l.Timeout {
		return nil
	}
	errs := map[string]error{}
	for _, s := range m.slots {
		if !s.ready.Load() {
			continue
		}
		if err := s.eng.applyLimits(ctx); err != nil {
			errs[s.name] = err
		}
	}
	return errs
}

// Start keeps the engines connected in the background: a DBMS may come up
// later than the application (Oracle starts for minutes) or restart.
func (m *Manager) Start(ctx context.Context) {
	for _, s := range m.slots {
		go func(s *slot) {
			for {
				m.check(ctx, s)
				wait := 15 * time.Second
				if !s.ready.Load() {
					wait = 5 * time.Second
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
		}(s)
	}
}

func (m *Manager) check(ctx context.Context, s *slot) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if !s.ready.Load() {
		if err := s.eng.bootstrap(cctx); err != nil {
			if s.lastErr.Swap(err.Error()) != err.Error() {
				slog.Warn("sandbox dbms is not ready", "dbms", s.name, "err", err)
			}
			return
		}
		slog.Info("sandbox dbms is ready", "dbms", s.name)
	}
	start := time.Now()
	v, err := s.eng.ping(cctx)
	if err != nil {
		s.ready.Store(false)
		s.lastErr.Store(err.Error())
		slog.Warn("sandbox dbms ping failed", "dbms", s.name, "err", err)
		return
	}
	s.pingMs.Store(time.Since(start).Milliseconds())
	s.version.Store(v)
	s.lastErr.Store("")
	s.ready.Store(true)
}

func (m *Manager) slot(dbms string) *slot {
	for _, s := range m.slots {
		if s.name == dbms {
			return s
		}
	}
	return nil
}

// Names lists the configured DBMS.
func (m *Manager) Names() []string {
	out := make([]string, len(m.slots))
	for i, s := range m.slots {
		out[i] = s.name
	}
	return out
}

func (m *Manager) Has(dbms string) bool { return m.slot(dbms) != nil }

// Run executes a single SELECT in the schema and returns at most MaxRows rows.
func (m *Manager) Run(ctx context.Context, dbms string, schemaID int64, query string) (*Result, time.Duration, error) {
	s := m.slot(dbms)
	if s == nil || !s.ready.Load() {
		return nil, 0, ErrUnavailable
	}
	query, err := ValidateSelect(query, dbms == Postgres)
	if err != nil {
		return nil, 0, err
	}

	s.queued.Add(1)
	err = s.gate.acquire(ctx, queueWait)
	s.queued.Add(-1)
	if err != nil {
		return nil, 0, err
	}
	s.active.Add(1)
	defer func() {
		s.active.Add(-1)
		s.gate.release()
	}()

	// The DBMS enforces the timeout itself; the context is a backstop.
	lim := m.lim.get()
	qctx, cancel := context.WithTimeout(ctx, lim.Timeout+2*time.Second)
	defer cancel()
	start := time.Now()
	res, err := s.eng.run(qctx, s.eng.namespace(schemaID), query, lim.MaxRows)
	dur := time.Since(start)
	if err != nil && errors.Is(qctx.Err(), context.DeadlineExceeded) {
		err = ErrTimeout
	}

	s.total.Add(1)
	s.totalDur.Add(dur.Milliseconds())
	var qe *QueryError
	switch {
	case err == nil:
	case errors.Is(err, ErrTimeout):
		s.timeouts.Add(1)
	case errors.As(err, &qe), errors.Is(err, ErrTooLarge):
	default:
		s.failed.Add(1)
		slog.Error("sandbox query failed", "dbms", dbms, "err", err)
	}
	return res, dur, err
}

// Deploy (re)creates the schema namespace and runs the script in it.
func (m *Manager) Deploy(ctx context.Context, dbms string, schemaID int64, script string) error {
	s := m.slot(dbms)
	if s == nil || !s.ready.Load() {
		return ErrUnavailable
	}
	return s.eng.deploy(ctx, s.eng.namespace(schemaID), script)
}

func (m *Manager) Drop(ctx context.Context, dbms string, schemaID int64) error {
	s := m.slot(dbms)
	if s == nil || !s.ready.Load() {
		return ErrUnavailable
	}
	if err := s.eng.dropCopies(ctx, schemaID); err != nil {
		return err
	}
	return s.eng.drop(ctx, s.eng.namespace(schemaID))
}

func (m *Manager) takeCopy(ctx context.Context, s *slot) (int, error) {
	s.queued.Add(1)
	defer s.queued.Add(-1)
	wait := time.NewTimer(queueWait)
	defer wait.Stop()
	select {
	case c := <-s.copies:
		return c, nil
	case <-wait.C:
		return 0, ErrBusy
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

// giveCopy returns the copy slot, rebuilding a dirty copy first: the next
// run must find a clean one. The rebuild does not hold up the caller.
func (m *Manager) giveCopy(s *slot, tpl Template, c int, dirty bool) {
	if !dirty {
		s.copies <- c
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), copyBuildTimeout)
		defer cancel()
		if err := s.eng.prepareCopy(ctx, tpl, c); err != nil {
			slog.Warn("cannot rebuild a schema copy", "dbms", s.name, "schema", tpl.SchemaID, "copy", c, "err", err)
		}
		s.copies <- c
	}()
}

// RunScript runs a script on a clean copy of the schema, then the check
// statements, which see what the script left. Nothing persists after the
// run. A failed statement ends the run and is reported in ScriptRun.Err; the
// returned error concerns the request itself (validation, busy DBMS, etc.).
func (m *Manager) RunScript(ctx context.Context, dbms string, tpl Template, script, check string) (*ScriptRun, error) {
	s := m.slot(dbms)
	if s == nil || !s.ready.Load() {
		return nil, ErrUnavailable
	}
	stmts, err := SplitScript(script, dbms, false)
	if err != nil {
		return nil, err
	}
	checks, err := SplitScript(check, dbms, true)
	if err != nil {
		return nil, err
	}
	c, err := m.takeCopy(ctx, s)
	if err != nil {
		return nil, err
	}
	s.active.Add(1)
	lim := m.lim.get()
	run, dirty, err := s.eng.runScript(ctx, tpl, c, stmts, checks, scriptLimits{timeout: lim.ScriptTimeout, maxRows: lim.MaxRows})
	s.active.Add(-1)
	m.giveCopy(s, tpl, c, dirty)

	s.total.Add(1)
	var ce *CopyError
	switch {
	case err == nil:
		s.totalDur.Add(run.DurationMs)
		if errors.Is(run.Err, ErrTimeout) {
			s.timeouts.Add(1)
		}
	case errors.As(err, &ce):
	default:
		s.failed.Add(1)
		slog.Error("sandbox script failed", "dbms", dbms, "err", err)
	}
	return run, err
}

// WarmCopies builds the missing copies of the schema in the background, so
// that the first runs do not wait for them.
func (m *Manager) WarmCopies(dbms string, tpl Template) {
	s := m.slot(dbms)
	if s == nil || !s.ready.Load() {
		return
	}
	key := fmt.Sprintf("%s:%d:%s", dbms, tpl.SchemaID, tpl.Hash)
	if _, busy := m.warming.LoadOrStore(key, true); busy {
		return
	}
	go func() {
		defer m.warming.Delete(key)
		for i := 0; i < cap(s.copies); i++ {
			ctx, cancel := context.WithTimeout(context.Background(), copyBuildTimeout)
			c, err := m.takeCopy(ctx, s)
			if err == nil {
				if err := s.eng.prepareCopy(ctx, tpl, c); err != nil {
					slog.Warn("cannot build a schema copy", "dbms", s.name, "schema", tpl.SchemaID, "copy", c, "err", err)
				}
				s.copies <- c
			}
			cancel()
			if err != nil {
				return
			}
		}
	}()
}

type Status struct {
	Name       string `json:"name"`
	Online     bool   `json:"online"`
	Error      string `json:"error,omitempty"`
	Version    string `json:"version"`
	PingMs     int64  `json:"pingMs"`
	MaxConns   int    `json:"maxConns"`
	OpenConns  int    `json:"openConns"`
	BusyConns  int    `json:"busyConns"`
	Active     int64  `json:"active"`
	Queued     int64  `json:"queued"`
	Total      int64  `json:"total"`
	Failed     int64  `json:"failed"`
	Timeouts   int64  `json:"timeouts"`
	AvgMs      int64  `json:"avgMs"`
	Copies     int    `json:"copies"`     // copy slots for scripts
	CopiesBusy int    `json:"copiesBusy"` // running a script or being rebuilt
}

func (m *Manager) Status() []Status {
	out := make([]Status, 0, len(m.slots))
	for _, s := range m.slots {
		st := Status{
			Name: s.name, Online: s.ready.Load(), Error: s.lastErr.Load().(string), Version: s.version.Load().(string),
			PingMs: s.pingMs.Load(), MaxConns: s.gate.capacity(), Active: s.active.Load(), Queued: s.queued.Load(),
			Total: s.total.Load(), Failed: s.failed.Load(), Timeouts: s.timeouts.Load(),
			Copies: cap(s.copies), CopiesBusy: cap(s.copies) - len(s.copies),
		}
		st.OpenConns, st.BusyConns = s.eng.poolStats()
		if st.Total > 0 {
			st.AvgMs = s.totalDur.Load() / st.Total
		}
		out = append(out, st)
	}
	return out
}
