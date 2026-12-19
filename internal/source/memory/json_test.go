package memory

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/yuuzanameu/tql/internal/source"
)

func loadJSON(t *testing.T, doc string) *Source {
	t.Helper()
	s, err := FromJSON(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("FromJSON: %v", err)
	}
	return s
}

func jsonErr(t *testing.T, doc string) string {
	t.Helper()
	_, err := FromJSON(strings.NewReader(doc))
	if err == nil {
		t.Fatalf("expected an error for %q", doc)
	}
	return err.Error()
}

func schemaOf(t *testing.T, s *Source) []source.Column {
	t.Helper()
	sch, _ := s.Schema(context.Background())
	return sch.Columns
}

func names(cols []source.Column) string {
	var out []string
	for _, c := range cols {
		out = append(out, c.Name)
	}
	return strings.Join(out, ",")
}

// cell is row i, column j as display text ("NULL" for NULL).
func cell(t *testing.T, s *Source, i int, name string) string {
	t.Helper()
	cols := schemaOf(t, s)
	for j, c := range cols {
		if c.Name == name {
			v := s.rows[i][j]
			if v.Null {
				return "NULL"
			}
			return v.Text
		}
	}
	t.Fatalf("no column %q in %s", name, names(cols))
	return ""
}

func TestColumnsAreTheUnionInFirstAppearanceOrder(t *testing.T) {
	s := loadJSON(t, `[{"b":1,"a":2},{"c":3,"a":4},{"d":5,"b":6}]`)
	if got := names(schemaOf(t, s)); got != "b,a,c,d" {
		t.Fatalf("columns %s", got)
	}
	// Keys an object lacks are NULL; present ones are in the right column.
	want := [][]string{
		{"1", "2", "NULL", "NULL"},
		{"NULL", "4", "3", "NULL"},
		{"6", "NULL", "NULL", "5"},
	}
	for i, w := range want {
		for j, name := range []string{"b", "a", "c", "d"} {
			if got := cell(t, s, i, name); got != w[j] {
				t.Errorf("row %d %s = %q, want %q", i, name, got, w[j])
			}
		}
	}
	for i, r := range s.rows {
		if len(r) != 4 {
			t.Errorf("row %d has %d values, want 4", i, len(r))
		}
	}
}

func TestEachCellFormatsItself(t *testing.T) {
	s := loadJSON(t, `[{
		"s": "héllo \"q\"\nline2 é",
		"i": 42, "neg": -7, "f": 1.50, "e": 1E3, "big": 12345678901234567890,
		"t": true, "f2": false, "n": null,
		"o": {"b": 1,  "a": [1, 2, {"x": null}]},
		"a": [ 1,   "two" ],
		"empty": "", "eo": {}, "ea": []
	}]`)
	want := map[string]string{
		"s":     "héllo \"q\"\nline2 é",
		"i":     "42",
		"neg":   "-7",
		"f":     "1.50", // numbers are shown exactly as written
		"e":     "1E3",
		"big":   "12345678901234567890",
		"t":     "true",
		"f2":    "false",
		"n":     "NULL",
		"o":     `{"b":1,"a":[1,2,{"x":null}]}`, // compact, key order kept
		"a":     `[1,"two"]`,
		"empty": "",
		"eo":    "{}",
		"ea":    "[]",
	}
	for name, w := range want {
		if got := cell(t, s, 0, name); got != w {
			t.Errorf("%s = %q, want %q", name, got, w)
		}
	}
	// The empty string is not NULL.
	cols := schemaOf(t, s)
	for j, c := range cols {
		if c.Name == "empty" && s.rows[0][j].Null {
			t.Error(`"" must not become NULL`)
		}
		if c.Name == "o" && s.rows[0][j].Raw == nil {
			t.Error("nested values keep their raw JSON for inspection")
		}
	}
}

func TestKindsOnlyWhenEveryValueAgrees(t *testing.T) {
	s := loadJSON(t, `[
		{"num": 1,   "flag": true,  "obj": {"a":1}, "str": "x", "mixed": 1,    "nums_null": 5,    "allnull": null, "arrs": [1]},
		{"num": 2.5, "flag": false, "obj": [1],     "str": "y", "mixed": "two", "nums_null": null, "allnull": null, "arrs": {"k":1}},
		{"num": -3,                                                                                                "arrs": []}
	]`)
	want := map[string]source.Kind{
		"num": source.KindNumber, "flag": source.KindBool, "obj": source.KindJSON,
		"str": source.KindText, "mixed": source.KindText, "nums_null": source.KindNumber,
		"allnull": source.KindText, "arrs": source.KindJSON,
	}
	for _, c := range schemaOf(t, s) {
		if c.Kind != want[c.Name] {
			t.Errorf("%s: kind %v, want %v", c.Name, c.Kind, want[c.Name])
		}
		if c.Flags&source.Sortable == 0 {
			t.Errorf("%s should be sortable", c.Name)
		}
		if c.Label != "" {
			t.Errorf("%s: JSON has no native type label, got %q", c.Name, c.Label)
		}
	}
	// Columns that are sometimes missing or null are flagged Nullable.
	nullable := map[string]bool{"num": false, "flag": true, "obj": true, "str": true, "mixed": true, "nums_null": true, "allnull": true, "arrs": false}
	for _, c := range schemaOf(t, s) {
		if got := c.Flags&source.Nullable != 0; got != nullable[c.Name] {
			t.Errorf("%s: nullable=%v, want %v", c.Name, got, nullable[c.Name])
		}
	}
}

