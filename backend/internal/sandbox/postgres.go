package sandbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgEngine keeps every contest schema in its own PostgreSQL schema of the
// sandbox database. Queries run through a pool of connections of a role that
// can only read those schemas; scripts run on copies of them (pgscript.go).
type pgEngine struct {
	adminURL, readerUser, readerPass string
	lim                              *limitsRef
	maxConns                         atomic.Int32 // queries at once (the gate of the manager)
	reader                           *pgxpool.Pool

	writerUser string // prefix of the writer roles, one role per schema and copy slot
	slots      int    // copy slots
	writerMu   sync.Mutex
	writerPass map[copyKey]string // by schema and slot, generated once per process

	copyMu   sync.Mutex
	pgCopies map[copyKey]*pgCopy
}

// pgSeed makes random() in deployment scripts give the same data every time,
// so that all copies of a schema are alike.
const pgSeed = "0.5"

func (e *pgEngine) namespace(schemaID int64) string { return fmt.Sprintf("s%d", schemaID) }

func (e *pgEngine) timeout() time.Duration { return e.lim.get().Timeout }

func (e *pgEngine) setMaxConns(n int) { e.maxConns.Store(int32(n)) }

// applyMaxConns needs nothing from the pool (see bootstrap). It tells how many
// more connections the reader may open: the server keeps some for superusers,
// and the other clients (the application itself, scripts) hold their own.
func (e *pgEngine) applyMaxConns(ctx context.Context) (int, error) {
	conn, err := e.adminConn(ctx)
	if err != nil {
		return -1, err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	var room int
	err = conn.QueryRow(ctx, `
		SELECT current_setting('max_connections')::int - current_setting('superuser_reserved_connections')::int
		     - COALESCE(current_setting('reserved_connections', true), '0')::int
		     - (SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'client backend' AND usename IS DISTINCT FROM $1)`,
		e.readerUser).Scan(&room)
	if err != nil {
		return -1, err
	}
	return room, nil
}

// applyLimits sets the default timeouts of the sandbox roles to the current
// limit. Queries and scripts set them for themselves (SET LOCAL); the role
// settings are a backstop.
func (e *pgEngine) applyLimits(ctx context.Context) error {
	conn, err := e.adminConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	ms := e.timeout().Milliseconds()
	stmts := []string{fmt.Sprintf("ALTER ROLE %s SET statement_timeout = %d", pgx.Identifier{e.readerUser}.Sanitize(), ms)}
	rows, err := conn.Query(ctx, `SELECT rolname FROM pg_roles WHERE rolname ~ $1`,
		fmt.Sprintf(`^%s_[0-9]+_[0-9]+$`, regexp.QuoteMeta(e.writerUser)))
	if err != nil {
		return err
	}
	var writers []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		writers = append(writers, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, name := range writers {
		role := pgx.Identifier{name}.Sanitize()
		stmts = append(stmts, fmt.Sprintf("ALTER ROLE %s SET statement_timeout = %d", role, ms), fmt.Sprintf("ALTER ROLE %s SET lock_timeout = %d", role, ms))
	}
	for _, q := range stmts {
		if _, err := conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}
	return nil
}

func quoteLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func (e *pgEngine) adminConn(ctx context.Context) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(e.adminURL)
	if err != nil {
		return nil, err
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "3D000" {
		// The sandbox database does not exist yet: create it.
		dbName := cfg.Database
		cfg.Database = "postgres"
		c, err := pgx.ConnectConfig(ctx, cfg)
		if err != nil {
			return nil, err
		}
		_, err = c.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{dbName}.Sanitize())
		c.Close(ctx)
		if err != nil {
			return nil, err
		}
		cfg.Database = dbName
		return pgx.ConnectConfig(ctx, cfg)
	}
	return conn, err
}

func (e *pgEngine) bootstrap(ctx context.Context) error {
	conn, err := e.adminConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))

	role := pgx.Identifier{e.readerUser}.Sanitize()
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)", e.readerUser).Scan(&exists); err != nil {
		return err
	}
	verb := "CREATE"
	if exists {
		verb = "ALTER"
	}
	var db string
	if err := conn.QueryRow(ctx, "SELECT current_database()").Scan(&db); err != nil {
		return err
	}
	dbIdent := pgx.Identifier{db}.Sanitize()
	stmts := []string{
		fmt.Sprintf("%s ROLE %s LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD %s", verb, role, quoteLiteral(e.readerPass)),
		fmt.Sprintf("ALTER ROLE %s SET statement_timeout = %d", role, e.timeout().Milliseconds()),
		fmt.Sprintf("ALTER ROLE %s SET idle_in_transaction_session_timeout = 60000", role),
		fmt.Sprintf("ALTER ROLE %s SET work_mem = '8MB'", role),
		fmt.Sprintf("ALTER ROLE %s SET temp_file_limit = '256MB'", role),
		fmt.Sprintf("REVOKE ALL ON DATABASE %s FROM PUBLIC", dbIdent),
		fmt.Sprintf("GRANT CONNECT ON DATABASE %s TO %s", dbIdent, role),
		"REVOKE CREATE ON SCHEMA public FROM PUBLIC",
	}
	for _, q := range stmts {
		if _, err := conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", strings.SplitN(q, " PASSWORD ", 2)[0], err)
		}
	}
	if err := e.dropLegacyWriters(ctx, conn, dbIdent); err != nil {
		slog.Warn("cannot remove legacy PostgreSQL writer roles", "err", err)
	}

	if e.reader == nil {
		cfg, err := pgxpool.ParseConfig(e.adminURL)
		if err != nil {
			return err
		}
		cfg.ConnConfig.User, cfg.ConnConfig.Password = e.readerUser, e.readerPass
		// The pool cannot grow later: it is sized for the largest setting, the
		// gate of the manager keeps the queries at once, and connections open
		// only when queries need them.
		cfg.MaxConns = max(e.maxConns.Load(), MaxConnsLimit)
		cfg.MinConns = 0
		cfg.MaxConnIdleTime = 5 * time.Minute
		pool, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			return err
		}
		e.reader = pool
	}
	return e.reader.Ping(ctx)
}

