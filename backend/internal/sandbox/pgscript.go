package sandbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// PostgreSQL scripts run under writer roles <writer>_<schema>_<slot>. Copy i
// of schema S is the schema w<S>_<i>, owned by its own role: a script can
// reach only its own copy, so participants cannot read or lock other copies,
// including copies of another schema in the same slot. A run is one
// transaction rolled back at the end. A rollback does not restore sequences,
// so they are reset at the start of every run to the values left by the
// deployment script.

type pgCopy struct {
	hash  string
	reset string // statement restoring the sequences
	dirty bool
}

type copyKey struct {
	schemaID int64
	slot     int
}

func pgCopyNS(schemaID int64, slot int) string { return fmt.Sprintf("w%d_%d", schemaID, slot) }

func (e *pgEngine) writerRole(schemaID int64, slot int) string {
	return fmt.Sprintf("%s_%d_%d", e.writerUser, schemaID, slot)
}

func (e *pgEngine) writerPassword(schemaID int64, slot int) string {
	key := copyKey{schemaID, slot}
	e.writerMu.Lock()
	defer e.writerMu.Unlock()
	if e.writerPass == nil {
		e.writerPass = map[copyKey]string{}
	}
	pass := e.writerPass[key]
	if pass == "" {
		pass = randomSecret()
		e.writerPass[key] = pass
	}
	return pass
}

// ensureWriterRole creates or updates the role owning one schema copy. Its
// password is generated once per process and never leaves it.
func (e *pgEngine) ensureWriterRole(ctx context.Context, conn *pgx.Conn, dbIdent string, schemaID int64, slot int) error {
	name := e.writerRole(schemaID, slot)
	pass := e.writerPassword(schemaID, slot)
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)", name).Scan(&exists); err != nil {
		return err
	}
	verb := "CREATE"
	if exists {
		verb = "ALTER"
	}
	role := pgx.Identifier{name}.Sanitize()
	ms := e.timeout().Milliseconds()
	stmts := []string{
		fmt.Sprintf("%s ROLE %s LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION CONNECTION LIMIT 4 PASSWORD %s",
			verb, role, quoteLiteral(pass)),
		fmt.Sprintf("ALTER ROLE %s SET statement_timeout = %d", role, ms),
		fmt.Sprintf("ALTER ROLE %s SET lock_timeout = %d", role, ms),
		fmt.Sprintf("ALTER ROLE %s SET idle_in_transaction_session_timeout = 60000", role),
		fmt.Sprintf("ALTER ROLE %s SET work_mem = '8MB'", role),
		fmt.Sprintf("ALTER ROLE %s SET temp_file_limit = '256MB'", role),
		fmt.Sprintf("GRANT CONNECT, TEMPORARY ON DATABASE %s TO %s", dbIdent, role),
	}
	for _, q := range stmts {
		if _, err := conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", strings.SplitN(q, " PASSWORD ", 2)[0], err)
		}
	}
	return nil
}

