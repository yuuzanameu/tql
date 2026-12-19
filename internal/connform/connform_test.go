package connform

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/connection"
)

func csvFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "people.csv")
	if err := os.WriteFile(p, []byte("id,name\n1,ann\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func press(m Model, code rune, mod tea.KeyMod) Model {
	m, _ = m.Update(tea.KeyPressMsg{Code: code, Mod: mod})
	return m
}

func typeText(m Model, s string) Model {
	for _, r := range s {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func msgOf(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func placed(m Model) Model { m.SetOrigin(10, 4); return m }

// pick clicks the first area that does this.
func pick(m Model, want target) (int, int) {
	for _, h := range m.hits() {
		if h.t == want {
			return h.rect.Min.X + 1, h.rect.Min.Y
		}
	}
	panic("no such area")
}

func click(m Model, want target) (Model, tea.Cmd) {
	x, y := pick(m, want)
	return m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func clickT(m Model, want target) Model { m, _ = click(m, want); return m }

func asTypesense(t *testing.T, c connection.Connection) connection.TypesenseSettings {
	t.Helper()
	e, ok := c.(connection.TypesenseEditable)
	if !ok {
		t.Fatalf("not a Typesense connection: %T", c)
	}
	return e.TypesenseSettings()
}

func fillTypesense(m Model, name, host, port, key string) Model {
	m = clickT(m, target{kind: hitOption, row: rKind, idx: 1})
	m = clickT(m, target{kind: hitRow, row: rName})
	m = typeText(m, name)
	m = press(m, tea.KeyTab, 0)
	m = typeText(m, host)
	m = press(m, tea.KeyTab, 0)
	m = typeText(m, port)
	m = press(m, tea.KeyTab, 0) // protocol
	m = press(m, tea.KeyTab, 0)
	return typeText(m, key)
}

func TestViewMatchesItsSize(t *testing.T) {
	ts := connection.Typesense(connection.TypesenseSettings{Host: "h", Port: 1, APIKey: "k"})
	forms := map[string]Model{
		"add file":       NewAdd(),
		"add typesense":  clickT(placed(NewAdd()), target{kind: hitOption, row: rKind, idx: 1}),
		"edit file":      NewEdit(0, connection.File("/tmp/a.csv", "json")),
		"edit typesense": NewEdit(1, ts),
		"generated":      NewEdit(1, connection.Generated(5, 2, 0)),
	}
	for name, m := range forms {
		for _, w := range []int{60, 30} {
			m.FitTo(w + 2)
			bw, h := m.Size()
			ls := strings.Split(m.View(), "\n")
			if len(ls) != h {
				t.Errorf("%s: %d lines, Size says %d", name, len(ls), h)
			}
			for y, l := range ls {
				if ansi.StringWidth(l) != bw {
					t.Errorf("%s: line %d is %d wide, Size says %d", name, y, ansi.StringWidth(l), bw)
				}
			}
		}
	}
	a, b := forms["add file"], forms["add typesense"]
	if _, ha := a.Size(); true {
		if _, hb := b.Size(); hb <= ha {
			t.Error("a Typesense form has more rows than a file form")
		}
	}
}

func TestAddingAFile(t *testing.T) {
	m := placed(NewAdd())
	if !m.Adding() || m.Kind() != "file" || m.Focus() != rPath || !strings.Contains(ansi.Strip(m.View()), "Add connection") {
		t.Error("an empty add form, on the path")
	}
	if strings.Contains(ansi.Strip(m.View()), "Remove") {
		t.Error("there is nothing to remove yet")
	}
	m, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || m.Err() == "" || !strings.Contains(ansi.Strip(m.View()), m.Err()) {
		t.Errorf("empty path: %q", m.Err())
	}
	m = typeText(m, "/definitely/not/here.csv")
	if m.Err() != "" {
		t.Error("typing clears the old problem")
	}
	m, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || m.Err() == "" || strings.Contains(m.Err(), "/definitely") {
		t.Errorf("missing file: %q", m.Err())
	}
	ok := typeText(placed(NewAdd()), csvFile(t))
	_, cmd = ok.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	save, isSave := msgOf(cmd).(SaveMsg)
	if !isSave || save.Index != -1 {
		t.Fatalf("enter saves: %v", msgOf(cmd))
	}
	objs, err := save.Conn.Objects(context.Background())
	if err != nil || len(objs) != 1 || objs[0].Name != "people.csv" {
		t.Errorf("the connection lists its file: %v %v", objs, err)
	}
}

func TestAnExplicitFormatIsChosenByClickOrKey(t *testing.T) {
	m := placed(NewAdd())
	m = typeText(m, csvFile(t))
	m = clickT(m, target{kind: hitOption, row: rFormat, idx: 2})
	if m.Format() != "json" || m.Focus() != rFormat || !strings.Contains(ansi.Strip(m.View()), "◉ json") {
		t.Fatalf("format %q focus %v", m.Format(), m.Focus())
	}
	m, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := msgOf(cmd).(SaveMsg); !ok {
		t.Errorf("save with json chosen: %v %q", msgOf(cmd), m.Err())
	}
	// On a choice row the arrows and space change the choice.
	k := placed(NewAdd())
	k = press(k, tea.KeyTab, 0)
	if k.Focus() != rFormat {
		t.Fatalf("tab goes to the format row: %v", k.Focus())
	}
	k = press(k, tea.KeyRight, 0)
	if k.Format() != "csv" {
		t.Errorf("right: %q", k.Format())
	}
	k, _ = k.Update(tea.KeyPressMsg{Code: ' ', Text: " "})
	if k.Format() != "json" {
		t.Errorf("space: %q", k.Format())
	}
	k = press(k, tea.KeyRight, 0)
	if k.Format() != "" {
		t.Errorf("wraps round to auto: %q", k.Format())
	}
	k = press(k, tea.KeyLeft, 0)
	if k.Format() != "json" {
		t.Errorf("left wraps the other way: %q", k.Format())
	}
}

func TestTabAndArrowsMoveBetweenRowsAndWrap(t *testing.T) {
	m := placed(NewAdd())
	seq := []rowID{}
	for range 4 {
		m = press(m, tea.KeyTab, 0)
		seq = append(seq, m.Focus())
	}
	if want := []rowID{rFormat, rKind, rPath, rFormat}; !equal(seq, want) {
		t.Errorf("tab walks Path -> Format -> Kind -> Path ...: %v", seq)
	}
	m = press(m, tea.KeyTab, tea.ModShift)
	m = press(m, tea.KeyUp, 0)
	if m.Focus() != rKind {
		t.Errorf("shift+tab and up go back: %v", m.Focus())
	}
	m = press(m, tea.KeyDown, 0)
	if m.Focus() != rPath {
		t.Errorf("down: %v", m.Focus())
	}
	// A click focuses a row.
	m = clickT(m, target{kind: hitRow, row: rFormat})
	if m.Focus() != rFormat {
		t.Error("clicking a row focuses it")
	}
	// Typing on a choice row does nothing to the text fields.
	m = typeText(m, "zzz")
	if m.Path() != "" {
		t.Errorf("letters on a choice row go nowhere: %q", m.Path())
	}
}

func equal(a, b []rowID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestChoosingTheKindSwapsTheRows(t *testing.T) {
	m := placed(NewAdd())
	m = typeText(m, "/some/file.csv")
	m = clickT(m, target{kind: hitOption, row: rKind, idx: 1})
	if m.Kind() != "typesense" || m.Focus() != rName {
		t.Fatalf("kind %s, focus %v: typing goes to the first field of the new kind", m.Kind(), m.Focus())
	}
	v := ansi.Strip(m.View())
	for _, want := range []string{"Host", "Port", "Protocol", "API key", "Name"} {
		if !strings.Contains(v, want) {
			t.Errorf("a Typesense form has %s:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Path") || strings.Contains(v, "Format") {
		t.Errorf("and no file fields:\n%s", v)
	}
	// Going back finds the file fields as they were left.
	m = clickT(m, target{kind: hitOption, row: rKind, idx: 0})
	if m.Kind() != "file" || m.Path() != "/some/file.csv" {
		t.Errorf("each kind keeps what was typed: %s %q", m.Kind(), m.Path())
	}
	// With the focus on the Kind row, choosing keeps it there (so the arrows can go on).
	m = press(clickT(m, target{kind: hitRow, row: rKind}), tea.KeyRight, 0)
	if m.Kind() != "typesense" || m.Focus() != rKind {
		t.Errorf("right on the Kind row: %s %v", m.Kind(), m.Focus())
	}
}

func TestAddingATypesenseConnection(t *testing.T) {
	m := fillTypesense(placed(NewAdd()), "prod", "search.example.com", "443", "s3cret")
	if m.Name() != "prod" || m.Host() != "search.example.com" || m.Port() != "443" || m.APIKey() != "s3cret" {
		t.Fatalf("fields: %q %q %q %q", m.Name(), m.Host(), m.Port(), m.APIKey())
	}
	m = clickT(m, target{kind: hitOption, row: rProtocol, idx: 1})
	if m.Protocol() != "https" {
		t.Fatal("https chosen")
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	save, ok := msgOf(cmd).(SaveMsg)
	if !ok || save.Index != -1 {
		t.Fatalf("%v (%q)", msgOf(cmd), m.Err())
	}
	s := asTypesense(t, save.Conn)
	if s.Name != "prod" || s.Host != "search.example.com" || s.Port != 443 || s.Protocol != "https" || s.APIKey != "s3cret" {
		t.Errorf("settings %+v", s)
	}
	if save.Conn.Name() != "prod" || save.Conn.Kind() != connection.KindTypesense || connection.OneOff(save.Conn) {
		t.Error("a saved connection, called what was typed")
	}
	// A blank name and port take the defaults.
	d := fillTypesense(placed(NewAdd()), "", "localhost", "", "k")
	_, cmd = d.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	save, ok = msgOf(cmd).(SaveMsg)
	if !ok || save.Conn.Name() != "localhost:8108" || asTypesense(t, save.Conn).Protocol != "http" {
		t.Errorf("defaults: %v", msgOf(cmd))
	}
}

func TestTypesenseFieldsAreChecked(t *testing.T) {
	cases := []struct {
		name, host, port, key, want string
	}{
		{"", "", "", "k", "host"},
		{"", "http://h", "", "k", "without http://"},
		{"", "h/x", "", "k", "without http://"},
		{"", "h", "0", "k", "port"},
		{"", "h", "99999", "k", "port"},
		{"", "h", "", "", "API key"},
		{"", "h", "", "   ", "API key"},
	}
	for _, c := range cases {
		m := fillTypesense(placed(NewAdd()), c.name, c.host, c.port, c.key)
		m, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd != nil || !strings.Contains(m.Err(), c.want) {
			t.Errorf("%+v: %q, want it to say %q", c, m.Err(), c.want)
		}
	}
}

func TestPortTakesOnlyDigitsAndPasteGoesWhereTheFocusIs(t *testing.T) {
	m := clickT(placed(NewAdd()), target{kind: hitOption, row: rKind, idx: 1})
	m = clickT(m, target{kind: hitRow, row: rPort})
	m = typeText(m, "8a1b0c8")
	if m.Port() != "8108" {
		t.Errorf("letters are not typed into a port: %q", m.Port())
	}
	m, _ = m.Update(tea.PasteMsg{Content: "x9y"})
	if m.Port() != "81089" {
		t.Errorf("a paste is filtered too: %q", m.Port())
	}
	m = clickT(m, target{kind: hitRow, row: rHost})
	m, _ = m.Update(tea.PasteMsg{Content: "search.example.com\n"})
	if m.Host() != "search.example.com" {
		t.Errorf("pasted host %q", m.Host())
	}
	// Left and right move the text cursor on a text row; they do not change a choice.
	m = press(m, tea.KeyLeft, 0)
	m = typeText(m, "X")
	if m.Host() != "search.example.coXm" {
		t.Errorf("left moved the cursor: %q", m.Host())
	}
}

func TestTheAPIKeyIsNeverDrawnInTheClear(t *testing.T) {
	m := fillTypesense(placed(NewAdd()), "", "h", "", "topsecret-key")
	if v := ansi.Strip(m.View()); strings.Contains(v, "topsecret") || !strings.Contains(v, "•••••••••••••") {
		t.Errorf("masked while typing:\n%s", v)
	}
	e := NewEdit(0, connection.Typesense(connection.TypesenseSettings{Host: "h", APIKey: "topsecret-key"}))
	if strings.Contains(ansi.Strip(e.View()), "topsecret") || strings.Contains(e.View(), "topsecret") {
		t.Error("and when editing")
	}
	if e.APIKey() != "topsecret-key" {
		t.Error("but it is kept, so saving does not lose it")
	}
	_, cmd := e.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if save, ok := msgOf(cmd).(SaveMsg); !ok || asTypesense(t, save.Conn).APIKey != "topsecret-key" {
		t.Errorf("saving an edit without retyping the key: %v", msgOf(cmd))
	}
}

func TestEditingIsPrefilledAndCanBeRemoved(t *testing.T) {
	p := csvFile(t)
	m := placed(NewEdit(3, connection.File(p, "csv")))
	if m.Adding() || m.Kind() != "file" || m.Path() != p || m.Format() != "csv" {
		t.Errorf("prefilled: %q %q", m.Path(), m.Format())
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "Edit connection") || !strings.Contains(v, "Remove") || !strings.Contains(v, "◉ csv") {
		t.Errorf("edit form:\n%s", v)
	}
	_, cmd := click(m, target{kind: hitRemove})
	if got, ok := msgOf(cmd).(RemoveMsg); !ok || got.Index != 3 {
		t.Errorf("Remove asks to remove connection 3: %v", msgOf(cmd))
	}
	_, cmd = click(m, target{kind: hitSave})
	if got, ok := msgOf(cmd).(SaveMsg); !ok || got.Index != 3 {
		t.Errorf("Save replaces connection 3: %v", msgOf(cmd))
	}
	ts := placed(NewEdit(1, connection.Typesense(connection.TypesenseSettings{Name: "prod", Host: "h", Port: 443, Protocol: "https", APIKey: "k"})))
	if ts.Kind() != "typesense" || ts.Name() != "prod" || ts.Host() != "h" || ts.Port() != "443" || ts.Protocol() != "https" || ts.Focus() != rHost {
		t.Errorf("a Typesense edit is prefilled, focus on the host: %+v", ts)
	}
	if !strings.Contains(ansi.Strip(ts.View()), "◉ https") {
		t.Error("protocol drawn")
	}
}

func TestCancelEscapeAndClicksThatHitNothing(t *testing.T) {
	m := placed(NewAdd())
	_, cmd := click(m, target{kind: hitCancel})
	if msgOf(cmd) != (CancelMsg{}) {
		t.Error("Cancel cancels")
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape}); msgOf(cmd) != (HideMsg{}) {
		t.Error("esc hides the form, keeping what was typed")
	}
	x, y := pick(m, target{kind: hitCancel})
	for _, ev := range []tea.MouseClickMsg{
		{X: 0, Y: 0, Button: tea.MouseLeft}, {X: x, Y: y, Button: tea.MouseRight}, {X: x, Y: y + 1, Button: tea.MouseLeft},
	} {
		if _, cmd := m.Update(ev); cmd != nil {
			t.Errorf("%+v", ev)
		}
	}
}

func TestGeneratedRowsAreReadOnly(t *testing.T) {
	m := placed(NewEdit(0, connection.Generated(10, 3, 0)))
	v := ansi.Strip(m.View())
	if strings.Contains(v, "Save") || !strings.Contains(v, "Remove") || !strings.Contains(v, "Cancel") || !strings.Contains(v, "no settings to edit") {
		t.Errorf("read-only form:\n%s", v)
	}
	m = typeText(m, "abc")
	m = press(m, tea.KeyTab, 0)
	if m.Path() != "" || m.Focus() != rPath {
		t.Error("nothing can be typed or moved")
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil {
		t.Error("enter cannot save a read-only form")
	}
	if _, cmd := m.Update(tea.PasteMsg{Content: "x"}); cmd != nil || m.Path() != "" {
		t.Error("nor paste")
	}
}

func TestHoverRecoloursButtonsAndOptions(t *testing.T) {
	m := placed(NewEdit(0, connection.File(csvFile(t), "")))
	idle := m.View()
	for _, tg := range []target{{kind: hitRemove}, {kind: hitOption, row: rFormat, idx: 1}} {
		x, y := pick(m, tg)
		h, _ := m.Update(tea.MouseMotionMsg{X: x, Y: y})
		if h.View() == idle || ansi.Strip(h.View()) != ansi.Strip(idle) {
			t.Errorf("hovering %+v changes colour only", tg)
		}
	}
	// A row alone is not hover-coloured.
	x, y := pick(m, target{kind: hitRow, row: rPath})
	if h, _ := m.Update(tea.MouseMotionMsg{X: x, Y: y}); h.View() != idle {
		t.Error("only buttons and options light up")
	}
}

func TestAConnectionThatTakesItsKeyFromTheEnvironmentKeepsDoingSo(t *testing.T) {
	old := getenv
	getenv = func(k string) string {
		if k == "TS_KEY" {
			return "env-secret"
		}
		return ""
	}
	t.Cleanup(func() { getenv = old })
	src := connection.Typesense(connection.TypesenseSettings{Name: "ci", Host: "h", APIKey: "env-secret", APIKeyEnv: "TS_KEY"})
	m := placed(NewEdit(2, src))
	if m.APIKey() != "" || strings.Contains(ansi.Strip(m.View()), "env-secret") {
		t.Error("the secret is not put in the form")
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "from $TS_KEY") {
		t.Errorf("the field says where the key comes from:\n%s", v)
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	save, ok := msgOf(cmd).(SaveMsg)
	if !ok {
		t.Fatalf("%v (%q)", msgOf(cmd), m.Err())
	}
	s := asTypesense(t, save.Conn)
	if s.APIKeyEnv != "TS_KEY" || s.APIKey != "env-secret" {
		t.Errorf("saved without touching the key: it still points at the variable: %+v", s)
	}
	// Typing a key replaces the reference with that key.
	typed := clickT(m, target{kind: hitRow, row: rKey})
	typed = typeText(typed, "new-literal")
	_, cmd = typed.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	s = asTypesense(t, msgOf(cmd).(SaveMsg).Conn)
	if s.APIKeyEnv != "" || s.APIKey != "new-literal" {
		t.Errorf("a typed key takes over: %+v", s)
	}
	// The variable is gone: a clear message, and nothing is saved.
	getenv = func(string) string { return "" }
	m2, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || !strings.Contains(m2.Err(), "$TS_KEY is not set") {
		t.Errorf("%v %q", msgOf(cmd), m2.Err())
	}
}

func TestTheFormSaysWhereASavedConnectionGoes(t *testing.T) {
	m := clickT(placed(NewAdd()), target{kind: hitOption, row: rKind, idx: 1})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "adds it for this session only") {
		t.Errorf("no store: %s", v)
	}
	m.SetNote("~/.config/tql/config.toml")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "enter saves to ~/.config/tql/config.toml") {
		t.Errorf("with a store:\n%s", v)
	}
	long := strings.Repeat("a/", 40) + "config.toml"
	m.SetNote(long)
	for _, l := range strings.Split(m.View(), "\n") {
		if ansi.StringWidth(l) != 64 {
			t.Fatalf("a long path is cut to fit: %d", ansi.StringWidth(l))
		}
	}
	if f := NewAdd(); strings.Contains(ansi.Strip(f.View()), "saves to") {
		t.Error("a file is never saved: no note for the file kind")
	}
	e := m.WithError("could not save the settings")
	if !strings.Contains(ansi.Strip(e.View()), "could not save the settings") {
		t.Error("an error from the shell is shown")
	}
}

func fillPostgres(m Model, name, host, port, user, pass, db string) Model {
	m = clickT(m, target{kind: hitOption, row: rKind, idx: 2})
	m = clickT(m, target{kind: hitRow, row: rName})
	m = typeText(m, name)
	m = press(m, tea.KeyTab, 0)
	m = typeText(m, host)
	m = press(m, tea.KeyTab, 0)
	m = typeText(m, port)
	m = press(m, tea.KeyTab, 0)
	m = typeText(m, user)
	m = press(m, tea.KeyTab, 0)
	m = typeText(m, pass)
	m = press(m, tea.KeyTab, 0)
	return typeText(m, db)
}

func asPostgres(t *testing.T, c connection.Connection) connection.PostgresSettings {
	t.Helper()
	e, ok := c.(connection.PostgresEditable)
	if !ok {
		t.Fatalf("not a Postgres connection: %T", c)
	}
	return e.PostgresSettings()
}

func TestAddingAPostgresConnection(t *testing.T) {
	m := fillPostgres(placed(NewAdd()), "app", "db.example.com", "5433", "reader", "s3cret", "shop")
	if m.Kind() != "postgres" || m.Database() != "shop" || m.User() != "reader" || m.Port() != "5433" {
		t.Fatalf("fields: %q %q %q %q", m.Kind(), m.Database(), m.User(), m.Port())
	}
	if v := ansi.Strip(m.View()); strings.Contains(v, "s3cret") || !strings.Contains(v, "SSL mode") {
		t.Errorf("the password is dots, and the SSL row shows:\n%s", v)
	}
	m = clickT(m, target{kind: hitOption, row: rSSL, idx: 2})
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	save, ok := msgOf(cmd).(SaveMsg)
	if !ok {
		t.Fatalf("%v (%q)", msgOf(cmd), m.Err())
	}
	s := asPostgres(t, save.Conn)
	want := connection.PostgresSettings{Name: "app", Host: "db.example.com", Port: 5433, User: "reader", Password: "s3cret", Database: "shop", SSLMode: "require"}
	if s != want {
		t.Errorf("settings %+v, want %+v", s, want)
	}
	if connection.OneOff(save.Conn) || save.Conn.Kind() != connection.KindPostgres {
		t.Error("a saved connection")
	}
}

func TestPostgresFieldsAreChecked(t *testing.T) {
	for name, c := range map[string]struct{ host, port, db, want string }{
		"no host":   {"", "", "d", "host"},
		"url host":  {"postgres://x", "", "d", "without postgres://"},
		"bad port":  {"h", "99999", "d", "port"},
		"no db":     {"h", "", "", "database"},
		"user@host": {"u@h", "", "d", "without postgres://"},
	} {
		m := fillPostgres(placed(NewAdd()), "", c.host, c.port, "", "", c.db)
		m2, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd != nil || !strings.Contains(m2.Err(), c.want) {
			t.Errorf("%s: %v %q", name, msgOf(cmd), m2.Err())
		}
	}
}

func TestEditingAPostgresConnectionIsPrefilledAndKeepsItsPasswordReference(t *testing.T) {
	old := getenv
	getenv = func(k string) string {
		if k == "PGPW" {
			return "env-pw"
		}
		return ""
	}
	t.Cleanup(func() { getenv = old })
	src := connection.Postgres(connection.PostgresSettings{Name: "ci", Host: "h", User: "u", Password: "env-pw", PasswordEnv: "PGPW", Database: "d", SSLMode: "verify-ca"})
	m := placed(NewEdit(0, src))
	v := ansi.Strip(m.View())
	if m.Database() != "d" || m.User() != "u" || strings.Contains(v, "env-pw") || !strings.Contains(v, "from $PGPW") {
		t.Errorf("prefilled, the secret kept out:\n%s", v)
	}
	if m.SSLMode() != "verify-ca" {
		t.Errorf("a mode the form does not list is kept: %q", m.SSLMode())
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	save, ok := msgOf(cmd).(SaveMsg)
	if !ok {
		t.Fatalf("%v (%q)", msgOf(cmd), m.Err())
	}
	if s := asPostgres(t, save.Conn); s.PasswordEnv != "PGPW" || s.SSLMode != "verify-ca" {
		t.Errorf("saved still pointing at the variable: %+v", s)
	}
}

func TestAnSSHHostAddsTheTunnelRowsAndIsSavedWithEitherKind(t *testing.T) {
	m := fillTypesense(placed(NewAdd()), "dev", "127.0.0.1", "8108", "k")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "SSH host") || strings.Contains(v, "SSH user") {
		t.Errorf("only the host row until there is a host:\n%s", v)
	}
	m = clickT(m, target{kind: hitRow, row: rSSHHost})
	m = typeText(m, "horizon-dev")
	v := ansi.Strip(m.View())
	for _, want := range []string{"SSH user", "SSH port", "SSH key", "from the alias"} {
		if !strings.Contains(v, want) {
			t.Errorf("%q missing once a host is typed:\n%s", want, v)
		}
	}
	m = press(m, tea.KeyTab, 0)
	m = typeText(m, "me")
	m = press(m, tea.KeyTab, 0)
	m = typeText(m, "22x2") // digits only
	m = press(m, tea.KeyTab, 0)
	m = typeText(m, "~/.ssh/k")
	if h, u, p, k := m.SSH(); h != "horizon-dev" || u != "me" || p != "222" || k != "~/.ssh/k" {
		t.Fatalf("fields: %q %q %q %q", h, u, p, k)
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	save, ok := msgOf(cmd).(SaveMsg)
	if !ok {
		t.Fatalf("%v (%q)", msgOf(cmd), m.Err())
	}
	want := connection.SSHSettings{Host: "horizon-dev", User: "me", Port: 222, KeyFile: "~/.ssh/k"}
	if got := asTypesense(t, save.Conn).SSH; got != want {
		t.Errorf("typesense: %+v", got)
	}

	p := fillPostgres(placed(NewAdd()), "", "10.0.0.5", "", "", "", "d")
	p = clickT(p, target{kind: hitRow, row: rSSHHost})
	p = typeText(p, "bastion")
	_, cmd = p.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	save, ok = msgOf(cmd).(SaveMsg)
	if !ok || asPostgres(t, save.Conn).SSH != (connection.SSHSettings{Host: "bastion"}) {
		t.Errorf("postgres: %v (%q)", msgOf(cmd), p.Err())
	}

	// No host, no tunnel.
	plain := fillTypesense(placed(NewAdd()), "", "h", "", "k")
	_, cmd = plain.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s := asTypesense(t, msgOf(cmd).(SaveMsg).Conn); s.SSH.Enabled() {
		t.Errorf("a direct connection: %+v", s.SSH)
	}
}

func TestSSHFieldsAreCheckedAndEditingIsPrefilled(t *testing.T) {
	for name, c := range map[string]struct{ host, port, want string }{
		"user in host": {"me@bastion", "", "without ssh://"},
		"url":          {"ssh://bastion", "", "without ssh://"},
		"port":         {"bastion", "99999", "SSH port"},
	} {
		m := fillTypesense(placed(NewAdd()), "", "h", "", "k")
		m = clickT(m, target{kind: hitRow, row: rSSHHost})
		m = typeText(m, c.host)
		if c.port != "" {
			m = press(m, tea.KeyTab, 0)
			m = press(m, tea.KeyTab, 0)
			m = typeText(m, c.port)
		}
		m2, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd != nil || !strings.Contains(m2.Err(), c.want) {
			t.Errorf("%s: %v %q", name, msgOf(cmd), m2.Err())
		}
	}
	src := connection.Typesense(connection.TypesenseSettings{Name: "x", Host: "h", APIKey: "k", SSH: connection.SSHSettings{Host: "horizon-dev", User: "me"}})
	e := placed(NewEdit(0, src))
	if h, u, _, _ := e.SSH(); h != "horizon-dev" || u != "me" || !strings.Contains(ansi.Strip(e.View()), "SSH key") {
		t.Errorf("an edit shows the tunnel it has: %q %q", h, u)
	}
}
