package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/yuuzanameu/tql/internal/connection"
)

// Store writes saved connections back to the settings file.
//
// It edits the file as text, touching only the [[connection]] tables it is asked to
// add, replace or remove: comments, the [keys.*] tables and everything else are left
// exactly as they were (a library that parsed and re-wrote the file would lose the
// comments). It keeps a copy of the file it replaces as <file>.bak, writes through a
// temporary file and a rename so that a crash never leaves half a file, follows a
// symlinked file to where it points (so a dotfiles setup keeps working) and checks
// that what it wrote reads back as exactly the connections and keys it meant to
// leave. If the file is in a shape it cannot edit safely it says so and writes
// nothing.
type Store struct {
	Path string
}

// Add appends a connection.
func (s Store) Add(c connection.Settings) error {
	return s.edit(func(t *text) error {
		t.append(render(c))
		return nil
	})
}

// Replace rewrites the connection currently called oldName: its table keeps its place
// and the comment lines above it. One that is not in the file is appended.
func (s Store) Replace(oldName string, c connection.Settings) error {
	return s.edit(func(t *text) error {
		i := t.find(oldName)
		if i < 0 {
			t.append(render(c))
			return nil
		}
		t.replace(i, render(c))
		return nil
	})
}

// Remove deletes the connection called name, with the comment lines directly above
// it. A connection that is not in the file is not an error.
func (s Store) Remove(name string) error {
	return s.edit(func(t *text) error {
		if i := t.find(name); i >= 0 {
			t.remove(i)
		}
		return nil
	})
}

// WriteKeys puts the given [keys.*] tables (as keymap.Map.TOML prints them) in the file,
// replacing every [keys.*] table already there, so that the file's key settings are
// exactly those: the way to bring them up to date with the program's defaults. The first
// existing table's place is where the new ones go; comments and everything else in the
// file stay. The previous file is kept as <file>.bak.
func (s Store) WriteKeys(tables string) error {
	return s.editWith(true, func(t *text, c Config) error {
		spans := t.keyTables()
		if c.Keys != nil && len(spans) == 0 {
			return errors.New("its key settings are not written as [keys.*] tables, which tql cannot replace in place; edit them by hand")
		}
		if len(spans) == 0 {
			t.appendRaw(tables)
		} else {
			t.replaceKeyTables(spans, tables)
		}
		if !t.mentionsFormat() {
			t.appendRaw(formatExample)
		}
		return nil
	})
}

// formatExample is written (commented out) by WriteKeys when the file never mentions
// [format], so that the setting can be found by reading the file.
const formatExample = `# The formatter for the query editor (ctrl+s, or space f in Normal mode): a program that
# reads SQL on stdin and writes it on stdout. {dialect} becomes postgres, mysql, sqlite
# or ansi from the connection. This is the default; uncomment to change it.
# [format]
# command = ["sqlfluff", "format", "--disable-progress-bar", "--dialect", "{dialect}", "-"]`

var formatHeader = regexp.MustCompile(`^\s*#?\s*\[\s*format\s*\]`)

// mentionsFormat reports whether the file has a [format] table, live or commented out.
func (t *text) mentionsFormat() bool {
	for _, l := range t.lines {
		if formatHeader.MatchString(l) {
			return true
		}
	}
	return false
}

// ---- the file as lines ----------------------------------------------------------------

// A line that opens a table, of any kind: [keys.table], [[connection]].
var tableHeader = regexp.MustCompile(`^\s*\[\[?\s*[A-Za-z0-9_-]+(\s*\.\s*[A-Za-z0-9_-]+)*\s*\]\]?\s*(#.*)?$`)
var connectionHeader = regexp.MustCompile(`^\s*\[\[\s*connection\s*\]\]\s*(#.*)?$`)

// span is where a [[connection]] table sits: lines [start, end) of the file, from the
// comment lines directly above its header to its last line of settings. Blank lines
// and comments after that last setting are not part of it (a comment there describes
// what follows, or the end of the file), so they are never lost with it.
type span struct{ start, end, header int }

