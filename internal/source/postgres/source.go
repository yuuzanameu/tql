package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/yuuzanameu/tql/internal/source"
)

const (
	// MaxLimit is the most rows one fetch asks for.
	MaxLimit = 1000
	// MaxSortKeys is how many columns a sort may name.
	MaxSortKeys = 4

	// estimateAbove is the size from which a table's row count is taken from the
	// server's statistics (marked approximate) rather than counted: counting a
	// table of tens of millions of rows takes seconds on every open.
	estimateAbove = 100_000
)

// Source browses one relation, read-only.
type Source struct {
	c *Client
	t Table

	mu  sync.Mutex
	sh  *shape // read once; a failed read is not remembered
	tot *source.Total
}

var _ source.Source = (*Source)(nil)

// NewSource returns a source over the relation t.
func NewSource(c *Client, t Table) *Source { return &Source{c: c, t: t} }

// Caps: the server sorts by any column and serves pages of up to MaxLimit rows.
func (s *Source) Caps() source.Caps {
	return source.Caps{MaxSortKeys: MaxSortKeys, MaxLimit: MaxLimit}
}

type shape struct {
	schema   source.Schema
	exprs    []string        // what to SELECT for each column
	json     map[int]bool    // columns whose text is JSON, kept decoded as Raw
	sortable map[string]bool // by column name
	pk       []string        // primary key columns, in key order
	kind     string          // pg_class.relkind
	estimate int64
}

const columnsSQL = `
SELECT a.attname, format_type(a.atttypid, a.atttypmod), t.typname, t.typcategory::text, NOT a.attnotnull,
  EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = a.attrelid AND i.indisprimary AND a.attnum = ANY (i.indkey)),
  EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conrelid = a.attrelid AND k.contype = 'f' AND a.attnum = ANY (k.conkey))
FROM pg_attribute a JOIN pg_type t ON t.oid = a.atttypid
WHERE a.attrelid = $1::text::regclass AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`

const pkSQL = `
SELECT a.attname
FROM pg_index i JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY (i.indkey)
WHERE i.indrelid = $1::text::regclass AND i.indisprimary
ORDER BY array_position(i.indkey::int2[], a.attnum)`

const relSQL = `SELECT relkind::text, reltuples::bigint FROM pg_class WHERE oid = $1::text::regclass`

// Schema reads the columns: name, native type, key and nullability flags.
func (s *Source) Schema(ctx context.Context) (source.Schema, error) {
	sh, err := s.shape(ctx)
	if err != nil {
		return source.Schema{}, err
	}
	return sh.schema, nil
}

// unsortable are types the server has no ordering for.
var unsortable = map[string]bool{
	"json": true, "xml": true, "point": true, "line": true, "lseg": true, "box": true,
	"path": true, "polygon": true, "circle": true, "jsonpath": true,
}

