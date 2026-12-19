package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/source/fake"
)

func TestCtrlEShowsTheStructureInPlaceAndBringsTheDataBack(t *testing.T) {
	h := start(t, fake.New(1000), 140, 40)
	h.key("j")
	before, _ := h.tab().Table().Active()
	h.wantNoText("Nullable")
	h.press('e', tea.ModCtrl)
	for _, want := range []string{"Columns", "Name", "Type", "Nullable", "Primary", "id", "8 columns"} {
		h.wantText(want)
	}
	if h.m.Bench().ActiveIndex() != 0 || len(h.m.Bench().Tabs()) != 1 {
		t.Error("the structure is the same tab, not a new one")
	}
	// Keys belong to the structure grid now, not to the data table behind it.
	h.key("j")
	h.key("j")
	if now, _ := h.tab().Table().Active(); now != before {
		t.Errorf("the data table did not move: %+v -> %+v", before, now)
	}
	h.press('e', tea.ModCtrl)
	h.wantNoText("Nullable")
	if now, _ := h.tab().Table().Active(); now != before {
		t.Errorf("the data is where it was left: %+v", now)
	}
}

func TestEscQAndTheFooterButtonAllGoBackToTheData(t *testing.T) {
	h := start(t, fake.New(1000), 140, 40)
	h.press('e', tea.ModCtrl)
	h.wantText("Nullable")
	h.key("esc")
	h.wantNoText("Nullable")

	h.press('e', tea.ModCtrl)
	h.key("q") // the pane that has the keyboard takes it, as the JSON viewer does
	if h.quit {
		t.Fatal("q leaves the structure; it does not quit")
	}
	h.wantNoText("Nullable")

	x, y := h.find("schema")
	h.click(x+1, y)
	h.wantText("Nullable")
	x, y = h.find("schema")
	h.click(x+1, y)
	h.wantNoText("Nullable")
	h.key("q")
	h.key("q") // the first only asks; the second quits
	if !h.quit {
		t.Error("q quits from the data")
	}
}

func TestTheStructureIsCopiedLikeData(t *testing.T) {
	h := start(t, fake.New(1000), 140, 40)
	h.press('e', tea.ModCtrl)
	h.key("Y")
	if !strings.Contains(h.bottomLine(), "copied row") {
		t.Errorf("the footer says what was copied: %q", h.bottomLine())
	}
}

// describer is a source whose structure can be made to fail.
type describer struct {
	*fake.Source
	err   error
	calls int
}

func (d *describer) Describe(ctx context.Context) (source.Structure, error) {
	d.calls++
	if d.err != nil {
		return source.Structure{}, d.err
	}
	return source.Structure{Sections: []source.Section{{
		Name: "Columns", Columns: []string{"Name", "Comment"},
		Rows: [][]source.Value{{{Text: "id"}, {Text: "the key"}}},
	}, {
		Name: "Relations", Columns: []string{"Name", "FK Table"},
		Rows: [][]source.Value{{{Text: "posts_author_fkey"}, {Text: "users"}}},
	}}}, nil
}

func TestASourcesOwnStructureIsShownAndAFailureCanBeRetried(t *testing.T) {
	d := &describer{Source: fake.New(100), err: errors.New("permission denied")}
	h := start(t, d, 140, 40)
	h.press('e', tea.ModCtrl)
	h.wantText("permission denied")
	h.wantText("r: retry")
	d.err = nil
	h.key("r")
	h.wantText("the key")
	h.wantText("Comment") // the source decides the headings
	h.wantNoText("Primary")
	if d.calls != 2 {
		t.Errorf("one try and one retry: %d", d.calls)
	}
	// Going back and forth does not ask again; r does.
	h.press('e', tea.ModCtrl)
	h.press('e', tea.ModCtrl)
	if d.calls != 2 {
		t.Errorf("the structure is kept: %d reads", d.calls)
	}
	h.key("r")
	if d.calls != 3 {
		t.Errorf("r reads it again: %d", d.calls)
	}
}

func TestTheHorizontalScrollbarSitsAboveTheFooterEvenWithFewRows(t *testing.T) {
	h := start(t, fake.New(3), 120, 30)
	g := h.geo()
	line := h.screen()[g.FooterY-1]
	if !strings.Contains(line, "▀") {
		t.Errorf("the scrollbar is the line above the footer: %q", line)
	}
	if rows := h.screen()[g.TableTop+4]; strings.Contains(rows, "▀") {
		t.Errorf("not riding under the last row: %q", rows)
	}
}

func TestNAndPCycleTheSectionsAndDoNotPageTheData(t *testing.T) {
	d := &describer{Source: fake.New(1000)}
	h := start(t, d, 140, 40)
	h.press('e', tea.ModCtrl)
	h.wantText("the key")
	h.wantText("Relations")
	h.key("n")
	h.wantText("posts_author_fkey")
	h.wantText("1 relation")
	h.key("n") // wraps round to the first
	h.wantText("the key")
	h.key("p") // and back round to the last
	h.wantText("posts_author_fkey")
	h.key("esc")
	if h.tab().Pager().Page != 0 {
		t.Errorf("n and p were the structure's, the data did not change page: %d", h.tab().Pager().Page)
	}
}