type text struct {
	lines []string
	spans []span
}

func isComment(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "#") }

func parseText(s string) *text {
	t := &text{lines: strings.Split(s, "\n")}
	for i, l := range t.lines {
		if !connectionHeader.MatchString(l) {
			continue
		}
		start := i
		for start > 0 && isComment(t.lines[start-1]) {
			start--
		}
		next := i + 1
		for next < len(t.lines) && !tableHeader.MatchString(t.lines[next]) {
			next++
		}
		last := i
		for j := i + 1; j < next; j++ {
			if strings.TrimSpace(t.lines[j]) != "" && !isComment(t.lines[j]) {
				last = j
			}
		}
		t.spans = append(t.spans, span{start: start, end: last + 1, header: i})
	}
	return t
}

// find returns the index of the table whose connection is called name, or -1.
func (t *text) find(name string) int {
	for i, sp := range t.spans {
		var one struct {
			Connection []Connection `toml:"connection"`
		}
		src := strings.Join(t.lines[sp.header:sp.end], "\n")
		if _, err := toml.Decode(src, &one); err != nil || len(one.Connection) != 1 {
			continue
		}
		if one.Connection[0].displayName() == name {
			return i
		}
	}
	return -1
}

// A line that opens a [keys] or [keys.context] table.
var keysHeader = regexp.MustCompile(`^\s*\[\s*keys\s*(\.\s*[A-Za-z0-9_-]+\s*)?\]\s*(#.*)?$`)

// keyTables finds the [keys.*] tables: each runs from its header to its last setting
// (blank lines and comments after that belong to what follows).
func (t *text) keyTables() []span {
	var out []span
	for i, l := range t.lines {
		if !keysHeader.MatchString(l) {
			continue
		}
		next := i + 1
		for next < len(t.lines) && !tableHeader.MatchString(t.lines[next]) {
			next++
		}
		last := i
		for j := i + 1; j < next; j++ {
			if strings.TrimSpace(t.lines[j]) != "" && !isComment(t.lines[j]) {
				last = j
			}
		}
		out = append(out, span{start: i, end: last + 1, header: i})
	}
	return out
}

// replaceKeyTables takes every key table out and puts the new ones where the first was.
func (t *text) replaceKeyTables(spans []span, tables string) {
	fresh := strings.Split(strings.TrimRight(tables, "\n"), "\n")
	var out []string
	at := 0
	for i, sp := range spans {
		out = append(out, t.lines[at:sp.start]...)
		if i == 0 {
			out = append(out, fresh...)
		} else if n := len(out); n > 0 && strings.TrimSpace(out[n-1]) == "" && sp.end < len(t.lines) && strings.TrimSpace(t.lines[sp.end]) == "" {
			out = out[:n-1] // do not leave a doubled blank line where a table was
		}
		at = sp.end
	}
	out = append(out, t.lines[at:]...)
	t.reset(out)
}

func (t *text) body() string { return strings.Join(t.lines, "\n") }

// replace puts new lines where table i was, keeping the comment lines above it.
func (t *text) replace(i int, rendered []string) {
	sp := t.spans[i]
	out := append([]string(nil), t.lines[:sp.header]...)
	out = append(out, rendered...)
	out = append(out, t.lines[sp.end:]...)
	t.reset(out)
}

// remove deletes table i with its comment lines, and one blank line so that the
// gap it leaves is not wider than the others.
func (t *text) remove(i int) {
	sp := t.spans[i]
	end := sp.end
	if end < len(t.lines) && strings.TrimSpace(t.lines[end]) == "" && (sp.start == 0 || strings.TrimSpace(t.lines[sp.start-1]) == "") {
		end++
	}
	out := append([]string(nil), t.lines[:sp.start]...)
	out = append(out, t.lines[end:]...)
	t.reset(out)
}

// append adds a table at the end, after a blank line.
func (t *text) append(rendered []string) {
	lines := t.lines
	// the text ends with a newline, which split shows as an empty last element
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	out := append([]string(nil), lines...)
	if len(out) > 0 {
		out = append(out, "")
	}
	out = append(out, rendered...)
	out = append(out, "") // the file's final newline
	t.reset(out)
}

