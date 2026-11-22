// Package source defines what a data source looks like to the rest of the
// program. It knows nothing about the UI; adapters (memory, typesense, ...)
// implement Source and the app feeds what they return to the table widget.
package source

import "context"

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
