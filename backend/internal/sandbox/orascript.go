package sandbox

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"

	go_ora "github.com/sijms/go-ora/v2"
)

// Oracle scripts run as the owner of a copy: copy i of schema S is the user
// SC_<S>_W<i> with a password known only to this process. The user may create
// objects in its own schema only, so participants cannot reach each other's
// copies or the shared schemas. Oracle commits DDL at once, so a copy is
// rebuilt after every run; its slot stays busy until the rebuild is done.

type oraCopy struct {
	hash, password string
}

func oraCopyUser(schemaID int64, slot int) string { return fmt.Sprintf("SC_%d_W%d", schemaID, slot) }

// Privileges of a copy owner: its own objects of the kinds met in tasks.
const oraWriterPrivileges = "CREATE SESSION, CREATE TABLE, CREATE VIEW, CREATE SEQUENCE, CREATE PROCEDURE, CREATE TRIGGER, " +
	"CREATE TYPE, CREATE SYNONYM, CREATE MATERIALIZED VIEW"

func (e *oraEngine) bootstrapWriters(ctx context.Context) error {
	// CPU_PER_CALL backs up the timeout of the application; a call waiting
	// rather than computing is stopped by killing the session (killSessions).
	limits := fmt.Sprintf("LIMIT CPU_PER_CALL %d SESSIONS_PER_USER 4 IDLE_TIME 15 PASSWORD_LIFE_TIME UNLIMITED", int(e.timeout.Seconds()*100)+100)
	_, err := e.admin.ExecContext(ctx, "CREATE PROFILE "+oraWriterProfile+" "+limits)
	if oraHas(err, "ORA-02379") {
		_, err = e.admin.ExecContext(ctx, "ALTER PROFILE "+oraWriterProfile+" "+limits)
	}
	if err != nil {
		return fmt.Errorf("writer profile: %w", err)
	}
	var ts string
	if err := e.admin.QueryRowContext(ctx,
		"SELECT property_value FROM database_properties WHERE property_name = 'DEFAULT_PERMANENT_TABLESPACE'").Scan(&ts); err == nil && oraIdentRe.MatchString(ts) {
		e.tablespace = ts
	}
	return nil
}

// killSessions stops every session of the user. Copy owners are used by one
// run at a time, so this stops exactly the run of the slot.
func (e *oraEngine) killSessions(ctx context.Context, user string) {
	const q = `BEGIN
  FOR s IN (SELECT sid, serial# AS serial FROM v$session WHERE username = :1) LOOP
    BEGIN
      EXECUTE IMMEDIATE 'ALTER SYSTEM KILL SESSION ''' || s.sid || ',' || s.serial || ''' IMMEDIATE';
    EXCEPTION WHEN OTHERS THEN NULL;
    END;
  END LOOP;
END;`
	if _, err := e.admin.ExecContext(ctx, q, user); err != nil && ctx.Err() == nil {
		slog.Warn("cannot kill script sessions", "user", user, "err", err)
	}
}

func (e *oraEngine) buildCopy(ctx context.Context, tpl Template, slot int) (*oraCopy, error) {
	script, err := tpl.Load(ctx)
	if err != nil {
		return nil, err
	}
	user := oraCopyUser(tpl.SchemaID, slot)
	if err := e.drop(ctx, user); err != nil {
		return nil, err
	}
	pass := randomSecret()
	create := fmt.Sprintf(`CREATE USER %s IDENTIFIED BY "%s" PROFILE %s`, user, pass, oraWriterProfile)
	grants := []string{"GRANT " + oraWriterPrivileges + " TO " + user}
	if e.tablespace != "" {
		create += fmt.Sprintf(" DEFAULT TABLESPACE %[1]s QUOTA UNLIMITED ON %[1]s", e.tablespace)
	} else {
		grants = append(grants, "GRANT UNLIMITED TABLESPACE TO "+user)
	}
	if _, err := e.admin.ExecContext(ctx, create); err != nil {
		return nil, err
	}
	for _, q := range grants {
		if _, err := e.admin.ExecContext(ctx, q); err != nil {
			return nil, err
		}
	}
	if err := e.runIn(ctx, user, script); err != nil {
		_ = e.drop(context.WithoutCancel(ctx), user)
		return nil, &CopyError{Msg: err.Error()}
	}
	return &oraCopy{hash: scriptHash(script), password: pass}, nil
}

func (e *oraEngine) prepareCopy(ctx context.Context, tpl Template, slot int) error {
	_, err := e.ensureCopy(ctx, tpl, slot)
	return err
}