// appendRaw adds text at the end, after a blank line.
func (t *text) appendRaw(block string) {
	lines := t.lines
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	out := append([]string(nil), lines...)
	if len(out) > 0 {
		out = append(out, "")
	}
	out = append(out, strings.Split(strings.TrimRight(block, "\n"), "\n")...)
	out = append(out, "")
	t.reset(out)
}

func (t *text) reset(lines []string) {
	n := parseText(strings.Join(lines, "\n"))
	t.lines, t.spans = n.lines, n.spans
}

// ---- writing a table ------------------------------------------------------------------------

func quote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a JSON string is a valid TOML basic string
	return strings.TrimRight(b.String(), "\n")
}

// render writes a connection as a [[connection]] table.
func render(set connection.Settings) []string {
	if p, ok := set.(connection.PostgresSettings); ok {
		return renderPostgres(p)
	}
	c := set.(connection.TypesenseSettings)
	lines := []string{"[[connection]]"}
	if c.Name != "" {
		lines = append(lines, "name = "+quote(c.Name))
	}
	lines = append(lines, `kind = "typesense"`, "host = "+quote(c.Host))
	if c.Port != 0 {
		lines = append(lines, "port = "+strconv.Itoa(c.Port))
	}
	if c.Protocol != "" && c.Protocol != "http" {
		lines = append(lines, "protocol = "+quote(c.Protocol))
	}
	if c.Path != "" {
		lines = append(lines, "path = "+quote(c.Path))
	}
	if c.APIKeyEnv != "" {
		lines = append(lines, "api_key_env = "+quote(c.APIKeyEnv))
	} else {
		lines = append(lines, "api_key = "+quote(c.APIKey))
	}
	if len(c.Collections) > 0 {
		items := make([]string, len(c.Collections))
		for i, n := range c.Collections {
			items[i] = quote(n)
		}
		lines = append(lines, "collections = ["+strings.Join(items, ", ")+"]")
	}
	return append(lines, renderSSH(c.SSH)...)
}

func renderPostgres(c connection.PostgresSettings) []string {
	lines := []string{"[[connection]]"}
	if c.Name != "" {
		lines = append(lines, "name = "+quote(c.Name))
	}
	lines = append(lines, `kind = "postgres"`, "host = "+quote(c.Host))
	if c.Port != 0 {
		lines = append(lines, "port = "+strconv.Itoa(c.Port))
	}
	if c.User != "" {
		lines = append(lines, "user = "+quote(c.User))
	}
	switch {
	case c.PasswordEnv != "":
		lines = append(lines, "password_env = "+quote(c.PasswordEnv))
	case c.Password != "":
		lines = append(lines, "password = "+quote(c.Password))
	}
	lines = append(lines, "database = "+quote(c.Database))
	if c.SSLMode != "" {
		lines = append(lines, "sslmode = "+quote(c.SSLMode))
	}
	return append(lines, renderSSH(c.SSH)...)
}

func renderSSH(s connection.SSHSettings) []string {
	if !s.Enabled() {
		return nil
	}
	lines := []string{"ssh = " + quote(s.Host)}
	if s.User != "" {
		lines = append(lines, "ssh_user = "+quote(s.User))
	}
	if s.Port != 0 {
		lines = append(lines, "ssh_port = "+strconv.Itoa(s.Port))
	}
	if s.KeyFile != "" {
		lines = append(lines, "ssh_key = "+quote(s.KeyFile))
	}
	return lines
}

// ---- the edit ---------------------------------------------------------------------------------------

// anyEnv resolves every api_key_env, so that a file can be checked for its shape
// without caring whether the variables happen to be set right now.
func anyEnv(string) string { return "x" }

// edit reads the file, applies fn to its text, checks the result and writes it.
func (s Store) edit(fn func(*text) error) error {
	return s.editWith(false, func(t *text, _ Config) error { return fn(t) })
}

