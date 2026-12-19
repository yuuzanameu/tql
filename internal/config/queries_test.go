package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetQueriesLeavesTheRestAlone(t *testing.T) {
	table := "# mine\n[[connection]]\nname = \"a\"\nkind = \"typesense\"\nhost = \"h\"\napi_key_env = \"NOPE\"\n"
	for before, want := range map[string]string{
		"":                        "queries = \"p\"\n",
		table:                     "queries = \"p\"\n\n" + table,
		"colour = \"red\"\n":      "colour = \"red\"\n\nqueries = \"p\"\n",
		"# head\n\n" + table:      "# head\n\nqueries = \"p\"\n\n" + table,
		"queries = 'o'\n" + table: "queries = \"p\"\n" + table,
	} {
		path := filepath.Join(t.TempDir(), "workspace.toml")
		if before != "" {
			_ = os.WriteFile(path, []byte(before), 0o600)
		}
		if err := (Store{Path: path}).SetQueries("p"); err != nil {
			t.Fatal(err)
		}
		if got := read(t, path); got != want {
			t.Errorf("%q:\ngot  %q\nwant %q", before, got, want)
		}
	}
}