func TestRepeatedKeyKeepsTheLastValue(t *testing.T) {
	s := loadJSON(t, `[{"a":1,"b":2,"a":3}]`)
	if names(schemaOf(t, s)) != "a,b" || cell(t, s, 0, "a") != "3" {
		t.Errorf("columns %s, a=%s", names(schemaOf(t, s)), cell(t, s, 0, "a"))
	}
}

func TestBOMAndWhitespaceAreFine(t *testing.T) {
	s := loadJSON(t, "\xef\xbb\xbf \n\t[ {\"a\" : 1 } , {\"a\":2}\n]\n\n")
	if len(s.rows) != 2 {
		t.Errorf("rows %d", len(s.rows))
	}
}

func TestRejectedShapes(t *testing.T) {
	cases := []struct{ doc, want string }{
		{``, "empty input"},
		{"  \n ", "empty input"},
		{`{"a":1}`, "expected a JSON array at the root, found an object"},
		{`"hi"`, "found a string"},
		{`42`, "found a number"},
		{`true`, "found a boolean"},
		{`null`, "found null"},
		{`[]`, "the array is empty"},
		{`[{}]`, "no keys"},
		{`[{"a":1}, 5]`, "element at index 1 is a number, expected an object"},
		{`[{"a":1}, {"a":2}, "x"]`, "element at index 2 is a string"},
		{`[[1,2]]`, "element at index 0 is an array"},
		{`[null]`, "element at index 0 is null"},
		{`[true]`, "element at index 0 is a boolean"},
		{`[{"a":1}] [{"a":2}]`, "unexpected data after the top-level array"},
		{`[{"a":1}] x`, "unexpected data after the top-level array"},
		{`[{"a":1},`, "ends early"},
		{`[{"a":1`, "ends early"},
		{`[{"a":}]`, "invalid JSON at byte"},
		{`[{a:1}]`, "invalid JSON at byte"},
		{"[{\"a\":1}, // comment\n]", "invalid JSON at byte"}, // JSONC is not accepted
		{`[{"a":1,}]`, "invalid JSON at byte"},
	}
	for _, c := range cases {
		if got := jsonErr(t, c.doc); !strings.Contains(got, c.want) {
			t.Errorf("%q: error %q, want it to contain %q", c.doc, got, c.want)
		}
	}
}

func TestJSONSortsLikeCSV(t *testing.T) {
	s := loadJSON(t, `[
		{"id": 10, "name": "carol", "score": 7.5},
		{"id": 9,  "name": "Bob",   "score": null},
		{"id": 100,"name": "alice", "score": 2},
		{"id": 1,                   "score": 7.5}
	]`)
	ctx := context.Background()
	fetch := func(keys ...source.SortKey) []string {
		p, err := s.Fetch(ctx, source.Query{Sort: keys})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range p.Rows {
			out = append(out, r[0].Text)
		}
		return out
	}
	// A number column sorts as numbers, not text.
	if got := strings.Join(fetch(asc("id")), " "); got != "1 9 10 100" {
		t.Errorf("id asc: %s", got)
	}
	if got := strings.Join(fetch(desc("id")), " "); got != "100 10 9 1" {
		t.Errorf("id desc: %s", got)
	}
	// NULLs (here a null and a missing key) go last in either direction.
	if got := strings.Join(fetch(asc("name")), " "); got != "100 9 10 1" {
		t.Errorf("name asc: %s", got)
	}
	if got := strings.Join(fetch(desc("name")), " "); got != "10 9 100 1" {
		t.Errorf("name desc: %s", got)
	}
	// Multi-key and stable: score desc (7.5 twice, then 2, NULL last), ties by file order.
	if got := strings.Join(fetch(desc("score")), " "); got != "10 1 100 9" {
		t.Errorf("score desc: %s", got)
	}
	if got := strings.Join(fetch(desc("score"), asc("id")), " "); got != "1 10 100 9" {
		t.Errorf("score desc, id asc: %s", got)
	}
}

func TestLargeArraysLoadQuickly(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i < 50_000; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"id":%d,"name":"user %d","tags":["a","b"],"ok":%t}`, i, i, i%2 == 0)
	}
	b.WriteString("]")
	s := loadJSON(t, b.String())
	if len(s.rows) != 50_000 || cell(t, s, 49_999, "name") != "user 49999" {
		t.Fatalf("rows %d", len(s.rows))
	}
}
