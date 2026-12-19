package bench

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/table"
)

// absRow turns one of the table's row indexes into a row of the data window: on a
// paginated source the table shows one page, so its row 0 is the page's first.
func (t *Tab) absRow(rel int) int {
	if src, ok := t.filter.Source(rel); ok { // the table may be showing a filtered view
		rel = src
	}
	if t.slice != nil {
		return t.pager.Start() + rel
	}
	return rel
}

// column returns the schema column at table column i.
func (t *Tab) column(i int) source.Column {
	if i >= 0 && i < len(t.schema.Columns) {
		return t.schema.Columns[i]
	}
	return source.Column{}
}

func marshal(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // < and & stay as they are: this is for pasting, not for a web page
	if err := enc.Encode(v); err != nil {
		return `null`
	}
	return strings.TrimRight(b.String(), "\n")
}

// jsonValue is one value as JSON, as typed as the source allows: NULL is null,
// nested values keep their structure, a number column gives numbers and a bool
// column gives booleans, and everything else is a string.
func jsonValue(v source.Value, kind source.Kind) string {
	switch {
	case v.Null:
		return "null"
	case v.Raw != nil:
		return marshal(v.Raw)
	}
	text := strings.TrimSpace(v.Text)
	switch kind {
	case source.KindNumber:
		if json.Valid([]byte(text)) && text != "" && (text[0] == '-' || text[0] >= '0' && text[0] <= '9') {
			return text // exactly as written, so big and precise numbers survive
		}
	case source.KindBool:
		switch strings.ToLower(text) {
		case "true":
			return "true"
		case "false":
			return "false"
		}
	}
	return marshal(v.Text)
}

// object writes the columns cols of one row as a JSON object, its lines indented
// by pad (the object's own braces by pad, its fields by pad plus two spaces).
func (t *Tab) object(vals []source.Value, cols [2]int, pad string) string {
	var b strings.Builder
	b.WriteString("{\n")
	first := true
	for c := cols[0]; c <= cols[1] && c < len(vals); c++ {
		if !first {
			b.WriteString(",\n")
		}
		first = false
		col := t.column(c)
		b.WriteString(pad + "  " + marshal(col.Name) + ": " + jsonValue(vals[c], col.Kind))
	}
	b.WriteString("\n" + pad + "}")
	return b.String()
}

// cellText is what y copies for one cell: its text as shown (NULL as null), or
// the JSON of a nested value.
func (t *Tab) cellText(v source.Value) string {
	switch {
	case v.Null:
		return "null"
	case v.Raw != nil:
		if _, isString := v.Raw.(string); !isString {
			return marshal(v.Raw)
		}
	}
	return v.Text
}

// yank turns what the table asked to copy into text, puts it on the clipboard
// (through the terminal, so it works over ssh) and says so in the footer.
func (t *Tab) yank(msg table.YankMsg) tea.Cmd {
	var text, what string
	missing := 0
	switch msg.Kind {
	case table.YankCell:
		vals, ok := t.win.Values(t.absRow(msg.Rows[0]))
		if !ok || msg.Cols[0] >= len(vals) {
			t.status = "nothing to copy: the row has not loaded"
			return nil
		}
		text, what = t.cellText(vals[msg.Cols[0]]), "cell"
	case table.YankRow:
		vals, ok := t.win.Values(t.absRow(msg.Rows[0]))
		if !ok {
			t.status = "nothing to copy: the row has not loaded"
			return nil
		}
		text, what = t.object(vals, msg.Cols, ""), "row"
	default:
		var objs []string
		for r := msg.Rows[0]; r <= msg.Rows[1]; r++ {
			vals, ok := t.win.Values(t.absRow(r))
			if !ok {
				missing++
				continue
			}
			objs = append(objs, "  "+t.object(vals, msg.Cols, "  "))
		}
		if len(objs) == 0 {
			t.status = "nothing to copy: the rows have not loaded"
			return nil
		}
		text = "[\n" + strings.Join(objs, ",\n") + "\n]"
		cols := msg.Cols[1] - msg.Cols[0] + 1
		what = fmt.Sprintf("%s × %s", plural(len(objs), "row"), plural(cols, "column"))
	}
	t.status = "copied " + what
	if missing > 0 {
		t.status += fmt.Sprintf(" (%d not loaded)", missing)
	}
	return tea.SetClipboard(text)
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
