package table

import tea "charm.land/bubbletea/v2"

// Cell is one displayed value.
type Cell struct {
	Text string
	Null bool // NULL styling arrives with the header work; until then it renders empty
}

// Data is how the widget reads rows. The widget never owns the dataset: it
// asks for the rows it is about to draw, so the data can be huge, remote and
// loaded lazily.
type Data interface {
	// Len returns the number of rows. exact is false when the figure is an
	// estimate or a cap.
	Len() (n int, exact bool)
	// Row returns row i. loaded is false while the row has not arrived yet; the
	// widget then draws a placeholder.
	Row(i int) (cells []Cell, loaded bool)
	// Want tells the data that rows [lo, hi) are about to be visible. It may
	// return a command that fetches them. It must be cheap and idempotent: the
	// widget's host calls it (via Prefetch) after every message.
	Want(lo, hi int) tea.Cmd
}

// StaticData is Data over rows that are already in memory.
type StaticData struct{ rows [][]Cell }

// NewStaticData wraps plain string rows.
func NewStaticData(rows [][]string) *StaticData {
	d := &StaticData{rows: make([][]Cell, len(rows))}
	for i, r := range rows {
		d.rows[i] = make([]Cell, len(r))
		for j, v := range r {
			d.rows[i][j] = Cell{Text: v}
		}
	}
	return d
}

func (d *StaticData) Len() (int, bool) { return len(d.rows), true }

func (d *StaticData) Row(i int) ([]Cell, bool) {
	if i < 0 || i >= len(d.rows) {
		return nil, false
	}
	return d.rows[i], true
}

func (*StaticData) Want(int, int) tea.Cmd { return nil }

// Matcher is optionally implemented by a Data that is showing the result of a
// text search: the table marks the cells whose text it says match.
type Matcher interface{ Matches(text string) bool }

// Numbered is optionally implemented by a Data whose first row is not row 1,
// such as one page of a larger result. The line-number gutter then shows
// global numbers (page 2 of 100-row pages starts at 101).
type Numbered interface{ RowBase() int }

// Slice shows rows [start, start+count) of another Data as if they were the
// whole table. It is how pagination is built: the table scrolls within a
// page, and changing page just moves the slice.
type Slice struct {
	d            Data
	start, count int
}

var (
	_ Data     = (*Slice)(nil)
	_ Numbered = (*Slice)(nil)
)

// NewSlice shows the first count rows of d.
func NewSlice(d Data, count int) *Slice { return &Slice{d: d, count: count} }

// SetRange moves the slice. It does not touch the table; call Model.ToTop
// after changing page.
func (s *Slice) SetRange(start, count int) { s.start, s.count = max(start, 0), max(count, 0) }

func (s *Slice) RowBase() int { return s.start }

func (s *Slice) Len() (int, bool) {
	n, exact := s.d.Len()
	avail := max(n-s.start, 0)
	return min(avail, s.count), exact || avail >= s.count
}

func (s *Slice) Row(i int) ([]Cell, bool) {
	if n, _ := s.Len(); i < 0 || i >= n {
		return nil, false
	}
	return s.d.Row(s.start + i)
}

func (s *Slice) Want(lo, hi int) tea.Cmd {
	return s.d.Want(s.start+max(lo, 0), s.start+min(hi, s.count))
}
