package memory

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/yuuzanameu/tql/internal/source"
)

// FromJSON reads a JSON file shaped as an array of objects, the way an API or
// a database export usually hands data over:
//
//	[{"id": 1, "name": "ann"}, {"id": 2, "name": "bob", "age": null}]
//
// It is strict on purpose, with no schema inference to second-guess:
//
//   - The root must be an array, and every element an object. Anything else is
//     an error that names what was found and where.
//   - Columns are the union of the keys of all objects, in the order they first
//     appear. A key an object lacks, or sets to null, is NULL.
//   - Each cell is formatted from its own value: strings as they are, numbers
//     and booleans as written, objects and arrays as compact one-line JSON.
//   - The only per-column decision is its Kind (number, bool, JSON or text), used
//     for alignment and sorting: a column has a Kind only when every non-null
//     value agrees, and is plain text otherwise.
func FromJSON(r io.Reader) (*Source, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // UTF-8 BOM
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // keep numbers exactly as written (no 1.0 -> 1, no float rounding)

	tok, err := dec.Token()
	switch {
	case errors.Is(err, io.EOF):
		return nil, errors.New("empty input: expected a JSON array of objects")
	case err != nil:
		return nil, jsonError(err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return nil, fmt.Errorf("expected a JSON array at the root, found %s", describe(tok))
	}

	var (
		names []string // column names, in first-appearance order
		index = map[string]int{}
		kinds []kindSet // per column: which JSON kinds its values had
		rows  [][]source.Value
	)
	for i := 0; dec.More(); i++ {
		tok, err := dec.Token()
		if err != nil {
			return nil, jsonError(err)
		}
		if d, ok := tok.(json.Delim); !ok || d != '{' {
			return nil, fmt.Errorf("element at index %d is %s, expected an object", i, describe(tok))
		}
		var row []source.Value
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, jsonError(err)
			}
			key, ok := keyTok.(string)
			if !ok {
				return nil, fmt.Errorf("element at index %d: expected a key, found %s", i, describe(keyTok))
			}
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return nil, jsonError(err)
			}
			col, seen := index[key]
			if !seen {
				col = len(names)
				index[key] = col
				names = append(names, key)
				kinds = append(kinds, 0)
			}
			val, kind, err := parseValue(raw)
			if err != nil {
				return nil, fmt.Errorf("element at index %d, key %q: %w", i, key, err)
			}
			for len(row) <= col {
				row = append(row, source.Value{Null: true}) // keys this object lacks stay NULL
			}
			row[col] = val // a repeated key: the last one wins, as in most JSON readers
			kinds[col] |= kind
		}
		if _, err := dec.Token(); err != nil { // the closing }
			return nil, jsonError(err)
		}
		rows = append(rows, row)
	}
	if _, err := dec.Token(); err != nil { // the closing ]
		return nil, jsonError(err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after the top-level array")
	}

	switch {
	case len(rows) == 0:
		return nil, errors.New("the array is empty: nothing to show")
	case len(names) == 0:
		return nil, errors.New("the objects have no keys: nothing to show")
	}

	schema := source.Schema{Columns: make([]source.Column, len(names)), KeyCol: -1}
	for j, n := range names {
		schema.Columns[j] = source.Column{Name: n, Kind: kinds[j].kind(), Flags: source.Sortable}
	}
	for i, row := range rows {
		for len(row) < len(names) { // objects that stopped before the last column
			row = append(row, source.Value{Null: true})
		}
		for j, v := range row {
			if v.Null {
				schema.Columns[j].Flags |= source.Nullable
			}
		}
		rows[i] = row
	}
	return New(schema, rows), nil
}

// kindSet records which JSON value kinds a column has held.
type kindSet uint8

const (
	hasString kindSet = 1 << iota
	hasNumber
	hasBool
	hasJSON // object or array
)

// kind is the column's Kind: set only when every non-null value agrees.
func (k kindSet) kind() source.Kind {
	switch k {
	case hasNumber:
		return source.KindNumber
	case hasBool:
		return source.KindBool
	case hasJSON:
		return source.KindJSON
	}
	return source.KindText // all strings, all NULL, or a mix
}

// parseValue turns one raw JSON value into a cell. NULL contributes no kind.
func parseValue(raw []byte) (source.Value, kindSet, error) {
	switch raw[0] {
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return source.Value{}, 0, err
		}
		return source.Value{Text: s}, hasString, nil
	case '{', '[':
		var buf bytes.Buffer
		if err := json.Compact(&buf, raw); err != nil {
			return source.Value{}, 0, err
		}
		compact := buf.Bytes()
		return source.Value{Text: string(compact), Raw: json.RawMessage(compact)}, hasJSON, nil
	case 'n':
		return source.Value{Null: true}, 0, nil
	case 't', 'f':
		return source.Value{Text: string(raw)}, hasBool, nil
	}
	return source.Value{Text: string(raw)}, hasNumber, nil
}

// describe names a JSON token for error messages.
func describe(tok json.Token) string {
	switch v := tok.(type) {
	case json.Delim:
		if v == '{' {
			return "an object"
		}
		return "an array"
	case string:
		return "a string"
	case json.Number, float64:
		return "a number"
	case bool:
		return "a boolean"
	case nil:
		return "null"
	}
	return fmt.Sprintf("%T", tok)
}

// jsonError makes decoder errors readable and adds the byte offset.
func jsonError(err error) error {
	var syn *json.SyntaxError
	switch {
	case errors.As(err, &syn) && syn.Error() == "unexpected end of JSON input":
		return fmt.Errorf("invalid JSON at byte %d: the input ends early (is the file truncated?)", syn.Offset)
	case errors.As(err, &syn):
		return fmt.Errorf("invalid JSON at byte %d: %v", syn.Offset, syn)
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return errors.New("invalid JSON: the input ends early (is the file truncated?)")
	}
	return fmt.Errorf("invalid JSON: %v", err)
}
