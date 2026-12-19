package typesense

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/yuuzanameu/tql/internal/source"
)

const (
	// MaxLimit is the most documents Typesense serves in one search.
	MaxLimit = 250
	// MaxSortKeys is how many fields it can sort by at once.
	MaxSortKeys = 3

	// sampleSize is how many documents are looked at to find columns the schema does
	// not list (a key that cannot read it, or fields named by pattern): one full
	// page. A field that is optional and absent from all of them is missed.
	sampleSize = MaxLimit
)

// Source browses one collection, read-only.
type Source struct {
	c    *Client
	name string

	mu  sync.Mutex
	sch *shape // cached once it has been read; a failed read is not remembered
}

var _ source.Source = (*Source)(nil)

// NewSource returns a source over the named collection.
func NewSource(c *Client, collection string) *Source { return &Source{c: c, name: collection} }

// Caps: the server sorts (by up to three sortable fields) and serves pages of at
// most MaxLimit documents.
func (s *Source) Caps() source.Caps {
	return source.Caps{MaxSortKeys: MaxSortKeys, MaxLimit: MaxLimit}
}

// shape is what is known about the columns once the schema has been read.
type shape struct {
	schema   source.Schema
	names    []string        // document keys, in column order
	vectors  map[string]bool // columns whose values are not fetched
	sortable map[string]bool
	exclude  []string
}

// Schema reads the collection's fields. A key that is not allowed to describe
// collections (but may search them) still works: the columns are then taken from
// a sample of documents, without sort arrows, since which fields sort is not known.
func (s *Source) Schema(ctx context.Context) (source.Schema, error) {
	sh, err := s.shape(ctx)
	if err != nil {
		return source.Schema{}, err
	}
	return sh.schema, nil
}

