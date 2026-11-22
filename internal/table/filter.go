package table

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Filter shows only the rows of another Data that contain a piece of text in any
// cell, ignoring case. It works on rows that are already in memory, nothing more:
// rows that have not loaded are not matched (and appear once they do), so over a
// paginated source it filters the page in view, and over a local file all of it.
// With no query it is transparent.
type Filter struct {
	d       Data
	version func() int // changes when d's rows do; nil means they never change
	q       string     // lower-cased

	idx   []int // matching rows of d, in order
	built bool
	seen  int
}

var (
	_ Data     = (*Filter)(nil)
	_ Numbered = (*Filter)(nil)
)

// NewFilter wraps d. version, if given, says when d's rows have changed, which is
// when a standing filter has to be worked out again.
func NewFilter(d Data, version func() int) *Filter { return &Filter{d: d, version: version} }

// SetQuery sets the text to look for ("" shows every row).
func (f *Filter) SetQuery(q string) {
	f.q = strings.ToLower(q)
	f.built = false
}

// Matches reports whether a cell's text contains the query: the cells that made
// their row appear. The table uses it to mark them.
func (f *Filter) Matches(text string) bool {
	return f.q != "" && strings.Contains(strings.ToLower(text), f.q)
}

// MatchCol is the first column of filtered row i that matches, so the cursor can
// be put where the match is (ok false when there is none, or the row is not there).
func (f *Filter) MatchCol(i int) (col int, ok bool) {
	cells, loaded := f.Row(i)
	if !loaded {
		return 0, false
	}
	for c, cell := range cells {
		if !cell.Null && f.Matches(cell.Text) {
			return c, true
		}
	}
	return 0, false
}

// Active reports whether a filter is in force.
func (f *Filter) Active() bool { return f.q != "" }

// Total is the number of rows before filtering.
func (f *Filter) Total() int { n, _ := f.d.Len(); return n }

// Source maps row i of the filtered view to its row in the wrapped data.
func (f *Filter) Source(i int) (int, bool) {
	if !f.Active() {
		return i, i >= 0
	}
	f.ensure()
	if i < 0 || i >= len(f.idx) {
		return 0, false
	}
	return f.idx[i], true
}

func (f *Filter) ensure() {
	v := 0
	if f.version != nil {
		v = f.version()
	}
	n := f.Total()
	if f.built && f.seen == v && len(f.idx) <= n {
		return
	}
	f.idx = f.idx[:0]
	for i := 0; i < n; i++ {
		cells, ok := f.d.Row(i)
		if !ok {
			continue
		}
		for _, c := range cells {
			if !c.Null && strings.Contains(strings.ToLower(c.Text), f.q) {
				f.idx = append(f.idx, i)
				break
			}
		}
	}
	f.built, f.seen = true, v
}

func (f *Filter) Len() (int, bool) {
	if !f.Active() {
		return f.d.Len()
	}
	f.ensure()
	return len(f.idx), true
}

func (f *Filter) Row(i int) ([]Cell, bool) {
	src, ok := f.Source(i)
	if !ok {
		return nil, false
	}
	return f.d.Row(src)
}

// Want passes the wish through; rows that are not loaded are the wrapped data's
// business. While filtering, the wrapped data's own rows are what matter: all of
// the current page, which the host keeps wanted.
func (f *Filter) Want(lo, hi int) tea.Cmd {
	if !f.Active() {
		return f.d.Want(lo, hi)
	}
	n := f.Total()
	return f.d.Want(0, n)
}

// RowBase is the wrapped data's while unfiltered; a filtered view numbers its
// rows from 1.
func (f *Filter) RowBase() int {
	if f.Active() {
		return 0
	}
	if n, ok := f.d.(Numbered); ok {
		return n.RowBase()
	}
	return 0
}