func (e *pgEngine) dropWriterRole(ctx context.Context, conn *pgx.Conn, dbIdent, name string) error {
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)", name).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return nil
	}
	role := pgx.Identifier{name}.Sanitize()
	for _, q := range []string{
		"DROP OWNED BY " + role + " CASCADE",
		"REVOKE ALL ON DATABASE " + dbIdent + " FROM " + role,
		"DROP ROLE " + role,
	} {
		if _, err := conn.Exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// dropLegacyWriters removes the old per-slot roles <writer>_<slot> left by
// earlier versions; their copies are disposable and are rebuilt on demand.
func (e *pgEngine) dropLegacyWriters(ctx context.Context, conn *pgx.Conn, dbIdent string) error {
	for i := 1; i <= e.slots; i++ {
		name := fmt.Sprintf("%s_%d", e.writerUser, i)
		if err := e.dropWriterRole(ctx, conn, dbIdent, name); err != nil {
			return err
		}
	}
	return nil
}

// buildCopy (re)creates copy slot of the schema from its deployment script.
// The script runs as the writer role, so that the copy belongs to it.
func (e *pgEngine) buildCopy(ctx context.Context, tpl Template, slot int) (*pgCopy, error) {
	script, err := tpl.Load(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := e.adminConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	pc := conn.PgConn()
	exec := func(q string) error {
		_, err := pc.Exec(ctx, q).ReadAll()
		return err
	}
	var db string
	if err := conn.QueryRow(ctx, "SELECT current_database()").Scan(&db); err != nil {
		return nil, err
	}
	if err := e.ensureWriterRole(ctx, conn, pgx.Identifier{db}.Sanitize(), tpl.SchemaID, slot); err != nil {
		return nil, err
	}
	ns := pgCopyNS(tpl.SchemaID, slot)
	role := pgx.Identifier{e.writerRole(tpl.SchemaID, slot)}.Sanitize()
	if err := exec(fmt.Sprintf("DROP SCHEMA IF EXISTS %[1]s CASCADE; CREATE SCHEMA %[1]s AUTHORIZATION %[2]s", ns, role)); err != nil {
		return nil, err
	}
	if err := exec(fmt.Sprintf("SET ROLE %s; SET search_path = %s; SELECT setseed(%s)", role, ns, pgSeed)); err != nil {
		return nil, err
	}
	if err := exec(script); err != nil {
		_ = exec("ROLLBACK")
		_ = exec("RESET ROLE; DROP SCHEMA IF EXISTS " + ns + " CASCADE")
		return nil, &CopyError{Msg: pgError(err).Error()}
	}
	if pc.TxStatus() != 'I' {
		if err := exec("COMMIT"); err != nil {
			return nil, &CopyError{Msg: pgError(err).Error()}
		}
	}
	if err := exec("RESET ROLE"); err != nil {
		return nil, err
	}

	rows, err := conn.Query(ctx,
		`SELECT format('%I.%I', schemaname, sequencename), last_value, start_value FROM pg_sequences WHERE schemaname = $1`, ns)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sets []string
	for rows.Next() {
		var name string
		var last *int64
		var start int64
		if err := rows.Scan(&name, &last, &start); err != nil {
			return nil, err
		}
		if last != nil {
			sets = append(sets, fmt.Sprintf("setval(%s, %d, true)", quoteLiteral(name), *last))
		} else {
			sets = append(sets, fmt.Sprintf("setval(%s, %d, false)", quoteLiteral(name), start))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cp := &pgCopy{hash: scriptHash(script)}
	if len(sets) > 0 {
		cp.reset = "SELECT " + strings.Join(sets, ", ")
	}
	return cp, nil
}

func (e *pgEngine) prepareCopy(ctx context.Context, tpl Template, slot int) error {
	_, err := e.ensureCopy(ctx, tpl, slot)
	return err
}

func (e *pgEngine) ensureCopy(ctx context.Context, tpl Template, slot int) (*pgCopy, error) {
	key := copyKey{tpl.SchemaID, slot}
	e.copyMu.Lock()
	cp := e.pgCopies[key]
	e.copyMu.Unlock()
	if cp != nil && !cp.dirty && cp.hash == tpl.Hash {
		return cp, nil
	}
	// Building may take a while; it must not depend on the patience of the client.
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), copyBuildTimeout)
	defer cancel()
	cp, err := e.buildCopy(bctx, tpl, slot)
	e.copyMu.Lock()
	if err != nil {
		delete(e.pgCopies, key)
	} else {
		e.pgCopies[key] = cp
	}
	e.copyMu.Unlock()
	return cp, err
}

func (e *pgEngine) markDirty(schemaID int64, slot int) {
	e.copyMu.Lock()
	if cp := e.pgCopies[copyKey{schemaID, slot}]; cp != nil {
		cp.dirty = true
	}
	e.copyMu.Unlock()
}

func (e *pgEngine) dropCopies(ctx context.Context, schemaID int64) error {
	e.copyMu.Lock()
	for k := range e.pgCopies {
		if k.schemaID == schemaID {
			delete(e.pgCopies, k)
		}
	}
	e.copyMu.Unlock()
	conn, err := e.adminConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	rows, err := conn.Query(ctx, "SELECT nspname FROM pg_namespace WHERE nspname ~ $1", fmt.Sprintf(`^w%d_[0-9]+$`, schemaID))
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, ns := range names {
		if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+pgx.Identifier{ns}.Sanitize()+" CASCADE"); err != nil {
			return err
		}
	}
	rows, err = conn.Query(ctx, `SELECT rolname FROM pg_roles WHERE rolname ~ $1`,
		fmt.Sprintf(`^%s_%d_[0-9]+$`, regexp.QuoteMeta(e.writerUser), schemaID))
	if err != nil {
		return err
	}
	roles, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var db string
	if err := conn.QueryRow(ctx, "SELECT current_database()").Scan(&db); err != nil {
		return err
	}
	dbIdent := pgx.Identifier{db}.Sanitize()
	for _, role := range roles {
		if err := e.dropWriterRole(ctx, conn, dbIdent, role); err != nil {
			return err
		}
	}
	e.writerMu.Lock()
	for k := range e.writerPass {
		if k.schemaID == schemaID {
			delete(e.writerPass, k)
		}
	}
	e.writerMu.Unlock()
	return nil
}

// terminate stops a backend for sure: a script may have switched its
// statement_timeout off or catch query cancellation in PL/pgSQL.
func (e *pgEngine) terminate(pid uint32) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := e.adminConn(ctx)
	if err != nil {
		slog.Warn("cannot terminate a script backend", "pid", pid, "err", err)
		return
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "SELECT pg_terminate_backend($1)", int(pid)); err != nil {
		slog.Warn("cannot terminate a script backend", "pid", pid, "err", err)
	}
}

