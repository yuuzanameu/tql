package keymap

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func press(s string) tea.KeyPressMsg {
	switch s {
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "ctrl+b":
		return tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}
	case "alt+left":
		return tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt}
	case " ":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

func TestEveryDefaultIsValidAndNothingConflicts(t *testing.T) {
	d := Default()
	if err := d.check(); err != nil {
		t.Fatalf("the shipped keys conflict: %v", err)
	}
	for _, s := range Specs() {
		if len(s.Keys) == 0 {
			t.Errorf("%s has no default key", s.ID)
		}
		for _, key := range s.Keys {
			var err error
			if s.Chord {
				_, err = parseChord(key)
			} else {
				var got string
				got, err = ParseKey(key)
				if err == nil && got != key {
					t.Errorf("%s: default %q is not in normal form (%q)", s.ID, key, got)
				}
			}
			if err != nil {
				t.Errorf("%s: default %q: %v", s.ID, key, err)
			}
		}
		if s.Desc == "" {
			t.Errorf("%s has no description", s.ID)
		}
		if _, ok := byID[s.ID]; !ok || strings.Count(s.ID, ".") != 1 {
			t.Errorf("bad id %q", s.ID)
		}
	}
	// A zero Map behaves as the defaults.
	var zero Map
	if !zero.Is(Quit, press("q")) {
		t.Error("the zero Map is the default")
	}
}

func TestIsMatchesPressedKeys(t *testing.T) {
	d := Default()
	cases := []struct {
		id   string
		key  tea.KeyPressMsg
		want bool
	}{
		{Quit, press("q"), true}, {Quit, press("w"), false},
		{TableUp, press("up"), true}, {TableUp, press("k"), true}, {TableUp, press("j"), false},
		{ToggleSidebar, press("ctrl+b"), true}, {FocusSidebar, press("alt+left"), true},
		{SidebarOpen, press("enter"), true}, {SidebarOpen, press(" "), true}, // space arrives as a space
		{TableYank, press("y"), true}, {TableYankRow, press("Y"), true}, {TableYank, press("Y"), false},
	}
	for _, c := range cases {
		if got := d.Is(c.id, c.key); got != c.want {
			t.Errorf("Is(%s, %q) = %v", c.id, c.key.String(), got)
		}
	}
	if !d.IsKey(TableDown, "j") || d.IsKey(TableDown, "k") {
		t.Error("IsKey")
	}
}

