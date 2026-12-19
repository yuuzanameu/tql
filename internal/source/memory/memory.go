// Package memory is an adapter for data that is already in RAM, such as a
// parsed CSV or JSON file.
package memory

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/yuuzanameu/tql/internal/source"
)

// MaxSortKeys is how many columns a query may sort by.
const MaxSortKeys = 3

// Source serves rows held in memory.
type Source struct {
	schema  source.Schema
	rows    [][]source.Value
	numeric []bool // per column: sort numerically (see numericColumns)

	// The last sorted order, so paging through one sort sorts once. Fetch
	// runs in goroutines (a stale request can overlap a new one), hence the lock.
	mu      sync.Mutex
	sortKey string
	sorted  [][]source.Value
}

var _ source.Source = (*Source)(nil)

// FromCSV reads a CSV whose first record is the header. Every value is text;
// an empty field is an empty string, not NULL. Short records are padded with
// empty values and extra fields beyond the header are ignored.
func FromCSV(r io.Reader) (*Source, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1 // tolerate ragged rows
	cr.ReuseRecord = false

	header, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return nil, errors.New("empty CSV: no header row")
	}
	if err != nil {
		return nil, fmt.Errorf("reading CSV header: %w", err)
	}
	header[0] = strings.TrimPrefix(header[0], "\xef\xbb\xbf") // UTF-8 BOM

	schema := source.Schema{Columns: make([]source.Column, len(header)), KeyCol: -1}
	for i, name := range header {
		schema.Columns[i] = source.Column{Name: name, Kind: source.KindText, Flags: source.Sortable}
	}
	var rows [][]source.Value

	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading CSV: %w", err)
		}
		row := make([]source.Value, len(header))
		for i := range row {
			if i < len(rec) {
				row[i] = source.Value{Text: rec[i]}
			}
		}
		rows = append(rows, row)
	}
	return New(schema, rows), nil
}

// New serves rows that are already in memory. Rows must have one value per
// schema column.
func New(schema source.Schema, rows [][]source.Value) *Source {
	s := &Source{schema: schema, rows: rows}
	s.numeric = numericColumns(schema, rows)
	return s
}

// Len is the number of rows.
func (s *Source) Len() int { return len(s.rows) }

func (s *Source) Schema(context.Context) (source.Schema, error) { return s.schema, nil }

// Caps: no page limit (the data is already in memory) and multi-column sorting.
func (s *Source) Caps() source.Caps {
	return source.Caps{Local: true, MaxSortKeys: MaxSortKeys}
}

func (s *Source) Fetch(_ context.Context, q source.Query) (source.Page, error) {
	if q.Offset < 0 {
		return source.Page{}, fmt.Errorf("memory source: negative offset %d", q.Offset)
	}
	rows, err := s.ordered(q.Sort)
	if err != nil {
		return source.Page{}, err
	}
	lo := min(q.Offset, len(rows))
	hi := len(rows)
	if q.Limit > 0 {
		hi = min(lo+q.Limit, hi)
	}
	return source.Page{
		Rows:   rows[lo:hi],
		Offset: lo,
		Total:  source.Total{N: len(rows), Exact: true, Known: true},
	}, nil
}
