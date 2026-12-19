package app

import (
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/source/fake"
	"github.com/yuuzanameu/tql/internal/source/memory"
)

type previewCell struct {
	C  string `json:"c"`
	Fg string `json:"fg"`
	Bg string `json:"bg"`
	B  bool   `json:"b"`
}

func hexOf(c color.Color) string {
	if c == nil {
		return ""
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// TestPreview dumps the screen's cells so a script can draw an image of it:
//
//	TQL_PREVIEW=/path/out.json go test ./internal/app -run Preview
func TestPreview(t *testing.T) {
	out := os.Getenv("TQL_PREVIEW")
	if out == "" {
		t.Skip("set TQL_PREVIEW=out.json to dump the screen")
	}
	var h *harness
	if os.Getenv("TQL_PREVIEW_SOURCE") == "tree" { // several connections, one broken, one long
		dir := t.TempDir()
		bad := dir + "/broken.json"
		_ = os.WriteFile(bad, []byte(`{"not":"an array"}`), 0o644)
		names := make([]connection.Object, 30)
		for i := range names {
			names[i] = connection.Object{Name: fmt.Sprintf("collection_%02d", i), Count: (i + 1) * 137}
		}
		h = multi(t, 120, 30,
			connection.File("../../testdata/example.json", ""),
			connection.Generated(5_000_000, 0, 0),
			connection.File(bad, ""),
			&listing{name: "typesense prod", objs: names},
		)
		h.motion(8, 8) // hover a row
	} else if os.Getenv("TQL_PREVIEW_SOURCE") == "fake" { // a tall, wide, paginated table with both scrollbars
		fs := fake.New(5_000_000)
		fs.Cols = 14
		h = start(t, fs, 120, 30)
	} else {
		src, err := memory.Open("../../testdata/example.json", "")
		if err != nil {
			t.Fatal(err)
		}
		h = start(t, src, 120, 30)
	}
	switch os.Getenv("TQL_PREVIEW_STATE") {
	case "modal":
		h.key("?")
	case "tooltip":
		h.motion(1, 5) // hover the Connections item
	case "collapsed":
		h.collapseSidebar()
		h.motion(1, 27) // and the toggle
	case "focused":
		h.click(10, 10)  // the sidebar has focus
		h.motion(31, 10) // pointer on the divider
	}
	c := lipgloss.NewCanvas(120, 30)
	c.Compose(lipgloss.NewLayer(h.m.View().Content))
	rows := make([][]previewCell, 30)
	for y := range rows {
		for x := 0; x < 120; x++ {
			cell := c.CellAt(x, y)
			pc := previewCell{C: " "}
			if cell != nil {
				if cell.Content != "" {
					pc.C = cell.Content
				}
				pc.Fg, pc.Bg = hexOf(cell.Style.Fg), hexOf(cell.Style.Bg)
				pc.B = cell.Style.Attrs&1 != 0
			}
			rows[y] = append(rows[y], pc)
		}
	}
	data, _ := json.Marshal(rows)
	if err := os.WriteFile(out, data, 0o644); err != nil {
		t.Fatal(err)
	}
}
