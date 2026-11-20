package sandbox

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/sijms/go-ora/v2"
)

// oraEngine keeps every contest schema in its own Oracle user (schema) without
// a password. Queries run as a single reader user that only has CREATE SESSION
// and READ on the deployed tables, with CURRENT_SCHEMA switched per query.
// Scripts run on copies of the schemas (orascript.go).
type oraEngine struct {
	adminURL, readerUser, readerPass string
	lim                              *limitsRef
	maxConns                         atomic.Int32 // queries at once (the gate of the manager)
	admin, reader                    *sql.DB

	slots      int    // copy slots
	tablespace string // default permanent tablespace, for the quota of copies

	copyMu    sync.Mutex
	oraCopies map[copyKey]*oraCopy
}

const (
	oraProfile       = "CONTEST_READER_PROFILE"
	oraWriterProfile = "CONTEST_WRITER_PROFILE"
)

var oraIdentRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,60}$`)

func (e *oraEngine) namespace(schemaID int64) string { return fmt.Sprintf("SC_%d", schemaID) }

func (e *oraEngine) timeout() time.Duration { return e.lim.get().Timeout }

func (e *oraEngine) setMaxConns(n int) { e.maxConns.Store(int32(n)) }

// applyMaxConns resizes the reader pool: running queries keep their sessions,
// the extra ones close when they are returned. The room is not checked.
func (e *oraEngine) applyMaxConns(context.Context) (int, error) {
	e.sizeReader()
	return -1, nil
}

func (e *oraEngine) sizeReader() {
	n := int(e.maxConns.Load())
	e.reader.SetMaxOpenConns(n)
	e.reader.SetMaxIdleConns(n)
}

// cpuPerCall is the CPU_PER_CALL limit of the sandbox profiles in 1/100 s: the
// timeout of a query and a second more.
func (e *oraEngine) cpuPerCall() int { return int(e.timeout().Seconds()*100) + 100 }

// applyLimits sets the CPU limit of the sandbox profiles to the current timeout.
func (e *oraEngine) applyLimits(ctx context.Context) error {
	for _, p := range []string{oraProfile, oraWriterProfile} {
		if _, err := e.admin.ExecContext(ctx, fmt.Sprintf("ALTER PROFILE %s LIMIT CPU_PER_CALL %d", p, e.cpuPerCall())); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
	}
	return nil
}

func oraHas(err error, code string) bool { return err != nil && strings.Contains(err.Error(), code) }

func (e *oraEngine) bootstrap(ctx context.Context) error {
	e.readerUser = strings.ToUpper(e.readerUser)
	if !oraIdentRe.MatchString(e.readerUser) || strings.ContainsAny(e.readerPass, `"'`) || e.readerPass == "" {
		return errors.New("invalid ORACLE_READER_USER / ORACLE_READER_PASSWORD")
	}
	if e.admin == nil {
		db, err := sql.Open("oracle", e.adminURL)
		if err != nil {
			return err
		}
		db.SetMaxOpenConns(4) // deployments, copy rebuilds and stopping runaway scripts
		db.SetConnMaxIdleTime(time.Minute)
		e.admin = db
	}
	var n int
	if err := e.admin.QueryRowContext(ctx, "SELECT COUNT(*) FROM all_users WHERE username = :1", e.readerUser).Scan(&n); err != nil {
		return err
	}
	verb := "CREATE"
	if n > 0 {
		verb = "ALTER"
	}
	if _, err := e.admin.ExecContext(ctx, fmt.Sprintf(`%s USER %s IDENTIFIED BY "%s" ACCOUNT UNLOCK`, verb, e.readerUser, e.readerPass)); err != nil {
		return fmt.Errorf("%s USER: %w", verb, err)
	}
	if _, err := e.admin.ExecContext(ctx, "GRANT CREATE SESSION TO "+e.readerUser); err != nil {
		return err
	}
	// Server-side limit of CPU time per call (in 1/100 s) as a backstop for the
	// client-side timeout. Best effort: needs RESOURCE_LIMIT = TRUE (the default).
	limits := fmt.Sprintf("LIMIT CPU_PER_CALL %d PASSWORD_LIFE_TIME UNLIMITED", e.cpuPerCall())
	_, err := e.admin.ExecContext(ctx, "CREATE PROFILE "+oraProfile+" "+limits)
	if oraHas(err, "ORA-02379") {
		_, err = e.admin.ExecContext(ctx, "ALTER PROFILE "+oraProfile+" "+limits)
	}
	if err == nil {
		_, err = e.admin.ExecContext(ctx, "ALTER USER "+e.readerUser+" PROFILE "+oraProfile)
	}
	if err != nil {
		return fmt.Errorf("reader profile: %w", err)
	}
	if err := e.bootstrapWriters(ctx); err != nil {
		return err
	}

	if e.reader == nil {
		u, err := url.Parse(e.adminURL)
		if err != nil {
			return err
		}
		u.User = url.UserPassword(e.readerUser, e.readerPass)
		db, err := sql.Open("oracle", u.String())
		if err != nil {
			return err
		}
		db.SetConnMaxIdleTime(5 * time.Minute)
		e.reader = db
	}
	// The setting may have changed while the DBMS was away.
	e.sizeReader()
	return e.reader.PingContext(ctx)
}

