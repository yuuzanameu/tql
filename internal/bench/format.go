package bench

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Formatting the query is done by an external program that reads the SQL on standard
// input and writes the formatted SQL on standard output (sqlfluff, pg_format, sql-formatter...),
// so tql carries no formatter of its own. It runs off the UI thread; the answer replaces
// the text only if the text is still what was sent.

// formatTimeout is how long a formatter may take.
const formatTimeout = 20 * time.Second

// defaultFormat is used when the settings file names no formatter.
var defaultFormat = []string{"sqlfluff", "format", "--disable-progress-bar", "--dialect", "{dialect}", "-"}

type formatDone struct {
	id            int
	before, after string
	save          bool // asked for with the key that saves too
	err           error
}

// SetFormatter sets the formatter command of a query tab (nil: the default).
func (t *Tab) SetFormatter(cmd []string) {
	if t.query != nil {
		t.query.format = append([]string(nil), cmd...)
	}
}

// dialectOf maps the highlighting lexer's name to the name formatters use.
func dialectOf(lang string) string {
	switch lang {
	case "postgresql", "postgres":
		return "postgres"
	case "mysql", "mariadb":
		return "mysql"
	case "sqlite", "sqlite3":
		return "sqlite"
	}
	return "ansi"
}

// formatArgs is the command with {dialect} filled in.
func formatArgs(cmd []string, lang string) []string {
	if len(cmd) == 0 {
		cmd = defaultFormat
	}
	out := make([]string, len(cmd))
	for i, a := range cmd {
		out[i] = strings.ReplaceAll(a, "{dialect}", dialectOf(lang))
	}
	return out
}

// formatQuery starts the formatter on the editor's text.
func (t *Tab) formatQuery(save bool) tea.Cmd {
	q := t.query
	text := q.editor.Value()
	if strings.TrimSpace(text) == "" {
		t.status = "nothing to format"
		return nil
	}
	args := formatArgs(q.format, q.lang)
	id := q.id
	t.status = "formatting with " + args[0] + "…"
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), formatTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Stdin = strings.NewReader(text)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			err = errors.New(args[0] + " did not answer in time")
		case errors.Is(err, exec.ErrNotFound):
			err = errors.New(args[0] + " not found: set command under [format] in the settings file")
		case err != nil:
			err = errors.New(firstLine(errb.String(), args[0]+" failed: "+err.Error()))
		case strings.TrimSpace(out.String()) == "":
			err = errors.New(args[0] + " returned nothing")
		}
		return formatDone{id: id, before: text, after: out.String(), save: save, err: err}
	}
}

// firstLine is the first non-empty line of s, or def.
func firstLine(s, def string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return def
}

// gotFormat applies a formatter's answer.
func (t *Tab) gotFormat(m formatDone) tea.Cmd {
	q := t.query
	if q == nil || m.id != q.id {
		return nil
	}
	switch {
	case m.err != nil:
		t.status = m.err.Error()
		if m.save && q.saved.Name != "" {
			t.status = "saved as typed · " + t.status
		}
	case q.editor.Value() != m.before:
		t.status = "the text changed while formatting: not applied"
	default:
		q.editor.Replace(m.after)
		t.status = "formatted"
		if m.save { // the file gets the formatted text too
			return saveRequest(q.id, true)
		}
	}
	return nil
}
