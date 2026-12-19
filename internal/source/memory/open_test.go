package memory

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func columnNames(t *testing.T, src *Source) string {
	t.Helper()
	sch, err := src.Schema(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range sch.Columns {
		out = append(out, c.Name)
	}
	return strings.Join(out, ",")
}

func TestLoadFileDetectsTheFormat(t *testing.T) {
	const asJSON = `[{"a":1,"b":2}]`
	const asCSV = "a,b\n1,2\n"
	cases := []struct {
		file, content, format string
	}{
		{"data.json", asJSON, ""},
		{"DATA.JSON", asJSON, ""},
		{"data.csv", asCSV, ""},
		{"Data.CSV", asCSV, ""},
		{"export.txt", asJSON, "json"}, // an explicit format wins over any extension
		{"export", asCSV, "csv"},
		{"data.csv", asJSON, "json"}, // even when it contradicts the extension
		{"data.json", asJSON, "JSON"},
	}
	for _, c := range cases {
		src, err := Open(writeFile(t, c.file, c.content), c.format)
		if err != nil {
			t.Errorf("%s (format %q): %v", c.file, c.format, err)
			continue
		}
		if got := columnNames(t, src); got != "a,b" {
			t.Errorf("%s (format %q): columns %s", c.file, c.format, got)
		}
	}
}

func TestLoadFileErrorsAreClear(t *testing.T) {
	cases := []struct {
		name, file, content, format string
		want                        []string
	}{
		{"unknown extension", "data.txt", "x", "", []string{"data.txt", "cannot tell the format", "-format json"}},
		{"no extension", "data", "x", "", []string{"cannot tell the format"}},
		{"json lines", "rows.jsonl", "{}\n{}\n", "", []string{"JSON Lines is not supported yet"}},
		{"ndjson", "rows.ndjson", "{}\n", "", []string{"JSON Lines is not supported yet"}},
		{"bad format flag", "data.json", "[]", "yaml", []string{`unknown format "yaml"`}},
		{"object root", "o.json", `{"a":1}`, "", []string{"o.json", "expected a JSON array at the root, found an object"}},
		{"mixed array", "m.json", `[{"a":1}, 5]`, "", []string{"m.json", "element at index 1 is a number, expected an object"}},
		{"broken json", "b.json", `[{"a":}]`, "", []string{"b.json", "invalid JSON at byte"}},
		{"empty csv", "e.csv", "", "", []string{"e.csv", "empty CSV"}},
	}
	for _, c := range cases {
		_, err := Open(writeFile(t, c.file, c.content), c.format)
		if err == nil {
			t.Errorf("%s: expected an error", c.name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q should contain %q", c.name, err, w)
			}
		}
	}
	if _, err := Open(filepath.Join(t.TempDir(), "missing.json"), ""); err == nil || !strings.Contains(err.Error(), noSuchFile(filepath.Join(t.TempDir(), "missing"))) {
		t.Errorf("a missing file should say so (not complain about the extension): %v", err)
	}
	if _, err := Open(filepath.Join(t.TempDir(), "missing.xyz"), ""); err == nil || !strings.Contains(err.Error(), noSuchFile(filepath.Join(t.TempDir(), "missing"))) {
		t.Errorf("a missing file with an odd extension: %v", err)
	}
}

func TestFormatAndCheck(t *testing.T) {
	for _, c := range []struct{ path, explicit, want string }{
		{"a.json", "", "json"}, {"A.CSV", "", "csv"}, {"x.txt", "json", "json"}, {"a.json", "CSV", "csv"},
	} {
		if got, err := Format(c.path, c.explicit); err != nil || got != c.want {
			t.Errorf("Format(%q,%q) = %q %v, want %q", c.path, c.explicit, got, err, c.want)
		}
	}
	for _, c := range []struct{ path, explicit, want string }{
		{"a.txt", "", "cannot tell the format"},
		{"rows.jsonl", "", "JSON Lines"},
		{"a.json", "yaml", `unknown format "yaml"`},
	} {
		if _, err := Format(c.path, c.explicit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Format(%q,%q): %v, want %q", c.path, c.explicit, err, c.want)
		}
	}

	ok := writeFile(t, "ok.json", `[{"a":1}]`)
	// Check looks only at the surface: a file that parses badly still passes.
	broken := writeFile(t, "broken.json", `{{{`)
	for _, p := range []string{ok, broken} {
		if err := Check(p, ""); err != nil {
			t.Errorf("Check(%s): %v", p, err)
		}
	}
	for _, c := range []struct{ path, explicit, want string }{
		{filepath.Join(t.TempDir(), "missing.json"), "", noSuchFile(filepath.Join(t.TempDir(), "missing"))},
		{filepath.Join(t.TempDir(), "missing.xyz"), "", noSuchFile(filepath.Join(t.TempDir(), "missing"))}, // missing beats an odd extension
		{writeFile(t, "data.txt", "x"), "", "cannot tell the format"},
		{ok, "yaml", `unknown format "yaml"`},
	} {
		if err := Check(c.path, c.explicit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Check(%s,%q): %v, want %q", c.path, c.explicit, err, c.want)
		}
	}
}

func TestLenIsTheRowCount(t *testing.T) {
	src, err := Open(writeFile(t, "r.csv", "a\n1\n2\n3\n"), "")
	if err != nil || src.Len() != 3 {
		t.Fatalf("%v %d", err, src.Len())
	}
}

// noSuchFile is what this system says about opening a path that is not there.
func noSuchFile(path string) string {
	_, err := os.Open(path)
	var pe *fs.PathError
	if !errors.As(err, &pe) {
		return "(the path exists)"
	}
	return pe.Err.Error()
}