func (e *oraEngine) ping(ctx context.Context) (string, error) {
	var one int
	if err := e.reader.QueryRowContext(ctx, "SELECT 1 FROM dual").Scan(&one); err != nil {
		return "", err
	}
	var v string
	if err := e.admin.QueryRowContext(ctx, "SELECT banner FROM v$version WHERE ROWNUM = 1").Scan(&v); err != nil {
		return "Oracle", nil
	}
	return v, nil
}

func (e *oraEngine) poolStats() (int, int) {
	if e.reader == nil {
		return 0, 0
	}
	st := e.reader.Stats()
	return st.OpenConnections, st.InUse
}

// discard closes the connection for good instead of returning it to the pool:
// its session state (current schema, a running statement) must not leak.
func discard(c *sql.Conn) {
	_ = c.Raw(func(any) error { return driver.ErrBadConn })
	_ = c.Close()
}

// drop removes the user with everything it owns. Sessions of the user (a
// script that is still running) are killed first.
func (e *oraEngine) drop(ctx context.Context, ns string) error {
	for attempt := 1; ; attempt++ {
		_, err := e.admin.ExecContext(ctx, "DROP USER "+ns+" CASCADE")
		switch {
		case err == nil, oraHas(err, "ORA-01918"): // dropped; does not exist
			return nil
		case oraHas(err, "ORA-01940") && attempt < 20: // cannot drop a user that is currently connected
			e.killSessions(ctx, ns)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
		default:
			return err
		}
	}
}

// oraSeed makes DBMS_RANDOM in deployment scripts give the same data every
// time, so that all copies of a schema are alike.
const oraSeed = "BEGIN DBMS_RANDOM.SEED(0); END;"

// runIn executes a deployment script with the current schema set to ns.
func (e *oraEngine) runIn(ctx context.Context, ns, script string) error {
	conn, err := e.admin.Conn(ctx)
	if err != nil {
		return err
	}
	defer discard(conn)
	if _, err := conn.ExecContext(ctx, "ALTER SESSION SET CURRENT_SCHEMA = "+ns); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, oraSeed); err != nil {
		return err
	}
	for i, stmt := range SplitOracleScript(script) {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			if len(stmt) > 300 {
				stmt = stmt[:300] + "…"
			}
			return &QueryError{Msg: fmt.Sprintf("%v\n(команда №%d: %s)", err, i+1, stmt)}
		}
	}
	return nil
}