func (e *pgEngine) ping(ctx context.Context) (string, error) {
	var v string
	err := e.reader.QueryRow(ctx, "SELECT current_setting('server_version')").Scan(&v)
	return "PostgreSQL " + v, err
}

func (e *pgEngine) poolStats() (int, int) {
	if e.reader == nil {
		return 0, 0
	}
	st := e.reader.Stat()
	return int(st.TotalConns()), int(st.AcquiredConns())
}

func pgError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	if pgErr.Code == "57014" { // query_canceled: statement_timeout fired
		return ErrTimeout
	}
	msg := pgErr.Message
	if pgErr.Detail != "" {
		msg += "\n" + pgErr.Detail
	}
	if pgErr.Hint != "" {
		msg += "\n" + pgErr.Hint
	}
	return &QueryError{Msg: msg}
}

func (e *pgEngine) drop(ctx context.Context, ns string) error {
	conn, err := e.adminConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	_, err = conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+ns+" CASCADE")
	return err
}

func (e *pgEngine) deploy(ctx context.Context, ns, script string) error {
	// A dedicated connection: whatever the script does to the session dies with it.
	conn, err := e.adminConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	pc := conn.PgConn()
	exec := func(q string) error {
		_, err := pc.Exec(ctx, q).ReadAll()
		return err
	}
	if err := exec("DROP SCHEMA IF EXISTS " + ns + " CASCADE; CREATE SCHEMA " + ns); err != nil {
		return err
	}
	if err := exec("SET search_path = " + ns + "; SELECT setseed(" + pgSeed + ")"); err != nil {
		return err
	}
	if err := exec(script); err != nil {
		_ = exec("ROLLBACK")
		_ = exec("DROP SCHEMA IF EXISTS " + ns + " CASCADE")
		return pgError(err)
	}
	if pc.TxStatus() != 'I' {
		if err := exec("COMMIT"); err != nil {
			return pgError(err)
		}
	}
	role := pgx.Identifier{e.readerUser}.Sanitize()
	return exec(fmt.Sprintf("GRANT USAGE ON SCHEMA %[1]s TO %[2]s; GRANT SELECT ON ALL TABLES IN SCHEMA %[1]s TO %[2]s", ns, role))
}

func pgKind(oid uint32) string {
	switch oid {
	case 20, 21, 23, 26, 700, 701, 790, 1700:
		return KindNum
	case 16:
		return KindBool
	case 1082, 1114:
		return KindTime
	}
	return KindText
}

func (e *pgEngine) run(ctx context.Context, ns, query string, maxRows int) (*Result, error) {
	c, err := e.reader.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Release()
	pc := c.Conn().PgConn()

	setup := fmt.Sprintf("BEGIN READ ONLY; SET LOCAL search_path = %s; SET LOCAL statement_timeout = %d; SET LOCAL cursor_tuple_fraction = 1",
		ns, e.timeout().Milliseconds())
	if _, err := pc.Exec(ctx, setup).ReadAll(); err != nil {
		return nil, err
	}
	defer func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if _, err := pc.Exec(rctx, "ROLLBACK").ReadAll(); err != nil {
			pc.Close(rctx) // the pool discards closed connections
		}
	}()

	// A cursor accepts nothing but a query, and lets the server stop producing
	// rows at the limit. The extended protocol rejects multiple statements.
	if _, err := pc.ExecParams(ctx, "DECLARE _q NO SCROLL CURSOR FOR "+query, nil, nil, nil, nil).Close(); err != nil {
		return nil, pgError(err)
	}
	rr := pc.ExecParams(ctx, fmt.Sprintf("FETCH %d FROM _q", maxRows+1), nil, nil, nil, nil)
	// SELECT without a select list, e.g. a lone "select", is a row without
	// columns: the columns are still a list, so that the browser gets [] and not null.
	res := &Result{Rows: [][]*string{}, Columns: []Column{}}
	for _, fd := range rr.FieldDescriptions() {
		res.Columns = append(res.Columns, Column{Name: fd.Name, Kind: pgKind(fd.DataTypeOID)})
	}
	size := 0
	for rr.NextRow() {
		if len(res.Rows) == maxRows {
			res.Truncated = true
			continue
		}
		if size > maxResultBytes {
			continue
		}
		vals := rr.Values()
		row := make([]*string, len(vals))
		for i, v := range vals {
			if v == nil {
				continue
			}
			s := string(v)
			if res.Columns[i].Kind == KindBool {
				s = map[string]string{"t": "true", "f": "false"}[s]
			}
			size += len(s)
			row[i] = &s
		}
		res.Rows = append(res.Rows, row)
	}
	if _, err := rr.Close(); err != nil {
		return nil, pgError(err)
	}
	if size > maxResultBytes {
		return nil, ErrTooLarge
	}
	res.RowCount = len(res.Rows)
	return res, nil
}
