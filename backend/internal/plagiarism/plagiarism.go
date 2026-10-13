// Package plagiarism estimates how similar two SQL queries are.
//
// A query is split into tokens, ignoring case, whitespace and comments and
// replacing literals with placeholders. Two measures are computed on token
// trigrams (Jaccard index):
//   - text: identifiers are kept, so it catches copies with changed formatting;
//   - structure: identifiers are replaced with a placeholder too, so it also
//     catches copies with renamed aliases.
package plagiarism

import (
	"hash/fnv"
	"sort"
	"strings"
)

var keywords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`select from where group by having order asc desc limit offset fetch first next rows row only
		join inner left right full outer cross natural on using union all intersect except minus distinct as and or not in exists
		between like ilike is null case when then else end with recursive over partition window rollup cube grouping sets
		count sum avg min max coalesce nvl nullif cast extract substr substring upper lower trim round trunc
		row_number rank dense_rank lag lead any some true false interval date timestamp lateral filter within listagg string_agg
		to_char to_date decode rownum dual connect start prior level nulls last ties`) {
		m[w] = true
	}
	return m
}()

func isWordStart(c byte) bool { return c == '_' || (c|0x20 >= 'a' && c|0x20 <= 'z') || c >= 0x80 }
func isDigit(c byte) bool     { return c >= '0' && c <= '9' }

// tokens returns the token stream with identifiers kept and replaced.
func tokens(q string) (text, structure []string) {
	q = strings.ToLower(q)
	n := len(q)
	add := func(t, s string) {
		text = append(text, t)
		structure = append(structure, s)
	}
	for i := 0; i < n; {
		c := q[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ';':
			i++
		case c == '-' && i+1 < n && q[i+1] == '-':
			for i < n && q[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < n && q[i+1] == '*':
			j := strings.Index(q[i+2:], "*/")
			if j < 0 {
				i = n
			} else {
				i += j + 4
			}
		case c == '\'':
			i++
			for i < n {
				if q[i] == '\'' {
					if i+1 < n && q[i+1] == '\'' {
						i += 2
						continue
					}
					break
				}
				i++
			}
			i++
			add("'s'", "'s'")
		case c == '"':
			j := i + 1
			for j < n && q[j] != '"' {
				j++
			}
			add(q[i+1:min(j, n)], "id")
			i = j + 1
		case isDigit(c):
			for i < n && (isDigit(q[i]) || q[i] == '.') {
				i++
			}
			add("0", "0")
		case isWordStart(c):
			j := i
			for j < n && (isWordStart(q[j]) || isDigit(q[j]) || q[j] == '$' || q[j] == '#') {
				j++
			}
			w := q[i:j]
			i = j
			if keywords[w] {
				add(w, w)
			} else {
				add(w, "id")
			}
		default:
			add(string(c), string(c))
			i++
		}
	}
	return text, structure
}

func shingles(toks []string) []uint64 {
	const k = 3
	if len(toks) == 0 {
		return nil
	}
	set := map[uint64]struct{}{}
	for i := 0; i+k <= len(toks) || i == 0; i++ {
		h := fnv.New64a()
		for _, t := range toks[i:min(i+k, len(toks))] {
			h.Write([]byte(t))
			h.Write([]byte{0})
		}
		set[h.Sum64()] = struct{}{}
	}
	out := make([]uint64, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Slice(out, func(a, b int) bool { return out[a] < out[b] })
	return out
}

func jaccard(a, b []uint64) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] == b[j]:
			inter++
			i++
			j++
		case a[i] < b[j]:
			i++
		default:
			j++
		}
	}
	return float64(inter) / float64(len(a)+len(b)-inter)
}

// Fingerprint is the precomputed form of a query used for comparisons.
type Fingerprint struct {
	Normalized string // tokens joined with spaces
	Tokens     int
	text, str  []uint64
}

func New(query string) Fingerprint {
	t, s := tokens(query)
	return Fingerprint{Normalized: strings.Join(t, " "), Tokens: len(t), text: shingles(t), str: shingles(s)}
}

// Compare returns the text and structure similarity in [0, 1].
func Compare(a, b Fingerprint) (text, structure float64) {
	if a.Normalized == b.Normalized && a.Tokens > 0 {
		return 1, 1
	}
	return jaccard(a.text, b.text), jaccard(a.str, b.str)
}