func (s Store) editWith(keysMayChange bool, fn func(*text, Config) error) error {
	if s.Path == "" {
		return errors.New("there is nowhere to save settings (no config location)")
	}
	path, err := filepath.EvalSymlinks(s.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", s.Path, unwrapPath(err))
	}
	if err != nil { // not there yet: it will be made where it would be
		path = s.Path
	}
	original, mode, exists, err := readFile(path)
	if err != nil {
		return err
	}
	before, err := Parse(original, anyEnv)
	if err != nil {
		return fmt.Errorf("%s: it has a problem tql would not make worse: %w", path, err)
	}
	t := parseText(original)
	if len(t.spans) != len(before.Entries) {
		return fmt.Errorf("%s: it defines connections in a form tql cannot edit in place (%d tables found for %d connections); edit it by hand", path, len(t.spans), len(before.Entries))
	}
	if err := fn(t, before); err != nil {
		return err
	}
	updated := t.body()
	if updated == original {
		return nil
	}
	// What was written must read back as the connections that were meant, and the keys
	// untouched.
	after, err := Parse(updated, anyEnv)
	if err != nil {
		return fmt.Errorf("%s: the result would not read back (%w); nothing was written", path, err)
	}
	if !keysMayChange && !reflect.DeepEqual(before.Keys, after.Keys) {
		return fmt.Errorf("%s: the edit would have changed the key settings; nothing was written", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("%s: %w", path, unwrapPath(err))
	}
	if exists {
		if err := os.WriteFile(path+".bak", []byte(original), mode); err != nil {
			return fmt.Errorf("%s: could not keep a backup: %w", path, unwrapPath(err))
		}
	}
	return writeAtomically(path, []byte(updated), mode)
}

// readFile returns the file's text and permissions; a missing file is empty text.
func readFile(path string) (content string, mode fs.FileMode, exists bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", 0o600, false, nil
	}
	if err != nil {
		return "", 0, false, fmt.Errorf("%s: %w", path, unwrapPath(err))
	}
	mode = 0o600
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	return string(data), mode, true, nil
}

// writeAtomically writes data beside path and renames it into place.
func writeAtomically(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("%s: %w", path, unwrapPath(err))
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		cleanup()
		return fmt.Errorf("%s: %w", path, unwrapPath(err))
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		cleanup()
		return fmt.Errorf("%s: %w", path, unwrapPath(err))
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		cleanup()
		return fmt.Errorf("%s: %w", path, unwrapPath(err))
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("%s: %w", path, unwrapPath(err))
	}
	if err := os.Rename(name, path); err != nil {
		cleanup()
		return fmt.Errorf("%s: %w", path, unwrapPath(err))
	}
	return nil
}

var queriesSetting = regexp.MustCompile(`^\s*queries\s*=`)

// SetQueries writes which pool of saved queries the file's workspace uses.
func (s Store) SetQueries(pool string) error {
	return s.edit(func(t *text) error {
		line := "queries = " + quote(pool)
		// It is a setting of the file as a whole, so it goes above the first table.
		first := 0
		for first < len(t.lines) && !tableHeader.MatchString(t.lines[first]) {
			if queriesSetting.MatchString(t.lines[first]) {
				lines := append([]string(nil), t.lines...)
				lines[first] = line
				t.reset(lines)
				return nil
			}
			first++
		}
		at := first
		if at < len(t.lines) { // above the comments that describe that table
			for at > 0 && isComment(t.lines[at-1]) {
				at--
			}
		} else {
			for at > 0 && strings.TrimSpace(t.lines[at-1]) == "" {
				at--
			}
		}
		out := append([]string(nil), t.lines[:at]...)
		if at > 0 && strings.TrimSpace(out[at-1]) != "" {
			out = append(out, "")
		}
		out = append(out, line)
		switch {
		case at >= len(t.lines):
			out = append(out, "")
		case strings.TrimSpace(t.lines[at]) != "":
			out = append(out, "")
		}
		t.reset(append(out, t.lines[at:]...))
		return nil
	})
}
