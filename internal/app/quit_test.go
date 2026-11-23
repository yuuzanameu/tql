package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tql/internal/source/fake"
)

func TestOneQAsksAndTwoQuit(t *testing.T) {
	h := start(t, fake.New(100), 120, 30)
	h.key("q")
	if h.quit {
		t.Fatal("a single q must not quit")
	}
	if !strings.Contains(h.bottomLine(), "press q again to quit") {
		t.Errorf("the footer asks: %q", h.bottomLine())
	}
	h.key("q")
	if !h.quit {
		t.Error("the second q quits")
	}
}

func TestAnyOtherKeyOrAClickAnswersNo(t *testing.T) {
	h := start(t, fake.New(100), 120, 30)
	h.key("q")
	h.key("j") // an ordinary key: the question goes away, and the key does its work
	if strings.Contains(h.bottomLine(), "press q again") {
		t.Errorf("the question is gone: %q", h.bottomLine())
	}
	if h.tab().Table().SelectedRowIndex() != 1 {
		t.Error("the key that cancelled still did its job")
	}
	h.key("q")
	if h.quit {
		t.Fatal("asking again starts over: one q is still only a question")
	}
	g := h.geo()
	h.click(g.TableX+5, g.TableTop+3)
	if strings.Contains(h.bottomLine(), "press q again") {
		t.Error("a click answers no too")
	}
	h.key("q")
	if h.quit {
		t.Error("after a click it asks again")
	}
}

func TestTheQuestionIsAskedWithNothingOpenToo(t *testing.T) {
	h := multi(t, 120, 30)
	h.key("q")
	if h.quit || !strings.Contains(h.bottomLine(), "press q again") {
		t.Errorf("an empty bench asks as well: %q", h.bottomLine())
	}
	h.key("q")
	if !h.quit {
		t.Error("and quits on the second")
	}
}

func TestQStillClosesTheViewerAndTheStructureWithOneKey(t *testing.T) {
	h := multi(t, 140, 30, jsonRows(t)...)
	h.press('o', tea.ModCtrl)
	h.key("q")
	if h.quit || h.m.Bench().ViewerOpen() {
		t.Error("q closes the viewer, no question")
	}
	h.key("q")
	if h.quit {
		t.Error("that was only the question")
	}
}

func TestDebugKeysShowsEachKeyInTheFooter(t *testing.T) {
	h := start(t, fake.New(100), 160, 30)
	h.m.debugKeys = true
	h.deliver(tea.KeyPressMsg{Code: '4', Text: "4", Mod: tea.ModShift})
	line := h.bottomLine()
	for _, want := range []string{"key:", `Code='4'`, `Text="4"`, "Mod=1", `=>  "$"`} {
		if !strings.Contains(line, want) {
			t.Errorf("%q missing from %q", want, line)
		}
	}
	h.key("q")
	if !strings.Contains(h.bottomLine(), "press q again") {
		t.Errorf("the quit question still wins: %q", h.bottomLine())
	}
}
