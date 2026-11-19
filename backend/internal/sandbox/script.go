package sandbox

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"strings"
)

// Scripts are what participants send in control works: any statements, not
// only SELECT. A script never runs in the shared schema. Every DBMS keeps a few
// copies of each schema ("copy slots"); a script takes a free copy, runs there
// and leaves it exactly as it was: PostgreSQL rolls the transaction back,
// Oracle (whose DDL commits at once) rebuilds the copy after the run.

const (
	maxScriptLen        = 100_000
	maxScriptStatements = 100
	// OutputRows is how many rows of each statement's result are kept for display.
	OutputRows       = 100
	maxOutputBytes   = 1 << 20 // all displayed rows of one run together
	maxMessages      = 200     // RAISE NOTICE / DBMS_OUTPUT lines of one run
	maxMessageLen    = 2000
	maxStatementText = 1000
)

// Template is the deployed script of a schema in one DBMS: the source the
// copies are built from. Hash is the MD5 of the script; a copy built from a
// different script is rebuilt before use.
type Template struct {
	SchemaID int64
	Hash     string
	Load     func(ctx context.Context) (string, error)
}

func scriptHash(script string) string {
	sum := md5.Sum([]byte(script))
	return hex.EncodeToString(sum[:])
}

// Output is the outcome of one statement of a script.
type Output struct {
	SQL        string   `json:"sql"`                // the statement, possibly shortened
	Tag        string   `json:"tag,omitempty"`      // "UPDATE 3", "CREATE FUNCTION", …
	Result     *Result  `json:"result,omitempty"`   // rows, for statements returning them
	Messages   []string `json:"messages,omitempty"` // RAISE NOTICE, DBMS_OUTPUT
	DurationMs int64    `json:"durationMs"`
}

// ScriptRun is what a script did on a clean copy of the schema.
type ScriptRun struct {
	// Outputs of the script statements; when Err is set and InCheck is not,
	// the last one is the statement that failed.
	Outputs []Output
	// Results of the check statements returning rows, up to MaxRows rows each.
	Check []*Result
	// Err is the first failure of a statement: *QueryError, *ValidationError,
	// ErrTimeout or ErrTooLarge. Execution stops there.
	Err        error
	FailedAt   int  // index of the failed statement in the script or in the check
	InCheck    bool // the failure happened in the check statements
	DurationMs int64
}

// CompareAll compares the results of two check runs result by result.
func CompareAll(expected, got []*Result, orderMatters bool) (bool, string) {
	if len(expected) != len(got) {
		return false, "check_count_mismatch"
	}
	for i := range expected {
		if ok, reason := Compare(expected[i], got[i], orderMatters); !ok {
			return false, reason
		}
	}
	return true, ""
}

// --- splitting scripts into statements ---

func pgSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

// pgSkip is skipToken for PostgreSQL with block comments nested the way the
// server nests them and E'...' strings with backslash escapes.
func pgSkip(s string, i int) int {
	n := len(s)
	switch c := s[i]; {
	case c == '/' && i+1 < n && s[i+1] == '*':
		depth := 0
		for i < n {
			switch {
			case s[i] == '/' && i+1 < n && s[i+1] == '*':
				depth++
				i += 2
			case s[i] == '*' && i+1 < n && s[i+1] == '/':
				depth--
				i += 2
				if depth == 0 {
					return i
				}
			default:
				i++
			}
		}
		return n
	case (c == 'E' || c == 'e') && i+1 < n && s[i+1] == '\'':
		for i += 2; i < n; i++ {
			switch s[i] {
			case '\\':
				i++
			case '\'':
				if i+1 < n && s[i+1] == '\'' {
					i++
					continue
				}
				return i + 1
			}
		}
		return n
	}
	return skipToken(s, i, true)
}

// pgLeading drops leading whitespace and comments the way the PostgreSQL lexer does.
func pgLeading(s string) string {
	for {
		i := 0
		for i < len(s) && pgSpace(s[i]) {
			i++
		}
		s = s[i:]
		if strings.HasPrefix(s, "--") || strings.HasPrefix(s, "/*") {
			s = s[pgSkip(s, 0):]
			continue
		}
		return s
	}
}

// leadingWords returns the first n words of a statement in upper case.
func leadingWords(s string, n int, leading func(string) string) []string {
	var out []string
	for len(out) < n {
		s = leading(s)
		j := 0
		for j < len(s) && (isIdentStart(s[j]) || (j > 0 && isIdentChar(s[j]))) {
			j++
		}
		if j == 0 {
			break
		}
		out = append(out, strings.ToUpper(s[:j]))
		s = s[j:]
	}
	return out
}