func (e *oraEngine) ensureCopy(ctx context.Context, tpl Template, slot int) (*oraCopy, error) {
	key := copyKey{tpl.SchemaID, slot}
	e.copyMu.Lock()
	cp := e.oraCopies[key]
	e.copyMu.Unlock()
	if cp != nil && cp.hash == tpl.Hash {
		return cp, nil
	}
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), copyBuildTimeout)
	defer cancel()
	cp, err := e.buildCopy(bctx, tpl, slot)
	e.copyMu.Lock()
	if err != nil {
		delete(e.oraCopies, key)
	} else {
		e.oraCopies[key] = cp
	}
	e.copyMu.Unlock()
	return cp, err
}

func (e *oraEngine) dropCopies(ctx context.Context, schemaID int64) error {
	e.copyMu.Lock()
	for k := range e.oraCopies {
		if k.schemaID == schemaID {
			delete(e.oraCopies, k)
		}
	}
	e.copyMu.Unlock()
	rows, err := e.admin.QueryContext(ctx, `SELECT username FROM all_users WHERE username LIKE :1 ESCAPE '\'`, fmt.Sprintf(`SC\_%d\_W%%`, schemaID))
	if err != nil {
		return err
	}
	var users []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			rows.Close()
			return err
		}
		users = append(users, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, u := range users {
		if oraIdentRe.MatchString(u) {
			if err := e.drop(ctx, u); err != nil {
				return err
			}
		}
	}
	return nil
}

func oraScriptError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ErrTimeout
	}
	return oraError(err)
}

var (
	oraDDLRe = regexp.MustCompile(`(?is)^(create|alter|drop)\s+(?:or\s+replace\s+)?(?:(?:non)?editionable\s+)?` +
		`(?:(?:global|private)\s+temporary\s+|unique\s+|bitmap\s+|public\s+|(?:no)?force\s+)*(package\s+body|type\s+body|materialized\s+view|[a-z]+)`)
	oraUnitRe = regexp.MustCompile(`(?is)^create\s+(?:or\s+replace\s+)?(?:(?:non)?editionable\s+)?` +
		`(package\s+body|type\s+body|function|procedure|package|trigger|type)\s+(?:(?:"[^"]+"|[a-z][a-z0-9_$#]*)\s*\.\s*)?("[^"]+"|[a-z][a-z0-9_$#]*)`)
	spacesRe = regexp.MustCompile(`\s+`)
)

// oraTag is a command tag in the manner of PostgreSQL.
func oraTag(stmt string, r sql.Result) string {
	w := leadingWords(stmt, 1, skipLeading)
	if len(w) == 0 {
		return ""
	}
	switch w[0] {
	case "INSERT", "UPDATE", "DELETE", "MERGE":
		n, _ := r.RowsAffected()
		return fmt.Sprintf("%s %d", w[0], n)
	case "BEGIN", "DECLARE":
		return "PL/SQL"
	case "CREATE", "ALTER", "DROP":
		if m := oraDDLRe.FindStringSubmatch(skipLeading(stmt)); m != nil {
			return strings.ToUpper(m[1] + " " + spacesRe.ReplaceAllString(m[2], " "))
		}
	}
	return w[0]
}

func (e *oraEngine) execStatement(ctx context.Context, conn *sql.Conn, stmt string, keep, maxRows int, budget *outputBudget) (*Result, string, error) {
	if w := leadingWords(stmt, 1, skipLeading); len(w) > 0 && (w[0] == "SELECT" || w[0] == "WITH") {
		rows, err := conn.QueryContext(ctx, stmt)
		if err != nil {
			return nil, "", oraScriptError(ctx, err)
		}
		defer rows.Close()
		res, err := scanOraRows(rows, keep, maxRows, budget)
		if err != nil {
			return nil, "", oraScriptError(ctx, err)
		}
		return res, fmt.Sprintf("SELECT %d", res.RowCount), nil
	}
	r, err := conn.ExecContext(ctx, stmt)
	if err != nil {
		return nil, "", oraScriptError(ctx, err)
	}
	return nil, oraTag(stmt, r), nil
}

// getOutput reads what the statement printed with DBMS_OUTPUT in one round trip.
const getOutput = `DECLARE
  l VARCHAR2(32767); s INTEGER; b VARCHAR2(32767); n PLS_INTEGER := 0;
BEGIN
  LOOP
    DBMS_OUTPUT.GET_LINE(l, s);
    EXIT WHEN s <> 0;
    n := n + 1;
    IF n <= 200 AND NVL(LENGTHB(b), 0) + NVL(LENGTHB(l), 0) < 30000 THEN
      b := b || l || CHR(10);
    END IF;
  END LOOP;
  :1 := b;
END;`