// isStatementError tells failures of a statement (part of the outcome of a
// run) from failures of the infrastructure.
func isStatementError(err error) bool {
	var qe *QueryError
	var ve *ValidationError
	return errors.As(err, &qe) || errors.As(err, &ve) || errors.Is(err, ErrTimeout) || errors.Is(err, ErrTooLarge)
}

// pgStatementError adds the PL/pgSQL context to the message of the DBMS.
func pgStatementError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ErrTimeout
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code != "57014" && pgErr.Where != "" {
		qe := pgError(err).(*QueryError)
		return &QueryError{Msg: qe.Msg + "\n" + pgErr.Where}
	}
	return pgError(err)
}

// execStatement runs one statement through the extended protocol, which
// accepts nothing but a single statement. Rows beyond keep are counted but
// not kept; budget is nil for check statements, whose results must be whole.
func (e *pgEngine) execStatement(ctx context.Context, pc *pgconn.PgConn, stmt string, keep, maxRows int, budget *outputBudget) (*Result, string, error) {
	rr := pc.ExecParams(ctx, stmt, nil, nil, nil, nil)
	var res *Result
	size := 0
	if fds := rr.FieldDescriptions(); len(fds) > 0 {
		res = &Result{Columns: make([]Column, len(fds)), Rows: [][]*string{}}
		for i, fd := range fds {
			res.Columns[i] = Column{Name: fd.Name, Kind: pgKind(fd.DataTypeOID)}
		}
		for rr.NextRow() {
			if res.RowCount == maxRows {
				res.Truncated = true
				continue
			}
			res.RowCount++
			if len(res.Rows) >= keep || size > maxResultBytes || (budget != nil && budget.bytes > maxOutputBytes) {
				continue
			}
			vals := rr.Values()
			row := make([]*string, len(vals))
			rowSize := 0
			for i, v := range vals {
				if v == nil {
					continue
				}
				s := string(v)
				if res.Columns[i].Kind == KindBool {
					s = map[string]string{"t": "true", "f": "false"}[s]
				}
				rowSize += len(s)
				row[i] = &s
			}
			size += rowSize
			if budget != nil {
				budget.bytes += rowSize
			}
			res.Rows = append(res.Rows, row)
		}
	}
	tag, err := rr.Close()
	if err != nil {
		return res, "", pgStatementError(ctx, err)
	}
	if budget == nil && size > maxResultBytes {
		return nil, "", ErrTooLarge
	}
	return res, tag.String(), nil
}

// runScript runs the statements on copy slot of the schema. A failure while
// setting the run up means the copy is broken: it is rebuilt and the run
// tried once more.
func (e *pgEngine) runScript(ctx context.Context, tpl Template, slot int, script, check []string, lim scriptLimits) (*ScriptRun, bool, error) {
	for attempt := 1; ; attempt++ {
		run, dirty, retry, err := e.runOnce(ctx, tpl, slot, script, check, lim)
		if !retry || attempt == 2 {
			if dirty {
				e.markDirty(tpl.SchemaID, slot)
			}
			return run, dirty, err
		}
		e.markDirty(tpl.SchemaID, slot)
	}
}