func (s *Source) shape(ctx context.Context) (*shape, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sh != nil {
		return s.sh, nil
	}
	id := s.t.ident()
	sh := &shape{json: map[int]bool{}, sortable: map[string]bool{}}
	if err := s.c.pool.QueryRow(ctx, relSQL, id).Scan(&sh.kind, &sh.estimate); err != nil {
		return nil, tidy(err)
	}
	rows, err := s.c.pool.Query(ctx, columnsSQL, id)
	if err != nil {
		return nil, tidy(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, label, typname, cat string
		var nullable, pk, fk bool
		if err := rows.Scan(&name, &label, &typname, &cat, &nullable, &pk, &fk); err != nil {
			return nil, tidy(err)
		}
		col := source.Column{Name: name, Label: label}
		q := pgx.Identifier{name}.Sanitize()
		expr := q + "::text"
		switch {
		case typname == "json" || typname == "jsonb":
			col.Kind = source.KindJSON
			sh.json[len(sh.schema.Columns)] = true
		case cat == "A":
			col.Kind = source.KindJSON
			sh.json[len(sh.schema.Columns)] = true
			expr = "to_jsonb(" + q + ")::text"
		case cat == "N":
			col.Kind = source.KindNumber
		case cat == "B":
			col.Kind = source.KindBool
		case cat == "D":
			col.Kind = source.KindTime
		default:
			col.Kind = source.KindText
		}
		if nullable {
			col.Flags |= source.Nullable
		}
		if pk {
			col.Flags |= source.PrimaryKey
			if sh.schema.KeyCol <= 0 && len(sh.pk) == 0 {
				sh.schema.KeyCol = len(sh.schema.Columns)
			}
		}
		if fk {
			col.Flags |= source.Reference
		}
		if !unsortable[typname] && cat != "G" {
			col.Flags |= source.Sortable
			sh.sortable[name] = true
		}
		sh.schema.Columns = append(sh.schema.Columns, col)
		// Aliased, because an output column named like a table column would win in
		// ORDER BY and sort the text of a number instead of the number.
		sh.exprs = append(sh.exprs, expr+" AS c"+strconv.Itoa(len(sh.exprs)))
	}
	if err := rows.Err(); err != nil {
		return nil, tidy(err)
	}
	rows.Close()
	if len(sh.schema.Columns) == 0 {
		return nil, fmt.Errorf("%s.%s has no columns you can read", s.t.Schema, s.t.Name)
	}
	hasPK := false
	for _, c := range sh.schema.Columns {
		hasPK = hasPK || c.Flags&source.PrimaryKey != 0
	}
	if !hasPK {
		sh.schema.KeyCol = -1
	} else if sh.kind != "v" && sh.kind != "f" {
		prow, err := s.c.pool.Query(ctx, pkSQL, id)
		if err != nil {
			return nil, tidy(err)
		}
		for prow.Next() {
			var n string
			if err := prow.Scan(&n); err != nil {
				prow.Close()
				return nil, tidy(err)
			}
			sh.pk = append(sh.pk, n)
		}
		prow.Close()
		if err := prow.Err(); err != nil {
			return nil, tidy(err)
		}
	}
	s.sh = sh
	return sh, nil
}

// orderBy is the ORDER BY for a query: the sort the user asked for, then the
// primary key so that pages of one sort never overlap; with no sort, the key alone
// (an index scan, so deep pages stay cheap), or nothing for a relation without one.
func (sh *shape) orderBy(keys []source.SortKey) (string, error) {
	if len(keys) > MaxSortKeys {
		return "", fmt.Errorf("sorting is limited to %d columns", MaxSortKeys)
	}
	var parts []string
	used := map[string]bool{}
	for _, k := range keys {
		if !sh.sortable[k.Column] {
			return "", fmt.Errorf("cannot sort by %q", k.Column)
		}
		dir := "ASC"
		if k.Desc {
			dir = "DESC"
		}
		parts = append(parts, pgx.Identifier{k.Column}.Sanitize()+" "+dir+" NULLS LAST")
		used[k.Column] = true
	}
	for _, p := range sh.pk {
		if !used[p] {
			parts = append(parts, pgx.Identifier{p}.Sanitize())
		}
	}
	if len(parts) == 0 {
		return "", nil
	}
	return " ORDER BY " + strings.Join(parts, ", "), nil
}

// Fetch reads one page.
func (s *Source) Fetch(ctx context.Context, q source.Query) (source.Page, error) {
	sh, err := s.shape(ctx)
	if err != nil {
		return source.Page{}, err
	}
	limit := q.Limit
	if limit <= 0 || limit > MaxLimit {
		limit = MaxLimit
	}
	order, err := sh.orderBy(q.Sort)
	if err != nil {
		return source.Page{}, err
	}
	sql := "SELECT " + strings.Join(sh.exprs, ", ") + " FROM " + s.t.ident() + order + " LIMIT $1 OFFSET $2"
	rows, err := s.c.pool.Query(ctx, sql, limit, max(q.Offset, 0))
	if err != nil {
		return source.Page{}, tidy(err)
	}
	defer rows.Close()
	page := source.Page{Offset: q.Offset}
	n := len(sh.exprs)
	for rows.Next() {
		vals := make([]*string, n)
		dest := make([]any, n)
		for i := range vals {
			dest[i] = &vals[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return source.Page{}, tidy(err)
		}
		row := make([]source.Value, n)
		for i, v := range vals {
			switch {
			case v == nil:
				row[i] = source.Value{Null: true}
			case sh.json[i]:
				row[i] = jsonCell(*v)
			default:
				row[i] = source.Value{Text: *v}
			}
		}
		page.Rows = append(page.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return source.Page{}, tidy(err)
	}
	rows.Close()
	tot, err := s.total(ctx, sh)
	if err != nil {
		return source.Page{}, err
	}
	page.Total = adjust(tot, q.Offset, limit, len(page.Rows))
	return page, nil
}

// total is the row count, found once: counted when the relation is small, taken
// from the server's statistics (and marked approximate) when it is big.
func (s *Source) total(ctx context.Context, sh *shape) (source.Total, error) {
	s.mu.Lock()
	if s.tot != nil {
		t := *s.tot
		s.mu.Unlock()
		return t, nil
	}
	s.mu.Unlock()
	var t source.Total
	if sh.estimate >= estimateAbove {
		t = source.Total{N: int(sh.estimate), Known: true}
	} else {
		var n int64
		if err := s.c.pool.QueryRow(ctx, "SELECT count(*) FROM "+s.t.ident()).Scan(&n); err != nil {
			return source.Total{}, tidy(err)
		}
		t = source.Total{N: int(n), Exact: true, Known: true}
	}
	s.mu.Lock()
	s.tot = &t
	s.mu.Unlock()
	return t, nil
}

// adjust corrects the count with what a page shows: a short page is the end, so
// the count is exact; rows past an estimate mean the estimate was low.
func adjust(t source.Total, offset, limit, got int) source.Total {
	if got < limit {
		return source.Total{N: offset + got, Exact: true, Known: true}
	}
	if end := offset + got; end > t.N {
		return source.Total{N: end, Known: true}
	}
	return t
}

// jsonCell keeps a JSON column's decoded value for the viewer beside its text.
func jsonCell(text string) source.Value {
	dec := json.NewDecoder(bytes.NewReader([]byte(text)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return source.Value{Text: text}
	}
	switch v.(type) {
	case map[string]any, []any:
		return source.Value{Text: text, Raw: v}
	}
	return source.Value{Text: text}
}

const describeSQL = `
SELECT a.attname,
       format_type(a.atttypid, a.atttypmod),
       NOT a.attnotnull,
       CASE WHEN a.attidentity = 'a' THEN 'GENERATED ALWAYS AS IDENTITY'
            WHEN a.attidentity = 'd' THEN 'GENERATED BY DEFAULT AS IDENTITY'
            WHEN a.attgenerated = 's' THEN 'GENERATED ALWAYS AS ' || pg_get_expr(d.adbin, d.adrelid) || ' STORED'
            ELSE pg_get_expr(d.adbin, d.adrelid) END,
       col_description(a.attrelid, a.attnum),
       EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = a.attrelid AND i.indisprimary AND a.attnum = ANY (i.indkey))
FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
WHERE a.attrelid = $1::text::regclass AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`

var _ source.Describer = (*Source)(nil)

// Describe lists the columns with their type, nullability, default, comment and
// whether they are part of the primary key.
func (s *Source) Describe(ctx context.Context) (source.Structure, error) {
	rows, err := s.c.pool.Query(ctx, describeSQL, s.t.ident())
	if err != nil {
		return source.Structure{}, tidy(err)
	}
	defer rows.Close()
	sec := source.Section{Name: "Columns", Columns: []string{"Name", "Type", "Nullable", "Default", "Primary", "Comment"}}
	for rows.Next() {
		var name, typ string
		var nullable, pk bool
		var def, comment *string
		if err := rows.Scan(&name, &typ, &nullable, &def, &comment, &pk); err != nil {
			return source.Structure{}, tidy(err)
		}
		sec.Rows = append(sec.Rows, []source.Value{
			{Text: name}, {Text: typ}, source.Mark(nullable), optional(def), source.Mark(pk), optional(comment),
		})
	}
	if err := rows.Err(); err != nil {
		return source.Structure{}, tidy(err)
	}
	rows.Close()
	if len(sec.Rows) == 0 {
		return source.Structure{}, fmt.Errorf("%s.%s has no columns you can read", s.t.Schema, s.t.Name)
	}
	rel, err := s.relations(ctx)
	if err != nil {
		return source.Structure{}, err
	}
	return source.Structure{Sections: []source.Section{sec, rel}}, nil
}

// relationsSQL lists the foreign keys of the relation, columns in key order on both
// sides (a composite key lists several, comma separated).
const relationsSQL = `
SELECT c.conname,
       (SELECT string_agg(a.attname, ', ' ORDER BY k.ord)
          FROM unnest(c.conkey) WITH ORDINALITY k(attnum, ord)
          JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.attnum),
       n.nspname,
       t.relname,
       (SELECT string_agg(a.attname, ', ' ORDER BY k.ord)
          FROM unnest(c.confkey) WITH ORDINALITY k(attnum, ord)
          JOIN pg_attribute a ON a.attrelid = c.confrelid AND a.attnum = k.attnum),
       c.confupdtype::text,
       c.confdeltype::text
FROM pg_constraint c
JOIN pg_class t ON t.oid = c.confrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
WHERE c.conrelid = $1::text::regclass AND c.contype = 'f'
ORDER BY c.conname`

// fkActions are what the server stores for ON UPDATE and ON DELETE.
var fkActions = map[string]string{"a": "NO ACTION", "r": "RESTRICT", "c": "CASCADE", "n": "SET NULL", "d": "SET DEFAULT"}

// relations is the foreign keys this relation has, pointing out of it. The schema
// and table are the ones the key points to.
func (s *Source) relations(ctx context.Context) (source.Section, error) {
	sec := source.Section{Name: "Relations", Columns: []string{"Name", "Column(s)", "FK Schema", "FK Table", "FK Column(s)", "On Update", "On Delete"}}
	rows, err := s.c.pool.Query(ctx, relationsSQL, s.t.ident())
	if err != nil {
		return sec, tidy(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, schema, table, upd, del string
		var cols, refCols *string
		if err := rows.Scan(&name, &cols, &schema, &table, &refCols, &upd, &del); err != nil {
			return sec, tidy(err)
		}
		sec.Rows = append(sec.Rows, []source.Value{
			{Text: name}, optional(cols), {Text: schema}, {Text: table}, optional(refCols),
			{Text: fkActions[upd]}, {Text: fkActions[del]},
		})
	}
	return sec, tidy(rows.Err())
}

// optional is NULL for a missing value.
func optional(s *string) source.Value {
	if s == nil {
		return source.Value{Null: true}
	}
	return source.Value{Text: *s}
}
