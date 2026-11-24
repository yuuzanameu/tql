package editor

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"
)

func comp(text string) *Model {
	m := ed(text)
	m.mode = Insert
	m.SetCompletion(true)
	return m
}

func items(m *Model) []string {
	var out []string
	for _, it := range m.comp.items {
		out = append(out, it.text)
	}
	return out
}

func TestPopupOpensWhileTypingAndShowsKeywordsFirst(t *testing.T) {
	m := comp("")
	feed(m, "sel")
	if !m.Completing() || items(m)[0] != "select" {
		t.Fatalf("typing opens it: %v", items(m))
	}
	feed(m, "<bs><bs><bs>")
	if m.Completing() {
		t.Error("an empty word closes it")
	}
	feed(m, "fr ")
	if m.Completing() {
		t.Error("a space closes it")
	}
}

func TestEnterConfirmsTheFirstItemEvenIfNoneWasChosen(t *testing.T) {
	m := comp("")
	feed(m, "sele<enter>")
	if m.Value() != "select" {
		t.Errorf("enter confirmed the first item: %q", m.Value())
	}
	feed(m, "<enter>")
	if m.Value() != "select\n" {
		t.Errorf("with the popup closed enter is a newline: %q", m.Value())
	}
}

func TestCtrlNAndCtrlPCycleAndWrap(t *testing.T) {
	m := comp("")
	feed(m, "in")
	got := items(m)
	if len(got) < 3 {
		t.Fatalf("several words start with in: %v", got)
	}
	feed(m, "<c-n>")
	if m.comp.sel != 1 {
		t.Errorf("ctrl+n moves down: %d", m.comp.sel)
	}
	feed(m, "<c-p><c-p>")
	if m.comp.sel != len(got)-1 {
		t.Errorf("ctrl+p from the top wraps to the end: %d", m.comp.sel)
	}
	feed(m, "<c-n><c-n><enter>")
	if m.Value() != got[1] {
		t.Errorf("enter takes the chosen one: %q, want %q", m.Value(), got[1])
	}
}

func TestBufferWordsAndTheWordBeingTypedAreHandledRight(t *testing.T) {
	m := comp("select customer_id from orders;\n")
	feed(m, "<esc>Gicus")
	if !m.Completing() || !contains(items(m), "customer_id") {
		t.Fatalf("a word from the buffer: %v", items(m))
	}
	for _, it := range m.comp.items {
		if it.text == "cus" {
			t.Error("the word being typed is not offered")
		}
	}
	if kind := m.comp.items[0].kind; kind != "word" {
		t.Errorf("kind: %q", kind)
	}
}

func TestSuppliedTablesAndColumnsComeAfterKeywordsAndWords(t *testing.T) {
	m := comp("")
	m.SetCandidates([]Candidate{{"users", "table"}, {"user_id", "column"}, {"public.users", "table"}})
	feed(m, "use")
	got := items(m)
	if len(got) != 2 || got[0] != "users" || got[1] != "user_id" {
		t.Errorf("tables, then columns: %v", got)
	}
	feed(m, "<bs><bs><bs>pub")
	if g := items(m); len(g) != 1 || g[0] != "public.users" {
		t.Errorf("qualified names match by their schema: %v", g)
	}
}

func TestKeywordsFollowTheCaseTypedAndDuplicatesAreDropped(t *testing.T) {
	m := comp("")
	feed(m, "SEL")
	if items(m)[0] != "SELECT" {
		t.Errorf("upper case in, upper case out: %v", items(m))
	}
	m = comp("")
	m.SetCandidates([]Candidate{{"Select", "column"}})
	feed(m, "sel")
	if n := len(items(m)); n != 1 {
		t.Errorf("one entry per word whatever the case: %v", items(m))
	}
}

func TestTabAsksForThePopupOnlyAfterAWord(t *testing.T) {
	m := comp("")
	m.SetCandidates([]Candidate{{"orders", "table"}})
	feed(m, "select o")
	m.comp.open = false // dismissed
	feed(m, "<tab>")
	if !m.Completing() {
		t.Fatal("tab opens it after a word")
	}
	feed(m, "<tab>")
	if m.Completing() || !strings.HasSuffix(m.Value(), "offset") {
		t.Errorf("tab with it open accepts the item, like enter: %q", m.Value())
	}
	m = comp("")
	feed(m, "<tab>")
	if m.Completing() || m.Value() != "    " {
		t.Errorf("elsewhere tab indents: %q", m.Value())
	}
}

func TestEscClosesThePopupAndLeavesInsert(t *testing.T) {
	m := comp("")
	feed(m, "sel<esc>")
	if m.Completing() || m.mode != Normal {
		t.Error("esc closes it and goes to Normal")
	}
}

func TestACompletionIsOneUndoWithTheTypedWord(t *testing.T) {
	m := comp("")
	feed(m, "<esc>isele<enter><esc>u")
	if m.Value() != "" {
		t.Errorf("the whole Insert session is one undo: %q", m.Value())
	}
}

func TestPopupIsDrawnOverTheRowsBelowTheWord(t *testing.T) {
	m := comp("")
	m.SetSize(40, 8)
	m.SetFocused(true)
	feed(m, "sel")
	view := m.View()
	if !strings.Contains(ansi.Strip(view), "select") || !strings.Contains(ansi.Strip(view), "keyword") {
		t.Errorf("the popup shows the item and its kind:\n%s", ansi.Strip(view))
	}
	if n := len(strings.Split(view, "\n")); n != 8 {
		t.Errorf("the view keeps its height: %d", n)
	}
	feed(m, "<esc>")
	if strings.Contains(ansi.Strip(m.View()), "keyword") {
		t.Error("gone with the popup")
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestCtrlNInInsertModeOpensThePopupAndIsAlwaysTheEditors(t *testing.T) {
	m := comp("")
	feed(m, "sel ")
	if m.Completing() {
		t.Fatal("closed after a space")
	}
	if !m.WantsKey(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl}) {
		t.Error("the app must leave ctrl+n to the editor in Insert mode")
	}
	feed(m, "<c-n>")
	if !m.Completing() {
		t.Error("ctrl+n asks for the popup, as in Vim")
	}
	feed(m, "<esc>")
	if m.WantsKey(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl}) {
		t.Error("in Normal mode ctrl+n is the app's again")
	}
}