func (e *pgEngine) runOnce(ctx context.Context, tpl Template, slot int, script, check []string, lim scriptLimits) (run *ScriptRun, dirty, retry bool, err error) {
	cp, err := e.ensureCopy(ctx, tpl, slot)
	if err != nil {
		return nil, false, false, err
	}
	ccfg, err := pgx.ParseConfig(e.adminURL)
	if err != nil {
		return nil, false, false, err
	}
	cfg := &ccfg.Config
	cfg.User, cfg.Password = e.writerRole(tpl.SchemaID, slot), e.writerPassword(tpl.SchemaID, slot)
	cfg.RuntimeParams["application_name"] = "sqlcontest script"
	budget := &outputBudget{}
	var notices []string // of the statement being executed
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) {
		notices = budget.message(notices, n.Severity+": "+n.Message)
	}

	rctx, cancel := context.WithTimeout(ctx, lim.timeout)
	defer cancel()
	pc, err := pgconn.ConnectConfig(rctx, cfg)
	if err != nil {
		return nil, false, false, err
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = pc.Close(cctx)
	}()
	finished := make(chan struct{})
	defer close(finished)
	pid := pc.PID()
	go func() {
		select {
		case <-finished:
		case <-rctx.Done():
			select {
			case <-finished:
			default:
				e.terminate(pid)
			}
		}
	}()

	// The check fails with division by zero if the copy has vanished. The
	// savepoint taken before the script survives only if nothing ended the
	// transaction in between: that is verified at the end.
	ms := e.timeout().Milliseconds()
	ns := pgCopyNS(tpl.SchemaID, slot)
	setup := fmt.Sprintf("BEGIN; SET LOCAL search_path = %[1]s; SET LOCAL statement_timeout = %[2]d; SET LOCAL lock_timeout = %[2]d; "+
		"SELECT 1 / count(*) FROM pg_namespace WHERE nspname = '%[1]s'", ns, ms)
	if cp.reset != "" {
		setup += "; " + cp.reset
	}
	setup += "; SAVEPOINT sandbox_start"
	if _, err := pc.Exec(rctx, setup).ReadAll(); err != nil {
		return nil, true, rctx.Err() == nil, err
	}

	started := time.Now()
	run = &ScriptRun{Outputs: []Output{}}
	broken := false // the connection is gone: the state of the copy is unknown
	for i, stmt := range script {
		out := Output{SQL: statementText(stmt, pgLeading)}
		if code := pgForbidden(stmt); code != "" {
			run.Outputs = append(run.Outputs, out)
			run.Err, run.FailedAt = &ValidationError{code}, i
			break
		}
		notices = nil
		t0 := time.Now()
		res, tag, err := e.execStatement(rctx, pc, stmt, OutputRows, lim.maxRows, budget)
		out.Result, out.Tag, out.Messages, out.DurationMs = res, tag, notices, time.Since(t0).Milliseconds()
		run.Outputs = append(run.Outputs, out)
		if err != nil {
			if !isStatementError(err) {
				return nil, true, false, err
			}
			run.Err, run.FailedAt = err, i
			broken = pc.IsClosed()
			break
		}
		if pc.TxStatus() != 'T' {
			// Cannot happen: transaction control is refused above. Stop before
			// anything else runs outside of the transaction.
			run.Err, run.FailedAt = &ValidationError{"transaction_control"}, i
			dirty = true
			break
		}
	}
	if run.Err == nil {
		for i, stmt := range check {
			if code := pgForbidden(stmt); code != "" {
				run.Err, run.FailedAt, run.InCheck = &ValidationError{code}, i, true
				break
			}
			res, _, err := e.execStatement(rctx, pc, stmt, lim.maxRows, lim.maxRows, nil)
			if err != nil {
				if !isStatementError(err) {
					return nil, true, false, err
				}
				run.Err, run.FailedAt, run.InCheck = err, i, true
				broken = pc.IsClosed()
				break
			}
			if res != nil {
				run.Check = append(run.Check, res)
			}
		}
	}
	run.DurationMs = time.Since(started).Milliseconds()

	if broken || dirty {
		return run, true, false, nil
	}
	// Leave the copy as it was. The savepoint check runs under a fresh
	// deadline: a statement that hit the timeout must not doom the rollback.
	ectx, ecancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer ecancel()
	if _, err := pc.Exec(ectx, "ROLLBACK TO SAVEPOINT sandbox_start").ReadAll(); err != nil {
		dirty = true
	}
	if _, err := pc.Exec(ectx, "ROLLBACK").ReadAll(); err != nil {
		dirty = true
	}
	return run, dirty, false, nil
}