func (e *oraEngine) fetchOutput(ctx context.Context, conn *sql.Conn, budget *outputBudget) []string {
	var buf string
	if _, err := conn.ExecContext(ctx, getOutput, go_ora.Out{Dest: &buf, Size: 32767}); err != nil || buf == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(buf, "\n"), "\n") {
		out = budget.message(out, line)
	}
	return out
}

// compileErrors reports the errors of a PL/SQL unit the statement has just
// created: Oracle creates such a unit even if it does not compile.
func (e *oraEngine) compileErrors(ctx context.Context, conn *sql.Conn, stmt string) error {
	m := oraUnitRe.FindStringSubmatch(skipLeading(stmt))
	if m == nil {
		return nil
	}
	typ := strings.ToUpper(spacesRe.ReplaceAllString(m[1], " "))
	name := m[2]
	if strings.HasPrefix(name, `"`) {
		name = strings.Trim(name, `"`)
	} else {
		name = strings.ToUpper(name)
	}
	rows, err := conn.QueryContext(ctx,
		`SELECT line, position, text FROM user_errors WHERE name = :1 AND type = :2 AND attribute = 'ERROR' ORDER BY sequence`, name, typ)
	if err != nil {
		return nil // best effort: the unit has been created
	}
	defer rows.Close()
	var lines []string
	for rows.Next() && len(lines) < 50 {
		var line, pos int
		var text string
		if rows.Scan(&line, &pos, &text) == nil {
			lines = append(lines, fmt.Sprintf("%d/%d %s", line, pos, strings.TrimSpace(text)))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return &QueryError{Msg: fmt.Sprintf("%s %s created with compilation errors:\n%s", typ, name, strings.Join(lines, "\n"))}
}

// runScript runs the statements as the owner of the copy. The copy is dirty
// afterwards whatever happened.
func (e *oraEngine) runScript(ctx context.Context, tpl Template, slot int, script, check []string, lim scriptLimits) (*ScriptRun, bool, error) {
	cp, err := e.ensureCopy(ctx, tpl, slot)
	if err != nil {
		return nil, false, err
	}
	user := oraCopyUser(tpl.SchemaID, slot)
	e.copyMu.Lock()
	delete(e.oraCopies, copyKey{tpl.SchemaID, slot}) // from now on it has to be rebuilt
	e.copyMu.Unlock()

	u, err := url.Parse(e.adminURL)
	if err != nil {
		return nil, true, err
	}
	u.User = url.UserPassword(user, cp.password)
	db, err := sql.Open("oracle", u.String())
	if err != nil {
		return nil, true, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	rctx, cancel := context.WithTimeout(ctx, lim.timeout)
	defer cancel()
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-finished:
		case <-rctx.Done():
			select {
			case <-finished:
			default:
				kctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				e.killSessions(kctx, user)
				cancel()
			}
		}
	}()
	conn, err := db.Conn(rctx)
	if err != nil {
		return nil, true, err
	}
	defer discard(conn)
	if _, err := conn.ExecContext(rctx, "BEGIN DBMS_OUTPUT.ENABLE(NULL); END;"); err != nil {
		return nil, true, err
	}

	started := time.Now()
	run := &ScriptRun{Outputs: []Output{}}
	budget := &outputBudget{}
	for i, stmt := range script {
		out := Output{SQL: statementText(stmt, skipLeading)}
		t0 := time.Now()
		res, tag, err := e.execStatement(rctx, conn, stmt, OutputRows, lim.maxRows, budget)
		if err == nil {
			err = e.compileErrors(rctx, conn, stmt)
		}
		out.Result, out.Tag = res, tag
		out.Messages = e.fetchOutput(rctx, conn, budget)
		out.DurationMs = time.Since(t0).Milliseconds()
		run.Outputs = append(run.Outputs, out)
		if err != nil {
			if !isStatementError(err) {
				return nil, true, err
			}
			run.Err, run.FailedAt = err, i
			break
		}
	}
	if run.Err == nil {
		for i, stmt := range check {
			res, _, err := e.execStatement(rctx, conn, stmt, lim.maxRows, lim.maxRows, nil)
			if err == nil {
				err = e.compileErrors(rctx, conn, stmt)
			}
			if err != nil {
				if !isStatementError(err) {
					return nil, true, err
				}
				run.Err, run.FailedAt, run.InCheck = err, i, true
				break
			}
			if res != nil {
				run.Check = append(run.Check, res)
			}
		}
	}
	run.DurationMs = time.Since(started).Milliseconds()
	return run, true, nil
}
