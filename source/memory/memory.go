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

	"tql/source"
)

// Source serves rows held in memory.
type Source struct {
	schema source.Schema
	rows   [][]source.Value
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

	s := &Source{schema: source.Schema{Columns: make([]source.Column, len(header)), KeyCol: -1}}
	for i, name := range header {
		s.schema.Columns[i] = source.Column{Name: name, Kind: source.KindText}
	}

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
		s.rows = append(s.rows, row)
	}
	return s, nil
}

func (s *Source) Schema(context.Context) (source.Schema, error) { return s.schema, nil }

// Caps: no sorting yet and no page limit; the data is already in memory.
func (s *Source) Caps() source.Caps { return source.Caps{Local: true} }

func (s *Source) Fetch(_ context.Context, q source.Query) (source.Page, error) {
	if len(q.Sort) > 0 {
		return source.Page{}, errors.New("memory source: sorting is not supported yet")
	}
	if q.Offset < 0 {
		return source.Page{}, fmt.Errorf("memory source: negative offset %d", q.Offset)
	}
	lo := min(q.Offset, len(s.rows))
	hi := len(s.rows)
	if q.Limit > 0 {
		hi = min(lo+q.Limit, hi)
	}
	return source.Page{
		Rows:   s.rows[lo:hi],
		Offset: lo,
		Total:  source.Total{N: len(s.rows), Exact: true, Known: true},
	}, nil
}
