package keymap

import (
	"strings"
	"testing"
)

func TestF5RunsAQueryWhateverTheFileSays(t *testing.T) {
	for name, c := range map[string]struct {
		o    Overrides
		want string
	}{
		"an older file":     {Overrides{"query": {"run": []any{"ctrl+enter"}}}, "ctrl+enter,f5"},
		"another key":       {Overrides{"query": {"run": "ctrl+y"}}, "ctrl+y,f5"},
		"unbound":           {Overrides{"query": {"run": []any{}}}, ""},
		"f5 used elsewhere": {Overrides{"table": {"retry": "f5"}, "query": {"run": "ctrl+enter"}}, "ctrl+enter"},
	} {
		km, err := Default().With(c.o)
		if err != nil {
			t.Fatal(name, err)
		}
		if got := strings.Join(km.Keys(QueryRun), ","); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
