package memory

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/yuuzanameu/tql/internal/source"
)

// numericColumns decides which columns sort by number. A column does when the
// schema says so (KindNumber), or when it is text in which every non-empty
// value parses as a number: a CSV id column then sorts 2 before 10 without the
// file having to declare types. This affects sorting only, never display.
func numericColumns(schema source.Schema, rows [][]source.Value) []bool {
	out := make([]bool, len(schema.Columns))
	for j, c := range schema.Columns {
		if c.Kind == source.KindNumber {
			out[j] = true
			continue
		}
		seen := false
		out[j] = true
		for _, r := range rows {
			if r[j].Null || strings.TrimSpace(r[j].Text) == "" {
				continue
			}
			if _, ok := parseNumber(r[j].Text); !ok {
				out[j] = false
				break
			}
			seen = true
		}
		out[j] = out[j] && seen
	}
	return out
}

func parseNumber(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// sortCol is one sort key prepared for comparison.
type sortCol struct {
	desc bool
	null []bool    // sorts last whatever the direction
	num  []float64 // set for numeric columns
	low  []string  // lower-cased text, for case-insensitive order
	raw  []string  // original text, to break ties between "a" and "A"
}

func (c sortCol) cmp(a, b int) int {
	if c.num != nil {
		switch {
		case c.num[a] < c.num[b]:
			return -1
		case c.num[a] > c.num[b]:
			return 1
		}
		return 0
	}
	if r := strings.Compare(c.low[a], c.low[b]); r != 0 {
		return r
	}
	return strings.Compare(c.raw[a], c.raw[b])
}

// ordered returns the rows in the requested order. NULLs (and empty cells in
// numeric columns) come last in either direction; the sort is stable, so rows
// that tie keep their original relative order.
func (s *Source) ordered(keys []source.SortKey) ([][]source.Value, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(keys) == 0 {
		return s.rows, nil
	}
	if len(keys) > MaxSortKeys {
		return nil, fmt.Errorf("memory source: at most %d sort columns", MaxSortKeys)
	}
	id := make([]string, len(keys))
	cols := make([]int, len(keys))
	for i, k := range keys {
		j := s.columnIndex(k.Column)
		if j < 0 {
			return nil, fmt.Errorf("memory source: unknown sort column %q", k.Column)
		}
		for _, prev := range cols[:i] {
			if prev == j {
				return nil, fmt.Errorf("memory source: column %q sorted twice", k.Column)
			}
		}
		cols[i] = j
		id[i] = fmt.Sprintf("%d:%t", j, k.Desc)
	}
	key := strings.Join(id, ",")
	if key == s.sortKey && s.sorted != nil {
		return s.sorted, nil
	}

	n := len(s.rows)
	prepared := make([]sortCol, len(keys))
	for i, k := range keys {
		j := cols[i]
		sc := sortCol{desc: k.Desc, null: make([]bool, n)}
		if s.numeric[j] {
			sc.num = make([]float64, n)
		} else {
			sc.low, sc.raw = make([]string, n), make([]string, n)
		}
		for r, row := range s.rows {
			v := row[j]
			if sc.num != nil {
				f, ok := parseNumber(v.Text)
				sc.null[r] = v.Null || !ok
				sc.num[r] = f
			} else {
				sc.null[r] = v.Null
				sc.raw[r], sc.low[r] = v.Text, strings.ToLower(v.Text)
			}
		}
		prepared[i] = sc
	}

	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(x, y int) bool {
		a, b := order[x], order[y]
		for _, c := range prepared {
			if c.null[a] != c.null[b] {
				return c.null[b] // the one that is not NULL comes first
			}
			if c.null[a] {
				continue
			}
			if r := c.cmp(a, b); r != 0 {
				if c.desc {
					return r > 0
				}
				return r < 0
			}
		}
		return false
	})

	out := make([][]source.Value, n)
	for i, r := range order {
		out[i] = s.rows[r]
	}
	s.sortKey, s.sorted = key, out
	return out, nil
}

func (s *Source) columnIndex(name string) int {
	for i, c := range s.schema.Columns {
		if c.Name == name {
			return i
		}
	}
	return -1
}
