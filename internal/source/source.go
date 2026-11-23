// Package source defines what a data source looks like to the rest of the
// program. It knows nothing about the UI; adapters (memory, typesense, ...)
// implement Source and the app feeds what they return to the table widget.
package source

import (
	"context"
	"time"
)

// Kind hints how values of a column should be displayed (alignment,
// formatting). KindUnknown is always valid: type information is optional.
type Kind int

const (
	KindUnknown Kind = iota
	KindText
	KindNumber
	KindBool
	KindTime
	KindJSON // arrays and objects, shown as compact JSON
	KindGeo
)

// Flags describe optional properties of a column.
type Flags uint

const (
	PrimaryKey Flags = 1 << iota
	Reference        // foreign key (Typesense `reference`, SQL FK)
	Nullable
	Sortable // the source can order by this column
	Facet
	Unindexed
)

// Column describes one column. Only Name is required.
type Column struct {
	Name  string
	Label string // native type label for headers ("uuid", "string[]"); "" = none
	Kind  Kind
	Flags Flags
	Ref   string // "authors.id" when Flags&Reference != 0
	Width int    // optional display width hint
}

// Schema lists the columns of a source.
type Schema struct {
	Columns []Column
	KeyCol  int // index of the column identifying a row, or -1 if none
}

// Value is one cell.
type Value struct {
	Text string // one-line display text
	Null bool   // true for NULL / missing; Text is then ignored
	Raw  any    // optional original value (nested JSON, ...) for inspection
}

// SortKey orders by one column.
type SortKey struct {
	Column string
	Desc   bool
}

// Query describes which rows to fetch.
type Query struct {
	Sort   []SortKey
	Offset int
	Limit  int // <= 0 means "as many as the source will give" (see Caps.MaxLimit)
}

// Total is the number of rows matching a query.
type Total struct {
	N     int
	Exact bool // false when N is approximate or capped
	Known bool // false when the source cannot say
}

// Page is a contiguous run of rows starting at Offset.
type Page struct {
	Rows   [][]Value
	Offset int
	Total  Total
}

// Caps tells the UI what a source can do, so it never offers what would fail.
type Caps struct {
	MaxSortKeys int // 0: cannot sort, no sort arrows are shown
	MaxLimit    int // largest page served; 0 = unbounded
	// Local means fetching is cheap and in-process (data already in memory), so
	// clients may load everything at once instead of paging.
	Local bool
}

// Source is a read-only, queryable table-shaped data source. Keep it small:
// extra abilities (filtering, editing, ...) are optional interfaces checked by
// type assertion, not more methods here.
type Source interface {
	Schema(ctx context.Context) (Schema, error)
	Fetch(ctx context.Context, q Query) (Page, error)
	Caps() Caps
}

// Section is one table of facts about an object's structure: its columns, later its
// indexes, relations or triggers. A source decides the headings and the rows, so a
// SQL table and a Typesense collection each say what is true of them; the UI only
// draws them.
type Section struct {
	Name    string // the sub-tab: "Columns"
	Columns []string
	Rows    [][]Value
}

// Structure is everything a source can say about the shape of one object.
type Structure struct{ Sections []Section }

// Describer is an optional ability: a source that can describe itself better than
// its Schema does (defaults, comments, indexes, ...) implements it.
type Describer interface {
	Describe(ctx context.Context) (Structure, error)
}

// Describe returns src's structure: its own if it is a Describer, else a Columns
// section made from its Schema (name, type, nullable, primary key).
func Describe(ctx context.Context, src Source) (Structure, error) {
	if d, ok := src.(Describer); ok {
		return d.Describe(ctx)
	}
	sch, err := src.Schema(ctx)
	if err != nil {
		return Structure{}, err
	}
	return Structure{Sections: []Section{ColumnsFromSchema(sch)}}, nil
}

// Mark is how a yes is drawn in a structure table; a no is empty.
func Mark(yes bool) Value {
	if yes {
		return Value{Text: "✓"}
	}
	return Value{}
}

// ColumnsFromSchema is the generic Columns section.
func ColumnsFromSchema(sch Schema) Section {
	s := Section{Name: "Columns", Columns: []string{"Name", "Type", "Nullable", "Primary"}}
	for _, c := range sch.Columns {
		typ := c.Label
		if typ == "" {
			typ = kindNames[c.Kind]
		}
		s.Rows = append(s.Rows, []Value{
			{Text: c.Name}, {Text: typ}, Mark(c.Flags&Nullable != 0), Mark(c.Flags&PrimaryKey != 0),
		})
	}
	return s
}

var kindNames = map[Kind]string{
	KindUnknown: "", KindText: "text", KindNumber: "number", KindBool: "boolean",
	KindTime: "time", KindJSON: "json", KindGeo: "geo",
}

// QueryResult is what running a text query gives: the last result that had columns
// (with its rows, up to a cap), or just the command's tag ("DROP TABLE", "UPDATE 3")
// when nothing came back.
type QueryResult struct {
	Columns   []Column
	Rows      [][]Value
	Tag       string
	Truncated bool          // more rows came back than were kept
	Elapsed   time.Duration // how long the server took, as seen from here
}

// HasRows reports whether the query produced a table to show.
func (r QueryResult) HasRows() bool { return len(r.Columns) > 0 }
