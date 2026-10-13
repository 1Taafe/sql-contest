// Package sandbox runs participants' SELECT queries in the contest DBMS under
// read-only accounts and deploys the contest database schemas there.
package sandbox

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"
)

const (
	Postgres = "postgres"
	Oracle   = "oracle"

	maxResultBytes = 2 << 20
	queueWait      = 20 * time.Second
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
}

type slot struct {
	name string
	eng  engine
	sem  chan struct{}

	ready   atomic.Bool
	lastErr atomic.Value // string
	version atomic.Value // string
	pingMs  atomic.Int64

	queued, active                    atomic.Int64
	total, failed, timeouts, totalDur atomic.Int64
}

type Options struct {
	PGAdminURL, PGReaderUser, PGReaderPassword    string
	OraAdminURL, OraReaderUser, OraReaderPassword string
	MaxConns                                      int
	Timeout                                       time.Duration
	MaxRows                                       int
}

type Manager struct {
	slots   []*slot
	timeout time.Duration
	maxRows int
}

func NewManager(o Options) *Manager {
	m := &Manager{timeout: o.Timeout, maxRows: o.MaxRows}
	add := func(name string, e engine) {
		s := &slot{name: name, eng: e, sem: make(chan struct{}, o.MaxConns)}
		s.lastErr.Store("подключение…")
		s.version.Store("")
		m.slots = append(m.slots, s)
	}
	if o.PGAdminURL != "" {
		add(Postgres, &pgEngine{adminURL: o.PGAdminURL, readerUser: o.PGReaderUser, readerPass: o.PGReaderPassword, timeout: o.Timeout, maxConns: o.MaxConns})
	}
	if o.OraAdminURL != "" {
		add(Oracle, &oraEngine{adminURL: o.OraAdminURL, readerUser: o.OraReaderUser, readerPass: o.OraReaderPassword, timeout: o.Timeout, maxConns: o.MaxConns})
	}
	return m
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
	wait := time.NewTimer(queueWait)
	select {
	case s.sem <- struct{}{}:
		wait.Stop()
		s.queued.Add(-1)
	case <-wait.C:
		s.queued.Add(-1)
		return nil, 0, ErrBusy
	case <-ctx.Done():
		wait.Stop()
		s.queued.Add(-1)
		return nil, 0, ctx.Err()
	}
	s.active.Add(1)
	defer func() {
		s.active.Add(-1)
		<-s.sem
	}()

	// The DBMS enforces the timeout itself; the context is a backstop.
	qctx, cancel := context.WithTimeout(ctx, m.timeout+2*time.Second)
	defer cancel()
	start := time.Now()
	res, err := s.eng.run(qctx, s.eng.namespace(schemaID), query, m.maxRows)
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
	return s.eng.drop(ctx, s.eng.namespace(schemaID))
}

type Status struct {
	Name      string `json:"name"`
	Online    bool   `json:"online"`
	Error     string `json:"error,omitempty"`
	Version   string `json:"version"`
	PingMs    int64  `json:"pingMs"`
	MaxConns  int    `json:"maxConns"`
	OpenConns int    `json:"openConns"`
	BusyConns int    `json:"busyConns"`
	Active    int64  `json:"active"`
	Queued    int64  `json:"queued"`
	Total     int64  `json:"total"`
	Failed    int64  `json:"failed"`
	Timeouts  int64  `json:"timeouts"`
	AvgMs     int64  `json:"avgMs"`
}

func (m *Manager) Status() []Status {
	out := make([]Status, 0, len(m.slots))
	for _, s := range m.slots {
		st := Status{
			Name: s.name, Online: s.ready.Load(), Error: s.lastErr.Load().(string), Version: s.version.Load().(string),
			PingMs: s.pingMs.Load(), MaxConns: cap(s.sem), Active: s.active.Load(), Queued: s.queued.Load(),
			Total: s.total.Load(), Failed: s.failed.Load(), Timeouts: s.timeouts.Load(),
		}
		st.OpenConns, st.BusyConns = s.eng.poolStats()
		if st.Total > 0 {
			st.AvgMs = s.totalDur.Load() / st.Total
		}
		out = append(out, st)
	}
	return out
}