// isPgRoutine reports whether the statement starts with CREATE [OR REPLACE]
// FUNCTION|PROCEDURE, given its first words in lower case.
func isPgRoutine(w []string) bool {
	at := func(i int) string {
		if i < len(w) {
			return w[i]
		}
		return ""
	}
	routine := func(s string) bool { return s == "function" || s == "procedure" }
	return at(0) == "create" && (routine(at(1)) || (at(1) == "or" && at(2) == "replace" && routine(at(3))))
}

// splitPostgres splits a script at semicolons outside of literals, comments,
// dollar-quoted bodies and parentheses. Like psql, it keeps the bodies of
// SQL-standard routines (BEGIN ATOMIC ... END) whole.
func splitPostgres(script string) []string {
	var out []string
	n := len(script)
	start, paren, depth := 0, 0, 0
	var words []string
	flush := func(end int) {
		if stmt := strings.TrimSpace(script[start:end]); pgLeading(stmt) != "" {
			out = append(out, stmt)
		}
		start, paren, depth, words = end+1, 0, 0, words[:0]
	}
	for i := 0; i < n; {
		if j := pgSkip(script, i); j > i {
			i = j
			continue
		}
		switch c := script[i]; {
		case c == ';' && paren == 0 && depth == 0:
			flush(i)
			i++
		case c == '(':
			paren++
			i++
		case c == ')':
			paren = max(paren-1, 0)
			i++
		case isIdentStart(c):
			j := i
			for j < n && isIdentChar(script[j]) {
				j++
			}
			w := strings.ToLower(script[i:j])
			if len(words) < 4 {
				words = append(words, w)
			}
			if paren == 0 && isPgRoutine(words) {
				switch w {
				case "begin":
					depth++
				case "case":
					if depth > 0 {
						depth++
					}
				case "end":
					depth = max(depth-1, 0)
				}
			}
			i = j
		default:
			i++
		}
	}
	flush(n)
	return out
}

var pgTxWords = map[string]bool{
	"BEGIN": true, "START": true, "COMMIT": true, "END": true, "ROLLBACK": true, "ABORT": true, "SAVEPOINT": true, "RELEASE": true,
}

// pgForbidden returns why a PostgreSQL statement may not run in a script.
// Scripts run in a transaction that must be rolled back, so a statement that
// ends or splits it is refused. This check is exact rather than a courtesy:
// the extended protocol runs a single statement, and in PostgreSQL only these
// statements, by their first keyword, control transactions (procedures and
// DO blocks cannot commit inside a transaction block).
func pgForbidden(stmt string) string {
	w := leadingWords(stmt, 2, pgLeading)
	switch {
	case len(w) == 0:
		return ""
	case pgTxWords[w[0]], w[0] == "PREPARE" && len(w) > 1 && w[1] == "TRANSACTION":
		return "transaction_control"
	case w[0] == "COPY":
		return "copy_not_supported"
	}
	return ""
}

// SplitScript splits a script into statements and checks its size. An empty
// script is an error unless allowEmpty is set.
func SplitScript(script, dbms string, allowEmpty bool) ([]string, error) {
	if len(script) > maxScriptLen {
		return nil, &ValidationError{"query_too_long"}
	}
	var stmts []string
	if dbms == Oracle {
		stmts = SplitOracleScript(script)
	} else {
		stmts = splitPostgres(script)
	}
	switch {
	case len(stmts) == 0 && !allowEmpty:
		return nil, &ValidationError{"empty_query"}
	case len(stmts) > maxScriptStatements:
		return nil, &ValidationError{"too_many_statements"}
	}
	return stmts, nil
}

// statementText is the statement as shown with its outcome.
func statementText(stmt string, leading func(string) string) string {
	s := strings.TrimSpace(leading(stmt))
	if len(s) > maxStatementText {
		cut := maxStatementText
		for cut > 0 && s[cut]&0xC0 == 0x80 { // do not split a UTF-8 character
			cut--
		}
		s = s[:cut] + "…"
	}
	return s
}

// outputBudget limits what one run keeps for display.
type outputBudget struct {
	bytes    int
	messages int
}

func (b *outputBudget) message(list []string, msg string) []string {
	if b.messages >= maxMessages {
		return list
	}
	b.messages++
	if len(msg) > maxMessageLen {
		msg = msg[:maxMessageLen] + "…"
	}
	return append(list, msg)
}

// randomSecret makes a password for the accounts running scripts. It stays
// within 30 characters: go-ora cannot log on with a longer one.
func randomSecret() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "S" + hex.EncodeToString(b)
}