func (e *oraEngine) deploy(ctx context.Context, ns, script string) error {
	if err := e.drop(ctx, ns); err != nil {
		return err
	}
	if _, err := e.admin.ExecContext(ctx, "CREATE USER "+ns+" NO AUTHENTICATION"); err != nil {
		return err
	}
	if _, err := e.admin.ExecContext(ctx, "GRANT UNLIMITED TABLESPACE TO "+ns); err != nil {
		return err
	}
	if err := e.runIn(ctx, ns, script); err != nil {
		_ = e.drop(context.WithoutCancel(ctx), ns)
		return err
	}

	rows, err := e.admin.QueryContext(ctx, "SELECT object_name FROM all_objects WHERE owner = :1 AND object_type IN ('TABLE', 'VIEW')", ns)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		names = append(names, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, name := range names {
		// READ, unlike SELECT, does not allow locking rows with FOR UPDATE.
		q := fmt.Sprintf(`GRANT READ ON %s."%s" TO %s`, ns, strings.ReplaceAll(name, `"`, `""`), e.readerUser)
		if _, err := e.admin.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func oraKind(typeName string) string {
	t := strings.ToUpper(typeName)
	switch {
	case strings.Contains(t, "NUMBER"), strings.Contains(t, "FLOAT"), strings.Contains(t, "DOUBLE"), strings.Contains(t, "INT"):
		return KindNum
	case strings.Contains(t, "DATE"), strings.Contains(t, "TIMESTAMP"):
		return KindTime
	}
	return KindText
}

func oraValue(v any) (string, string) {
	switch x := v.(type) {
	case string:
		return x, ""
	case int64:
		return strconv.FormatInt(x, 10), KindNum
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), KindNum
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32), KindNum
	case bool:
		return strconv.FormatBool(x), KindBool
	case time.Time:
		switch {
		case x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0:
			return x.Format("2006-01-02"), KindTime
		case x.Nanosecond() == 0:
			return x.Format("2006-01-02 15:04:05"), KindTime
		}
		return x.Format("2006-01-02 15:04:05.000000"), KindTime
	case []byte:
		return hex.EncodeToString(x), ""
	}
	return fmt.Sprint(v), ""
}

func (e *oraEngine) run(ctx context.Context, ns, query string, maxRows int) (res *Result, err error) {
	conn, err := e.reader.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		if ctx.Err() != nil {
			discard(conn) // a cancelled call leaves the session in an unknown state
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				err = ErrTimeout
			}
			return
		}
		conn.Close()
	}()
	if _, err := conn.ExecContext(ctx, "ALTER SESSION SET CURRENT_SCHEMA = "+ns); err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, oraError(err)
	}
	defer rows.Close()

	res, err = scanOraRows(rows, maxRows, maxRows, nil)
	if err != nil {
		return nil, oraError(err)
	}
	return res, nil
}

// scanOraRows reads a result set: at most maxRows rows, of which the first
// keep are kept. budget is nil when the result must be whole (it is compared
// with another), and limits the kept rows of a script run otherwise.
func scanOraRows(rows *sql.Rows, keep, maxRows int, budget *outputBudget) (*Result, error) {
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	res := &Result{Rows: [][]*string{}, Columns: make([]Column, len(names))}
	types, _ := rows.ColumnTypes()
	for i, name := range names {
		res.Columns[i] = Column{Name: name, Kind: KindText}
		if i < len(types) {
			res.Columns[i].Kind = oraKind(types[i].DatabaseTypeName())
		}
	}
	vals := make([]any, len(names))
	ptrs := make([]any, len(names))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	size := 0
	for rows.Next() {
		if res.RowCount == maxRows {
			res.Truncated = true
			break
		}
		res.RowCount++
		if len(res.Rows) >= keep || (budget != nil && budget.bytes > maxOutputBytes) {
			continue
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make([]*string, len(vals))
		rowSize := 0
		for i, v := range vals {
			if v == nil {
				continue
			}
			s, kind := oraValue(v)
			if kind != "" {
				res.Columns[i].Kind = kind
			}
			rowSize += len(s)
			row[i] = &s
		}
		size += rowSize
		if budget != nil {
			budget.bytes += rowSize
		} else if size > maxResultBytes {
			return nil, ErrTooLarge
		}
		res.Rows = append(res.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return res, nil
}

var oraCodeRe = regexp.MustCompile(`ORA-\d{5}`)

func oraError(err error) error {
	msg := err.Error()
	switch code := oraCodeRe.FindString(msg); code {
	case "":
		return err // not reported by the database: a network or driver problem
	case "ORA-02393", "ORA-01013": // CPU limit per call exceeded, call cancelled
		return ErrTimeout
	case "ORA-03113", "ORA-03114", "ORA-03135", "ORA-12541", "ORA-12514":
		return err
	}
	return &QueryError{Msg: msg}
}
