package sandbox

import (
	"math/big"
	"sort"
	"strconv"
	"strings"
)

// Column kinds drive how values are normalised before comparison.
const (
	KindText = "text"
	KindNum  = "num"
	KindTime = "time"
	KindBool = "bool"
)

type Column struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// Result is a query result set; a nil cell is SQL NULL.
type Result struct {
	Columns   []Column    `json:"columns"`
	Rows      [][]*string `json:"rows"`
	RowCount  int         `json:"rowCount"`
	Truncated bool        `json:"truncated,omitempty"`
}

// Head returns a copy limited to the first n rows (for storing and displaying).
func (r *Result) Head(n int) *Result {
	if r == nil || len(r.Rows) <= n {
		return r
	}
	c := *r
	c.Rows = r.Rows[:n]
	return &c
}

// canonNumber brings a decimal number to a form independent of the DBMS:
// rounded to 6 fractional digits, without trailing zeros.
func canonNumber(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 80 {
		return s
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		if exp, err := strconv.Atoi(s[i+1:]); err != nil || exp > 300 || exp < -300 {
			return s
		}
	}
	if strings.Contains(s, "/") {
		return s
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return s
	}
	out := r.FloatString(6)
	out = strings.TrimRight(strings.TrimRight(out, "0"), ".")
	if out == "-0" || out == "" {
		return "0"
	}
	return out
}

func canonTime(s string) string {
	if i := strings.IndexByte(s, '.'); i >= 0 && strings.Trim(s[i+1:], "0") == "" {
		s = s[:i]
	}
	return strings.TrimSuffix(s, " 00:00:00")
}

func canonCell(v *string, kind string) string {
	if v == nil {
		return "\x00"
	}
	switch kind {
	case KindNum:
		return canonNumber(*v)
	case KindTime:
		return canonTime(*v)
	}
	return strings.TrimRight(*v, " ")
}

func canonRows(r *Result) []string {
	out := make([]string, len(r.Rows))
	var sb strings.Builder
	for i, row := range r.Rows {
		sb.Reset()
		for j, cell := range row {
			if j > 0 {
				sb.WriteByte('\x01')
			}
			sb.WriteString(canonCell(cell, r.Columns[j].Kind))
		}
		out[i] = sb.String()
	}
	return out
}

// Compare reports whether got matches expected. Column names are ignored,
// the number and order of columns are not. The reason is meant for staff only.
func Compare(expected, got *Result, orderMatters bool) (bool, string) {
	if got.Truncated {
		return false, "too_many_rows"
	}
	if len(expected.Columns) != len(got.Columns) {
		return false, "columns_mismatch"
	}
	if len(expected.Rows) != len(got.Rows) {
		return false, "row_count_mismatch"
	}
	a, b := canonRows(expected), canonRows(got)
	if !orderMatters {
		sort.Strings(a)
		sort.Strings(b)
	}
	for i := range a {
		if a[i] != b[i] {
			if orderMatters {
				sort.Strings(a)
				sort.Strings(b)
				same := true
				for j := range a {
					if a[j] != b[j] {
						same = false
						break
					}
				}
				if same {
					return false, "order_mismatch"
				}
			}
			return false, "rows_mismatch"
		}
	}
	return true, ""
}