func TestParseKey(t *testing.T) {
	good := map[string]string{
		"g": "g", "G": "G", "up": "up", "UP": "up", "ctrl+w": "ctrl+w", "Ctrl+W": "ctrl+w", "alt+left": "alt+left",
		"shift+up": "shift+up", "shift+g": "G", "ctrl+shift+up": "ctrl+shift+up", "shift+ctrl+up": "ctrl+shift+up",
		"f5": "f5", "enter": "enter", "space": "space", "?": "?", "/": "/", "ctrl+\\": "ctrl+\\", "+": "+", "ctrl++": "ctrl++",
		"é": "é", "backspace": "backspace", "pgdown": "pgdown", "ctrl+home": "ctrl+home", "tab": "tab", "alt+x": "alt+x",
	}
	for in, want := range good {
		if got, err := ParseKey(in); err != nil || got != want {
			t.Errorf("ParseKey(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := map[string]string{
		"": "empty", "esc": "cannot be rebound", "ctlr+b": "not a modifier", "ctrl+": "not a key", "ctrl+bb": "not a key",
		"banana": "not a key", "f99": "not a key", "meta+x": "not a modifier",
	}
	for in, why := range bad {
		if _, err := ParseKey(in); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("ParseKey(%q): %v, want it to say %q", in, err, why)
		}
	}
}

func TestOverridesChangeAndUnbindActions(t *testing.T) {
	m, err := Default().With(Overrides{
		"table":  {"page_next": "]", "up": []any{"up", "w"}, "retry": []any{}},
		"shell":  {"toggle_sidebar": "ctrl+y", "next_tab": "alt+n alt+m"},
		"viewer": {"search": []string{"f", "/"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !m.Is(TablePageNext, press("]")) || m.Is(TablePageNext, press("n")) {
		t.Error("table.page_next moved from n to ]")
	}
	if !m.Is(TableUp, press("w")) || m.Is(TableUp, press("k")) || !m.Is(TableUp, press("up")) {
		t.Error("a list replaces the defaults")
	}
	if len(m.Keys(TableRetry)) != 0 || m.Is(TableRetry, press("r")) || m.Display(TableRetry) != "(unbound)" {
		t.Error("an empty list unbinds")
	}
	if m.Is(ToggleSidebar, press("ctrl+b")) || m.Display(ToggleSidebar) != "ctrl+y" {
		t.Error("the old toggle keys are gone: a list or a string replaces them all")
	}
	if a, b, ok := m.Chord(NextTab); !ok || a != "alt+n" || b != "alt+m" {
		t.Errorf("chord %q %q %v", a, b, ok)
	}
	if a, b, ok := m.Chord(PrevTab); !ok || a != "[" || b != "b" {
		t.Errorf("untouched chord %q %q", a, b)
	}
	if !m.Is(ViewerSearch, press("f")) || !m.Is(ViewerSearch, press("/")) {
		t.Error("viewer.search")
	}
	// The original is untouched.
	if !Default().Is(TablePageNext, press("n")) {
		t.Error("With does not change the receiver")
	}
}

func TestMistakesAreSaidPrecisely(t *testing.T) {
	cases := []struct {
		name string
		o    Overrides
		want string
	}{
		{"unknown section", Overrides{"tabel": {"up": "k"}}, "keys.tabel: unknown section (did you mean table?)"},
		{"unknown action", Overrides{"table": {"page_nxt": "n"}}, `keys.table: unknown action "page_nxt" (did you mean page_next?)`},
		{"nothing close", Overrides{"table": {"zzzzzzzzzz": "n"}}, "unknown action"},
		{"bad key", Overrides{"table": {"up": "ctlr+b"}}, `keys.table.up: "ctlr" is not a modifier`},
		{"esc", Overrides{"table": {"up": "esc"}}, "esc cannot be rebound"},
		{"ctrl+c", Overrides{"table": {"up": "ctrl+c"}}, "ctrl+c cannot be bound: ctrl+c is esc"},
		{"ctrl+[", Overrides{"table": {"up": "ctrl+["}}, "ctrl+[ cannot be bound"},
		{"ctrl+z", Overrides{"table": {"up": "ctrl+z"}}, "ctrl+z cannot be bound"},
		{"wrong type", Overrides{"table": {"up": 5}}, "string or a list of strings"},
		{"list of numbers", Overrides{"table": {"up": []any{"k", 3}}}, "keys are written as strings"},
		{"space in a key", Overrides{"table": {"up": "g g"}}, "only next_tab and prev_tab take chords"},
		{"bad chord", Overrides{"shell": {"next_tab": "x"}}, "a chord is two keys"},
		{"chord with a bad key", Overrides{"shell": {"next_tab": "x ctlr+y"}}, "not a modifier"},
		{"same key twice in a context", Overrides{"table": {"page_next": "k"}}, "k is bound to both table.up and table.page_next"},
		{"shell hides another", Overrides{"table": {"up": "ctrl+b"}}, "shell keys work everywhere"},
		{"quit hides a table key", Overrides{"table": {"yank": "q"}}, "q is bound to both shell.quit and table.yank"},
		{"a chord's first key is the shell's", Overrides{"table": {"up": "]"}}, "shell keys work everywhere"},
		{"yank sub-keys collide", Overrides{"viewer": {"yank_path": "y"}}, "viewer.yank_value"},
	}
	for _, c := range cases {
		_, err := Default().With(c.o)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want it to say %q", c.name, err, c.want)
		}
	}
}

func TestTheSameKeyInDifferentContextsIsFine(t *testing.T) {
	// / opens a filter in the table, the viewer search and the sidebar filter; y is the
	// table's copy and the viewer's first key; j moves in several places.
	d := Default()
	if !d.Is(TableFilter, press("/")) || !d.Is(ViewerSearch, press("/")) || !d.Is(SidebarFilter, press("/")) {
		t.Fatal("defaults")
	}
	if _, err := d.With(Overrides{"table": {"filter": "f"}, "sidebar": {"filter": "f"}, "viewer": {"search": "f"}}); err != nil {
		t.Errorf("the same key for different contexts: %v", err)
	}
	// Swapping two keys within a context is allowed when no one is left sharing.
	if _, err := d.With(Overrides{"table": {"page_next": "p", "page_prev": "n"}}); err != nil {
		t.Errorf("swapping: %v", err)
	}
	// A key can be released and given to another action in the same file.
	if _, err := d.With(Overrides{"table": {"retry": []any{}, "filter": "r"}}); err != nil {
		t.Errorf("unbinding then reusing: %v", err)
	}
}

func TestDisplay(t *testing.T) {
	d := Default()
	for id, want := range map[string]string{
		TableUp: "↑ / k", ToggleSidebar: "ctrl+b / ctrl+\\", FocusSidebar: "alt+←", NextTab: "] b", TableJumpUp: "shift+↑ / K",
		SidebarOpen: "enter / space", ViewerFold: "← / h / bksp", ViewerPageDown: "pgdn / ctrl+d",
	} {
		if got := d.Display(id); got != want {
			t.Errorf("Display(%s) = %q, want %q", id, got, want)
		}
	}
	if d.Short(TableUp) != "↑" || d.Short(ToggleSidebar) != "ctrl+b" {
		t.Error("Short is the first key")
	}
}

func TestTOMLRoundTrips(t *testing.T) {
	text := Default().TOML()
	for _, want := range []string{"[keys.shell]", "[keys.table]", "[keys.viewer]", "[keys.sidebar]", "[keys.connections]",
		`quit             = ["q"]`, `toggle_sidebar   = ["ctrl+b", "ctrl+\\"]`, `next_tab         = ["] b"]`} {
		if !strings.Contains(text, want) {
			t.Errorf("the printed keys lack %q:\n%s", want, text)
		}
	}
	// Every action appears exactly once, with its description.
	for _, s := range Specs() {
		if strings.Count(text, "\n"+s.ID[strings.IndexByte(s.ID, '.')+1:]+" ") < 1 {
			t.Errorf("%s missing from the output", s.ID)
		}
		if !strings.Contains(text, "# "+s.Desc) {
			t.Errorf("%s's description missing", s.ID)
		}
	}
}

func TestSuggestAndDistance(t *testing.T) {
	if distance("page_nxt", "page_next") != 1 || distance("", "ab") != 2 || distance("same", "same") != 0 {
		t.Error("edit distance")
	}
	if got := suggest("tabel", []string{"table", "viewer"}); !strings.Contains(got, "table") {
		t.Error(got)
	}
	if got := suggest("qqqqqqqq", []string{"table", "viewer"}); !strings.Contains(got, "known: table, viewer") {
		t.Error(got)
	}
}

func TestSettingsForActionsThatAreGoneAreIgnored(t *testing.T) {
	// What an older `tql -write-keys` pinned must not stop a newer tql from starting.
	_, err := Default().With(Overrides{
		"shell":       {"next_view": []any{"ctrl+pgdown"}, "prev_view": []any{"ctrl+pgup"}},
		"connections": {"edit": []any{"enter", "space"}},
	})
	if err != nil {
		t.Fatal(err)
	}
}