func (s *Source) shape(ctx context.Context) (*shape, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sch != nil {
		return s.sch, nil
	}
	col, err := s.c.Collection(ctx, s.name)
	var sh *shape
	switch {
	case err == nil:
		sh, err = s.fromCollection(ctx, col)
		if err != nil {
			return nil, err
		}
	case Forbidden(err):
		sh, err = s.fromSample(ctx, nil)
		if err != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	s.sch = sh
	return sh, nil
}

// kindOf maps a Typesense field type onto how a column is drawn.
func kindOf(typ string) source.Kind {
	switch typ {
	case "int32", "int64", "float":
		return source.KindNumber
	case "bool":
		return source.KindBool
	case "string", "string*", "auto", "image":
		return source.KindText
	case "geopoint", "geopoint[]":
		return source.KindGeo
	}
	if strings.HasSuffix(typ, "[]") || typ == "object" {
		return source.KindJSON
	}
	return source.KindUnknown
}

// sortableType reports whether Typesense can sort by a field of this type with a
// plain "field:asc" (arrays, objects and geopoints cannot).
func sortableType(typ string) bool {
	switch kindOf(typ) {
	case source.KindNumber, source.KindBool, source.KindText:
		return !strings.HasSuffix(typ, "[]") && typ != "auto"
	}
	return false
}

func isWildcard(name string) bool { return strings.Contains(name, ".*") || name == "*" }

func (s *Source) fromCollection(ctx context.Context, col Collection) (*shape, error) {
	sh := &shape{vectors: map[string]bool{}, sortable: map[string]bool{}}
	add := func(c source.Column) {
		sh.schema.Columns = append(sh.schema.Columns, c)
		sh.names = append(sh.names, c.Name)
	}
	add(source.Column{Name: "id", Label: "string", Kind: source.KindText, Flags: source.PrimaryKey})
	known := map[string]bool{"id": true}
	wild := false
	for _, f := range col.Fields {
		switch {
		case isWildcard(f.Name):
			wild = true
			continue
		case col.EnableNestedFields && strings.Contains(f.Name, "."):
			continue // a child of an object field, which is shown whole
		case known[f.Name]:
			continue
		}
		known[f.Name] = true
		c := source.Column{Name: f.Name, Label: f.Type, Kind: kindOf(f.Type)}
		if f.NumDim > 0 {
			c.Label, c.Kind = "vector", source.KindUnknown
			sh.vectors[f.Name] = true
			sh.exclude = append(sh.exclude, f.Name)
		}
		if f.Optional {
			c.Flags |= source.Nullable
		}
		if f.Facet {
			c.Flags |= source.Facet
		}
		if f.Index != nil && !*f.Index {
			c.Flags |= source.Unindexed
		}
		if f.Reference != "" {
			c.Flags |= source.Reference
			c.Ref = f.Reference
		}
		if f.Sort && sortableType(f.Type) && f.NumDim == 0 {
			c.Flags |= source.Sortable
			sh.sortable[f.Name] = true
		}
		add(c)
	}
	sh.schema.KeyCol = 0
	if wild {
		// Fields the schema only describes by pattern: their names are in the data.
		extra, err := s.sample(ctx, sh.exclude)
		if err != nil {
			return nil, err
		}
		for _, name := range extra.names {
			if !known[name] {
				known[name] = true
				add(source.Column{Name: name, Label: extra.labels[name], Kind: extra.kinds[name]})
			}
		}
	}
	return sh, nil
}

// sampled is what a look at some documents shows about their keys.
type sampled struct {
	names  []string // sorted, "id" excluded
	kinds  map[string]source.Kind
	labels map[string]string
}

func (s *Source) sample(ctx context.Context, exclude []string) (sampled, error) {
	res, err := s.c.Search(ctx, s.name, SearchParams{Limit: sampleSize, ExcludeFields: exclude})
	if err != nil {
		return sampled{}, err
	}
	out := sampled{kinds: map[string]source.Kind{}, labels: map[string]string{}}
	// A key takes its type from the first document that has a value for it...
	for _, d := range res.Docs {
		for k, v := range d {
			if k == "id" || v == nil {
				continue
			}
			if _, seen := out.kinds[k]; seen {
				continue
			}
			switch v.(type) {
			case json.Number:
				out.kinds[k], out.labels[k] = source.KindNumber, "number"
			case bool:
				out.kinds[k], out.labels[k] = source.KindBool, "bool"
			case string:
				out.kinds[k], out.labels[k] = source.KindText, "string"
			default:
				out.kinds[k], out.labels[k] = source.KindJSON, "json"
			}
			out.names = append(out.names, k)
		}
	}
	// ...and a key that was null wherever it appeared still gets a column.
	for _, d := range res.Docs {
		for k := range d {
			if _, seen := out.kinds[k]; !seen && k != "id" {
				out.kinds[k] = source.KindUnknown
				out.names = append(out.names, k)
			}
		}
	}
	sort.Strings(out.names)
	return out, nil
}

// fromSample builds the columns from documents alone.
func (s *Source) fromSample(ctx context.Context, exclude []string) (*shape, error) {
	sm, err := s.sample(ctx, exclude)
	if err != nil {
		return nil, err
	}
	sh := &shape{vectors: map[string]bool{}, sortable: map[string]bool{}}
	sh.schema.Columns = append(sh.schema.Columns, source.Column{Name: "id", Label: "string", Kind: source.KindText, Flags: source.PrimaryKey})
	sh.names = append(sh.names, "id")
	for _, n := range sm.names {
		sh.schema.Columns = append(sh.schema.Columns, source.Column{Name: n, Label: sm.labels[n], Kind: sm.kinds[n]})
		sh.names = append(sh.names, n)
	}
	return sh, nil
}

// Fetch reads one page, in the server's order or sorted by up to three fields.
func (s *Source) Fetch(ctx context.Context, q source.Query) (source.Page, error) {
	sh, err := s.shape(ctx)
	if err != nil {
		return source.Page{}, err
	}
	limit := q.Limit
	if limit <= 0 || limit > MaxLimit {
		limit = MaxLimit
	}
	sortBy, err := sh.sortBy(q.Sort)
	if err != nil {
		return source.Page{}, err
	}
	res, err := s.c.Search(ctx, s.name, SearchParams{Offset: q.Offset, Limit: limit, SortBy: sortBy, ExcludeFields: sh.exclude})
	if err != nil {
		return source.Page{}, err
	}
	page := source.Page{Offset: q.Offset, Rows: make([][]source.Value, len(res.Docs))}
	for i, d := range res.Docs {
		page.Rows[i] = sh.row(d)
	}
	page.Total = total(q.Offset, limit, len(res.Docs), res)
	return page, nil
}

// total is how many rows there are, as far as the server will show. The server
// can serve fewer than it found: a key (or a scoped key) with limit_hits set cuts
// results off at that many, while "found" still says how many matched. When a page
// comes back short with matches still unseen, that is the cap: the count is then
// where the rows stop, and marked as not exact.
func total(offset, limit, got int, r Result) source.Total {
	if got < limit && offset+got < r.Found {
		return source.Total{N: offset + got, Known: true}
	}
	return source.Total{N: r.Found, Exact: !r.SearchCutoff, Known: true}
}

// sortBy turns sort keys into Typesense's "field:asc,field2:desc".
func (sh *shape) sortBy(keys []source.SortKey) (string, error) {
	if len(keys) > MaxSortKeys {
		return "", fmt.Errorf("typesense sorts by at most %d fields", MaxSortKeys)
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if !sh.sortable[k.Column] {
			return "", fmt.Errorf("cannot sort by %q: the collection does not sort on it", k.Column)
		}
		dir := "asc"
		if k.Desc {
			dir = "desc"
		}
		parts = append(parts, k.Column+":"+dir)
	}
	return strings.Join(parts, ","), nil
}

// row lays a document out in column order. A key a document lacks is NULL, which is
// what an optional field is.
func (sh *shape) row(doc map[string]any) []source.Value {
	row := make([]source.Value, len(sh.names))
	for i, name := range sh.names {
		v, ok := doc[name]
		switch {
		case sh.vectors[name]:
			row[i] = source.Value{Text: "(vector)"}
		case !ok || v == nil:
			row[i] = source.Value{Null: true}
		default:
			row[i] = cell(v)
		}
	}
	return row
}

// cell is one value as a cell: its text on one line, and for arrays and objects
// the decoded value too, so a viewer can show their structure.
func cell(v any) source.Value {
	switch x := v.(type) {
	case string:
		return source.Value{Text: x}
	case json.Number:
		return source.Value{Text: x.String()}
	case bool:
		if x {
			return source.Value{Text: "true"}
		}
		return source.Value{Text: "false"}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return source.Value{Text: fmt.Sprint(v)}
	}
	return source.Value{Text: strings.TrimRight(b.String(), "\n"), Raw: v}
}

var _ source.Describer = (*Source)(nil)

// Describe lists the collection's fields with the options that decide what can be
// done with them. A key that cannot describe collections gets the generic columns
// (from a sample of documents) instead.
func (s *Source) Describe(ctx context.Context) (source.Structure, error) {
	col, err := s.c.Collection(ctx, s.name)
	if err != nil {
		if Forbidden(err) {
			sch, err := s.Schema(ctx)
			if err != nil {
				return source.Structure{}, err
			}
			return source.Structure{Sections: []source.Section{source.ColumnsFromSchema(sch)}}, nil
		}
		return source.Structure{}, err
	}
	sec := source.Section{Name: "Columns", Columns: []string{"Name", "Type", "Optional", "Facet", "Index", "Sort", "Reference"}}
	sec.Rows = append(sec.Rows, []source.Value{{Text: "id"}, {Text: "string"}, {}, {}, source.Mark(true), {}, {Null: true}})
	for _, f := range col.Fields {
		if isWildcard(f.Name) || (col.EnableNestedFields && strings.Contains(f.Name, ".")) {
			continue
		}
		ref := source.Value{Null: true}
		if f.Reference != "" {
			ref = source.Value{Text: f.Reference}
		}
		sec.Rows = append(sec.Rows, []source.Value{
			{Text: f.Name}, {Text: f.Type}, source.Mark(f.Optional), source.Mark(f.Facet),
			source.Mark(f.Index == nil || *f.Index), source.Mark(f.Sort), ref,
		})
	}
	return source.Structure{Sections: []source.Section{sec}}, nil
}
