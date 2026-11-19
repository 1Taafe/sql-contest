package sandbox

import (
	"regexp"
	"strings"
)

const maxQueryLen = 20000

// ValidationError is a problem with the query text found before it reaches a DBMS.
// Code is a stable identifier translated on the client.
type ValidationError struct{ Code string }

func (e *ValidationError) Error() string { return e.Code }

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9') || c == '$' || c == '#'
}

// skipToken returns the index just after the string literal, quoted identifier
// or comment starting at s[i], or i if nothing of the kind starts there.
func skipToken(s string, i int, pg bool) int {
	n := len(s)
	switch c := s[i]; {
	case c == '\'':
		i++
		for i < n {
			if s[i] == '\'' {
				if i+1 < n && s[i+1] == '\'' {
					i += 2
					continue
				}
				break
			}
			i++
		}
		return min(i+1, n)
	case c == '"':
		i++
		for i < n && s[i] != '"' {
			i++
		}
		return min(i+1, n)
	case c == '-' && i+1 < n && s[i+1] == '-':
		for i < n && s[i] != '\n' {
			i++
		}
		return i
	case c == '/' && i+1 < n && s[i+1] == '*':
		j := strings.Index(s[i+2:], "*/")
		if j < 0 {
			return n
		}
		return i + j + 4
	case pg && c == '$':
		j := i + 1
		for j < n && isIdentChar(s[j]) && s[j] != '$' {
			j++
		}
		if j < n && s[j] == '$' {
			tag := s[i : j+1]
			k := strings.Index(s[j+1:], tag)
			if k < 0 {
				return n
			}
			return j + 1 + k + len(tag)
		}
	}
	return i
}

// nextSemi returns the index of the first semicolon that is outside of string
// literals, quoted identifiers and comments, or -1.
func nextSemi(s string, pg bool) int {
	for i := 0; i < len(s); {
		if j := skipToken(s, i, pg); j > i {
			i = j
			continue
		}
		switch c := s[i]; {
		case c == ';':
			return i
		case isIdentStart(c):
			for i < len(s) && isIdentChar(s[i]) {
				i++
			}
		default:
			i++
		}
	}
	return -1
}

// skipLeading drops leading whitespace and comments.
func skipLeading(s string) string {
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		if strings.HasPrefix(s, "--") || strings.HasPrefix(s, "/*") {
			s = s[skipToken(s, 0, false):]
			continue
		}
		return s
	}
}

var firstWordsRe = regexp.MustCompile(`^([A-Za-z]+)(?:\s+([A-Za-z]+))?`)

// ValidateSelect checks that the text is a single SELECT statement and returns
// it without a trailing semicolon. It is a courtesy check giving clear errors:
// the real protection is the read-only DBMS account the query runs under.
func ValidateSelect(query string, pg bool) (string, error) {
	if len(query) > maxQueryLen {
		return "", &ValidationError{"query_too_long"}
	}
	body := skipLeading(query)
	for strings.HasPrefix(body, "(") {
		body = skipLeading(body[1:])
	}
	if body == "" {
		return "", &ValidationError{"empty_query"}
	}
	m := firstWordsRe.FindStringSubmatch(body)
	if m == nil {
		return "", &ValidationError{"only_select"}
	}
	switch strings.ToUpper(m[1]) {
	case "SELECT":
	case "WITH":
		// Oracle allows PL/SQL declarations inside WITH.
		if w := strings.ToUpper(m[2]); w == "FUNCTION" || w == "PROCEDURE" {
			return "", &ValidationError{"only_select"}
		}
	default:
		return "", &ValidationError{"only_select"}
	}
	if i := nextSemi(query, pg); i >= 0 {
		// Only semicolons and comments may follow the statement.
		for rest := query[i:]; ; {
			rest = skipLeading(strings.TrimLeft(rest, "; \t\r\n"))
			if rest == "" {
				break
			}
			if rest[0] != ';' {
				return "", &ValidationError{"multiple_statements"}
			}
		}
		query = query[:i]
	}
	return strings.TrimSpace(query), nil
}

var (
	plsqlRe   = regexp.MustCompile(`(?is)^(declare|begin|with\s+(function|procedure)|create\s+(or\s+replace\s+)?((non)?editionable\s+)?(function|procedure|trigger|package|type))\b`)
	withFnRe  = regexp.MustCompile(`(?is)^with\s+(function|procedure)\b`)
	sqlplusRe = regexp.MustCompile(`(?i)^(set\s+(define|echo|feedback|serveroutput|termout|verify|sqlblanklines|heading|pagesize|linesize|timing|scan)|prompt|rem|spool|exit|quit|whenever)\b`)
	execRe    = regexp.MustCompile(`(?i)^exec(ute)?\s+(.+?)[;\s]*$`)
	slashRe   = regexp.MustCompile(`(?m)^[ \t]*/[ \t]*\r?$`)
)

// SplitOracleScript splits a SQL*Plus style script into statements: plain SQL
// ends with a semicolon, PL/SQL blocks end with a line containing only "/".
// The SQL*Plus command EXEC[UTE] call(...) becomes the PL/SQL block it stands for.
func SplitOracleScript(script string) []string {
	var out []string
	rest := script
	for {
		rest = skipLeading(rest)
		if rest == "" {
			return out
		}
		line := rest
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			line = rest[:i]
		}
		if t := strings.TrimSpace(line); t == "/" || sqlplusRe.MatchString(t) {
			rest = rest[len(line):]
			continue
		}
		if m := execRe.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			out = append(out, "BEGIN "+m[2]+"; END;")
			rest = rest[len(line):]
			continue
		}
		var stmt string
		if plsqlRe.MatchString(rest) {
			if loc := slashRe.FindStringIndex(rest); loc != nil {
				stmt, rest = rest[:loc[0]], rest[loc[1]:]
			} else {
				stmt, rest = rest, ""
			}
			if withFnRe.MatchString(stmt) {
				// A query with PL/SQL declarations: the query itself takes no semicolon.
				stmt = strings.TrimRight(strings.TrimSpace(stmt), "; \t\r\n")
			}
		} else if i := nextSemi(rest, false); i >= 0 {
			stmt, rest = rest[:i], rest[i+1:]
		} else {
			stmt, rest = rest, ""
		}
		if stmt = strings.TrimSpace(stmt); stmt != "" {
			out = append(out, stmt)
		}
	}
}
