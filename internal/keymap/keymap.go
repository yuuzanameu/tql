// Package keymap is the list of everything tql does from the keyboard, the keys
// each action has by default, and the rules for changing them from the settings
// file. Components ask it "is this key press that action?" and never compare key
// names themselves, so rebinding an action rebinds it everywhere, including in the
// help box.
//
// Actions belong to a context, which is where they work: the shell (anywhere), the
// table, the JSON viewer, the sidebar's tree and the Connections list. In the file
// they are tables named for their context:
//
//	[keys.table]
//	page_next = "n"
//	up = ["up", "k"]        # several keys
//	retry = []              # no key: unbound
//
//	[keys.shell]
//	next_tab = "] b"        # a chord: two keys one after the other
//
// A key is written as Bubble Tea names it: a letter ("g", "G"), a named key ("up",
// "enter", "tab", "backspace", "space", "pgdown", "f5", ...) or either with modifiers
// joined by "+" ("ctrl+w", "alt+left", "shift+up"). Esc is not configurable: it
// cancels, goes back and clears, everywhere (ctrl+[ and ctrl+c are esc as well).
package keymap

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// Context is where an action works.
type Context string

const (
	Shell       Context = "shell"       // anywhere, ahead of everything else
	Table       Context = "table"       // the table has the keyboard
	Viewer      Context = "viewer"      // the JSON viewer has it
	Schema      Context = "schema"      // the structure view has it
	Query       Context = "query"       // a query tab has the keyboard
	Sidebar     Context = "sidebar"     // the Tables tree has it
	Connections Context = "connections" // the Connections list has it
	Saved       Context = "saved"       // the list of saved queries has it
)

// Contexts lists them in the order they are documented.
var Contexts = []Context{Shell, Table, Viewer, Schema, Query, Sidebar, Connections, Saved}

// Spec describes one action.
type Spec struct {
	ID    string // "context.name", the name used in the file and in code
	Keys  []string
	Desc  string
	Chord bool   // takes a two-key chord ("] b") rather than single keys
	Scope string // the keys it may not share with others; defaults to its context
}

func (s Spec) context() Context { return Context(s.ID[:strings.IndexByte(s.ID, '.')]) }
func (s Spec) name() string     { return s.ID[strings.IndexByte(s.ID, '.')+1:] }

func (s Spec) scope() string {
	if s.Scope != "" {
		return s.Scope
	}
	return string(s.context())
}

// The actions.
const (
	Quit           = "shell.quit"
	SavedRename    = "saved.rename"
	SavedDelete    = "saved.delete"
	Help           = "shell.help"
	FocusSidebar   = "shell.focus_sidebar"
	FocusBench     = "shell.focus_bench"
	CloseTab       = "shell.close_tab"
	ToggleSidebar  = "shell.toggle_sidebar"
	GrowPane       = "shell.grow_pane"
	ShrinkPane     = "shell.shrink_pane"
	ResetPane      = "shell.reset_pane"
	NewConnection  = "shell.new_connection"
	ToggleViewer   = "shell.toggle_viewer"
	ToggleSchema   = "shell.toggle_schema"
	NewQuery       = "shell.new_query"
	Home           = "shell.home"
	NextWorkbench  = "shell.next_workbench"
	PrevWorkbench  = "shell.prev_workbench"
	JumpWorkbench  = "shell.jump_workbench"
	CloseWorkbench = "shell.close_workbench"
	Databases      = "shell.databases"
	Workspaces     = "shell.workspaces"
	Queries        = "shell.queries"
	NextTab        = "shell.next_tab"
	PrevTab        = "shell.prev_tab"

	TableUp         = "table.up"
	TableDown       = "table.down"
	TableLeft       = "table.left"
	TableRight      = "table.right"
	TableJumpUp     = "table.jump_up"
	TableJumpDown   = "table.jump_down"
	TableRowStart   = "table.row_start"
	TableRowEnd     = "table.row_end"
	TableTop        = "table.top"
	TableBottom     = "table.bottom"
	TableSelect     = "table.select"
	TableSelectRows = "table.select_rows"
	TableYank       = "table.yank"
	TableYankRow    = "table.yank_row"
	TableSort       = "table.sort"
	TableSortAdd    = "table.sort_add"
	TablePageNext   = "table.page_next"
	TablePagePrev   = "table.page_prev"
	TableFilter     = "table.filter"
	TableRetry      = "table.retry"

	ViewerUp         = "viewer.up"
	ViewerDown       = "viewer.down"
	ViewerTop        = "viewer.top"
	ViewerBottom     = "viewer.bottom"
	ViewerPageUp     = "viewer.page_up"
	ViewerPageDown   = "viewer.page_down"
	ViewerUnfold     = "viewer.unfold"
	ViewerFold       = "viewer.fold"
	ViewerUnfoldAll  = "viewer.unfold_all"
	ViewerFoldAll    = "viewer.fold_all"
	ViewerSearch     = "viewer.search"
	ViewerNextMatch  = "viewer.next_match"
	ViewerPrevMatch  = "viewer.prev_match"
	ViewerToggleWrap = "viewer.toggle_wrap"
	ViewerYank       = "viewer.yank"
	ViewerYankValue  = "viewer.yank_value"
	ViewerYankPath   = "viewer.yank_path"
	ViewerYankKey    = "viewer.yank_key"
	ViewerYankBoth   = "viewer.yank_both"

	QueryRun      = "query.run"
	QueryEditor   = "query.focus_editor"
	QueryResults  = "query.focus_results"
	QueryMaximize = "query.maximize"
	QueryFormat   = "query.format"

	SchemaNext = "schema.next_section"
	SchemaPrev = "schema.prev_section"

	SidebarUp       = "sidebar.up"
	SidebarDown     = "sidebar.down"
	SidebarTop      = "sidebar.top"
	SidebarBottom   = "sidebar.bottom"
	SidebarPageUp   = "sidebar.page_up"
	SidebarPageDown = "sidebar.page_down"
	SidebarOpen     = "sidebar.open"
	SidebarExpand   = "sidebar.expand"
	SidebarCollapse = "sidebar.collapse"
	SidebarRetry    = "sidebar.retry"
	SidebarFilter   = "sidebar.filter"

	ConnectionsUp     = "connections.up"
	ConnectionsDown   = "connections.down"
	ConnectionsTop    = "connections.top"
	ConnectionsBottom = "connections.bottom"
	ConnectionsOpen   = "connections.open"
	ConnectionsChange = "connections.change"
)

const yankScope = "viewer.yank" // the keys pressed after the viewer's yank key

// registry is every action, in the order they are listed and documented.
var registry = []Spec{
	{ID: Quit, Keys: []string{"q"}, Desc: "quit"},
	{ID: Help, Keys: []string{"?"}, Desc: "show the keys and the mouse"},
	{ID: FocusSidebar, Keys: []string{"alt+left"}, Desc: "focus the sidebar (revealing it); from the viewer, the table"},
	{ID: FocusBench, Keys: []string{"alt+right"}, Desc: "focus the bench; from the table, the JSON viewer if it is open"},
	{ID: CloseTab, Keys: []string{"ctrl+w", "alt+w"}, Desc: "close the active tab (in a query editor ctrl+w deletes a word: use alt+w)"},
	{ID: ToggleSidebar, Keys: []string{"ctrl+b", "ctrl+\\"}, Desc: "collapse or reveal the sidebar"},
	{ID: GrowPane, Keys: []string{"alt+="}, Desc: "make the focused pane wider"},
	{ID: ShrinkPane, Keys: []string{"alt+-"}, Desc: "make the focused pane narrower"},
	{ID: ResetPane, Keys: []string{"alt+0"}, Desc: "reset the focused pane's width"},
	{ID: NewConnection, Keys: []string{"ctrl+n"}, Desc: "open or put away the new-connection pop-up"},
	{ID: Home, Keys: []string{"ctrl+g"}, Desc: "go home: the saved connections"},
	{ID: NextWorkbench, Keys: []string{"ctrl+pgdown"}, Desc: "next open workbench"},
	{ID: PrevWorkbench, Keys: []string{"ctrl+pgup"}, Desc: "previous open workbench"},
	{ID: JumpWorkbench, Keys: []string{"alt+1", "alt+2", "alt+3", "alt+4", "alt+5", "alt+6", "alt+7", "alt+8", "alt+9"}, Desc: "go to a workbench: the first key is the first one, and so on"},
	{ID: CloseWorkbench, Keys: []string{"ctrl+q"}, Desc: "close the current workbench, with its tabs"},
	{ID: Workspaces, Keys: []string{"ctrl+k"}, Desc: "switch to another workspace, or make one"},
	{ID: Queries, Keys: []string{"ctrl+l"}, Desc: "go to the saved queries, and back to the tables"},
	{ID: Databases, Keys: []string{"ctrl+d"}, Desc: "switch to another database of the same server"},
	{ID: ToggleSchema, Keys: []string{"ctrl+e"}, Desc: "show the structure of the object (its columns), or go back to the data"},
	{ID: NewQuery, Keys: []string{"ctrl+t"}, Desc: "open a query editor for the connection (the active tab's, or the one under the sidebar cursor)"},
	{ID: ToggleViewer, Keys: []string{"ctrl+o"}, Desc: "open the JSON viewer and enter it, or close it"},
	{ID: NextTab, Keys: []string{"] b"}, Desc: "next tab (a two-key chord)", Chord: true},
	{ID: PrevTab, Keys: []string{"[ b"}, Desc: "previous tab (a two-key chord)", Chord: true},

	{ID: TableUp, Keys: []string{"up", "k"}, Desc: "move up"},
	{ID: TableDown, Keys: []string{"down", "j"}, Desc: "move down"},
	{ID: TableLeft, Keys: []string{"left", "h"}, Desc: "move left"},
	{ID: TableRight, Keys: []string{"right", "l"}, Desc: "move right"},
	{ID: TableJumpUp, Keys: []string{"shift+up", "K"}, Desc: "half a page up"},
	{ID: TableJumpDown, Keys: []string{"shift+down", "J"}, Desc: "half a page down"},
	{ID: TableRowStart, Keys: []string{"home", "|"}, Desc: "first column"},
	{ID: TableRowEnd, Keys: []string{"end", "$", "A"}, Desc: "last column"},
	{ID: TableTop, Keys: []string{"g", "ctrl+home"}, Desc: "first row"},
	{ID: TableBottom, Keys: []string{"G", "ctrl+end"}, Desc: "last row"},
	{ID: TableSelect, Keys: []string{"v"}, Desc: "start a cell selection"},
	{ID: TableSelectRows, Keys: []string{"V"}, Desc: "start a row selection"},
	{ID: TableYank, Keys: []string{"y"}, Desc: "copy the cell, or the selection, as JSON"},
	{ID: TableYankRow, Keys: []string{"Y"}, Desc: "copy the row, or the selection, as JSON"},
	{ID: TableSort, Keys: []string{"s"}, Desc: "sort by the column: descending, ascending, off"},
	{ID: TableSortAdd, Keys: []string{"S"}, Desc: "the same, adding to a multi-column sort"},
	{ID: TablePageNext, Keys: []string{"n"}, Desc: "next page"},
	{ID: TablePagePrev, Keys: []string{"p"}, Desc: "previous page"},
	{ID: TableFilter, Keys: []string{"/"}, Desc: "filter the rows in view"},
	{ID: TableRetry, Keys: []string{"r"}, Desc: "retry a failed load"},

	{ID: ViewerUp, Keys: []string{"up", "k"}, Desc: "up a line"},
	{ID: ViewerDown, Keys: []string{"down", "j"}, Desc: "down a line"},
	{ID: ViewerTop, Keys: []string{"g", "home"}, Desc: "first line"},
	{ID: ViewerBottom, Keys: []string{"G", "end"}, Desc: "last line"},
	{ID: ViewerPageUp, Keys: []string{"pgup", "ctrl+u"}, Desc: "half a page up"},
	{ID: ViewerPageDown, Keys: []string{"pgdown", "ctrl+d"}, Desc: "half a page down"},
	{ID: ViewerUnfold, Keys: []string{"right", "l", "enter"}, Desc: "unfold the line"},
	{ID: ViewerFold, Keys: []string{"left", "h", "backspace"}, Desc: "fold it, or go to its parent"},
	{ID: ViewerUnfoldAll, Keys: []string{"shift+right", "L"}, Desc: "unfold everything beneath"},
	{ID: ViewerFoldAll, Keys: []string{"shift+left", "H"}, Desc: "fold everything inside"},
	{ID: ViewerSearch, Keys: []string{"/"}, Desc: "search keys and values"},
	{ID: ViewerNextMatch, Keys: []string{"n"}, Desc: "next match"},
	{ID: ViewerPrevMatch, Keys: []string{"N"}, Desc: "previous match"},
	{ID: ViewerToggleWrap, Keys: []string{"z"}, Desc: "wrap or cut long strings"},
	{ID: ViewerYank, Keys: []string{"y"}, Desc: "start a copy (then one of the keys below)"},
	{ID: ViewerYankValue, Keys: []string{"y", "v"}, Desc: "after the copy key: the value", Scope: yankScope},
	{ID: ViewerYankPath, Keys: []string{"p"}, Desc: "after the copy key: the path", Scope: yankScope},
	{ID: ViewerYankKey, Keys: []string{"k"}, Desc: "after the copy key: the key", Scope: yankScope},
	{ID: ViewerYankBoth, Keys: []string{"b"}, Desc: "after the copy key: key and value", Scope: yankScope},

	{ID: QueryRun, Keys: []string{"ctrl+enter", "f5"}, Desc: "run the query (f5 where the terminal cannot tell ctrl+enter from enter)"},
	{ID: QueryEditor, Keys: []string{"alt+up"}, Desc: "go to the editor"},
	{ID: QueryResults, Keys: []string{"alt+down"}, Desc: "go to the results"},
	{ID: QueryFormat, Keys: []string{"ctrl+s"}, Desc: "format and save the query (space f in Normal mode only formats)"},
	{ID: QueryMaximize, Keys: []string{"alt+m"}, Desc: "make the focused pane (editor or results) take most of the tab, or give it back"},

	{ID: SchemaNext, Keys: []string{"n", "tab"}, Desc: "next section (Columns, Relations, ...), wrapping"},
	{ID: SchemaPrev, Keys: []string{"p", "shift+tab"}, Desc: "previous section, wrapping"},

	{ID: SidebarUp, Keys: []string{"up", "k"}, Desc: "up"},
	{ID: SidebarDown, Keys: []string{"down", "j"}, Desc: "down"},
	{ID: SidebarTop, Keys: []string{"g", "home"}, Desc: "first row"},
	{ID: SidebarBottom, Keys: []string{"G", "end"}, Desc: "last row"},
	{ID: SidebarPageUp, Keys: []string{"pgup"}, Desc: "a page up"},
	{ID: SidebarPageDown, Keys: []string{"pgdown"}, Desc: "a page down"},
	{ID: SidebarOpen, Keys: []string{"enter", "space"}, Desc: "open the object, or expand or collapse the connection"},
	{ID: SidebarExpand, Keys: []string{"right", "l"}, Desc: "expand, or open"},
	{ID: SidebarCollapse, Keys: []string{"left", "h"}, Desc: "collapse, or go to the connection"},
	{ID: SidebarRetry, Keys: []string{"r"}, Desc: "retry a failed connection"},
	{ID: SidebarFilter, Keys: []string{"/"}, Desc: "filter the tree"},

	{ID: ConnectionsUp, Keys: []string{"up", "k"}, Desc: "up"},
	{ID: ConnectionsDown, Keys: []string{"down", "j"}, Desc: "down"},
	{ID: ConnectionsTop, Keys: []string{"g", "home"}, Desc: "first connection"},
	{ID: ConnectionsBottom, Keys: []string{"G", "end"}, Desc: "last connection"},
	{ID: ConnectionsOpen, Keys: []string{"enter", "space"}, Desc: "open the connection's workbench"},
	{ID: ConnectionsChange, Keys: []string{"e"}, Desc: "edit the connection"},

	{ID: SavedRename, Keys: []string{"r"}, Desc: "rename the saved query"},
	{ID: SavedDelete, Keys: []string{"d"}, Desc: "delete the saved query (press it twice)"},
}

var byID = func() map[string]Spec {
	m := make(map[string]Spec, len(registry))
	for _, s := range registry {
		m[s.ID] = s
	}
	return m
}()

// retired are actions that no longer exist but that a settings file written by
// an older tql may still name; they are ignored rather than refused.
var retired = map[string]bool{"shell.next_view": true, "shell.prev_view": true, "connections.edit": true}

// Index is which of an action's keys was pressed, or -1.
func (k Map) Index(id string, msg tea.KeyPressMsg) int {
	s := normalize(msg.String())
	for i, key := range k.Keys(id) {
		if key == s {
			return i
		}
	}
	return -1
}

// Specs lists every action in documentation order.
func Specs() []Spec { return append([]Spec(nil), registry...) }

// Map is a complete set of bindings: every action has an entry, possibly empty.
type Map struct{ keys map[string][]string }

// Default is the shipped key map.
func Default() Map {
	m := Map{keys: make(map[string][]string, len(registry))}
	for _, s := range registry {
		m.keys[s.ID] = append([]string(nil), s.Keys...)
	}
	return m
}

// IsZero reports whether this is the zero Map (which behaves as the default).
func (k Map) IsZero() bool { return k.keys == nil }

// Keys are the keys bound to an action (a chord is one entry, "] b").
func (k Map) Keys(id string) []string {
	if k.keys == nil {
		return append([]string(nil), byID[id].Keys...) // the zero Map is the default
	}
	return k.keys[id]
}

// normalize makes a pressed key comparable with a configured one.
func normalize(s string) string {
	if s == " " {
		return "space"
	}
	return s
}

// Is reports whether a key press is one of the action's keys.
func (k Map) Is(id string, msg tea.KeyPressMsg) bool {
	s := normalize(msg.String())
	for _, key := range k.Keys(id) {
		if key == s {
			return true
		}
	}
	return false
}

// IsKey is Is for a key already turned into its name.
func (k Map) IsKey(id, name string) bool {
	name = normalize(name)
	for _, key := range k.Keys(id) {
		if key == name {
			return true
		}
	}
	return false
}

// Chord returns the two keys of a chord action, if it has one.
func (k Map) Chord(id string) (first, second string, ok bool) {
	for _, c := range k.Keys(id) {
		if a, b, found := strings.Cut(c, " "); found {
			return a, b, true
		}
	}
	return "", "", false
}

// Display writes an action's keys for people: "ctrl+b / ctrl+\", arrows as arrows.
func (k Map) Display(id string) string {
	var out []string
	for _, key := range k.Keys(id) {
		out = append(out, display(key))
	}
	if len(out) == 0 {
		return "(unbound)"
	}
	return strings.Join(out, " / ")
}

// glyph is how a key's name is written in the help.
var glyph = map[string]string{"left": "←", "right": "→", "up": "↑", "down": "↓", "pgdown": "pgdn", "backspace": "bksp"}

func display(key string) string {
	parts := strings.Split(key, " ")
	for i, p := range parts {
		// only the key itself changes, not a modifier: "alt+left" is "alt+←"
		at := strings.LastIndex(p, "+")
		if at == len(p)-1 { // the plus key
			continue
		}
		if g, ok := glyph[p[at+1:]]; ok {
			parts[i] = p[:at+1] + g
		}
	}
	return strings.Join(parts, " ")
}

// Short is the first key of an action, for places with room for one.
func (k Map) Short(id string) string {
	ks := k.Keys(id)
	if len(ks) == 0 {
		return "(unbound)"
	}
	return display(ks[0])
}

// ---- keys as people write them ----------------------------------------------------

var named = map[string]bool{
	"up": true, "down": true, "left": true, "right": true, "home": true, "end": true,
	"pgup": true, "pgdown": true, "insert": true, "delete": true, "enter": true, "tab": true,
	"backspace": true, "esc": true, "space": true,
}

func init() {
	for i := 1; i <= 24; i++ {
		named[fmt.Sprintf("f%d", i)] = true
	}
}

var modifiers = map[string]bool{"ctrl": true, "alt": true, "shift": true}

// ParseKey checks one key and returns it in the form key presses are compared in.
func ParseKey(s string) (string, error) {
	if s == "" {
		return "", fmt.Errorf("an empty key")
	}
	if s == "+" {
		return "+", nil
	}
	parts := strings.Split(s, "+")
	// a trailing "+" is the plus key itself: "ctrl++"
	if strings.HasSuffix(s, "++") {
		parts = append(strings.Split(strings.TrimSuffix(s, "++"), "+"), "+")
	}
	base := parts[len(parts)-1]
	var mods []string
	for _, m := range parts[:len(parts)-1] {
		low := strings.ToLower(m)
		if !modifiers[low] {
			return "", fmt.Errorf("%q is not a modifier in %q (use ctrl, alt or shift)", m, s)
		}
		mods = append(mods, low)
	}
	switch {
	case named[strings.ToLower(base)]:
		base = strings.ToLower(base)
	case utf8.RuneCountInString(base) == 1:
		// one character
	default:
		return "", fmt.Errorf("%q is not a key (a character, or a name such as up, enter, tab, space, f5)", base)
	}
	if base == "esc" {
		return "", fmt.Errorf("esc cannot be rebound: it cancels everywhere (ctrl+[ and ctrl+c are esc too)")
	}
	// shift+g is how a capital G arrives: write it as the capital
	if len(mods) == 1 && mods[0] == "shift" && utf8.RuneCountInString(base) == 1 && strings.ToUpper(base) != strings.ToLower(base) {
		return strings.ToUpper(base), nil
	}
	sort.Slice(mods, func(i, j int) bool { return order(mods[i]) < order(mods[j]) })
	if len(mods) > 0 && utf8.RuneCountInString(base) == 1 && (mods[0] == "ctrl") {
		base = strings.ToLower(base)
	}
	return strings.Join(append(mods, base), "+"), nil
}

func order(m string) int {
	switch m {
	case "ctrl":
		return 0
	case "alt":
		return 1
	}
	return 2
}

// reserved are keys the program uses itself, in text boxes and everywhere, which
// no action may take.
var reserved = map[string]string{
	"ctrl+c": "ctrl+c is esc",
	"ctrl+[": "ctrl+[ is esc",
	"ctrl+z": "ctrl+z is ignored (tql never suspends)",
}

// parseChord checks "first second".
func parseChord(s string) (string, error) {
	parts := strings.Fields(s)
	if len(parts) != 2 {
		return "", fmt.Errorf("a chord is two keys separated by a space, like \"] b\", not %q", s)
	}
	a, err := ParseKey(parts[0])
	if err != nil {
		return "", err
	}
	b, err := ParseKey(parts[1])
	if err != nil {
		return "", err
	}
	return a + " " + b, nil
}

// ---- overrides ------------------------------------------------------------------------

// Overrides are the settings read from the file: context, then action name, then the
// keys (a string or a list of strings).
type Overrides map[string]map[string]any

// Error is a mistake in the key settings, worded for the person who wrote them.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func errf(format string, a ...any) *Error { return &Error{Msg: fmt.Sprintf(format, a...)} }

// With returns the map with the overrides applied, or the first mistake in them.
func (k Map) With(o Overrides) (Map, error) {
	out := Map{keys: make(map[string][]string, len(registry))}
	for id, v := range k.keys {
		out.keys[id] = append([]string(nil), v...)
	}
	if k.keys == nil {
		out = Default()
	}
	ctxs := make([]string, 0, len(o))
	for c := range o {
		ctxs = append(ctxs, c)
	}
	sort.Strings(ctxs)
	for _, c := range ctxs {
		if !validContext(c) {
			return Map{}, errf("keys.%s: unknown section%s", c, suggest(c, contextNames()))
		}
		names := make([]string, 0, len(o[c]))
		for n := range o[c] {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			id := c + "." + n
			if retired[id] {
				continue
			}
			spec, ok := byID[id]
			if !ok {
				return Map{}, errf("keys.%s: unknown action %q%s", c, n, suggest(n, actionNames(c)))
			}
			keys, err := parseValue(spec, o[c][n])
			if err != nil {
				return Map{}, errf("keys.%s.%s: %v", c, n, err)
			}
			out.keys[id] = keys
		}
	}
	if err := out.check(); err != nil {
		return Map{}, err
	}
	out.keepRunKey()
	return out, nil
}

// keepRunKey adds f5 to the keys that run a query, whatever the file says: some
// terminals cannot send ctrl+enter, and a file written before f5 (-write-keys
// lists every action) would otherwise leave them unable to run anything. It is
// left alone if the file unbinds running or gives f5 to something else.
func (k Map) keepRunKey() {
	const key = "f5"
	if len(k.keys[QueryRun]) == 0 {
		return
	}
	for _, keys := range k.keys {
		for _, have := range keys {
			if first, _, _ := strings.Cut(have, " "); first == key {
				return
			}
		}
	}
	k.keys[QueryRun] = append(k.keys[QueryRun], key)
}

func parseValue(spec Spec, v any) ([]string, error) {
	var raw []string
	switch x := v.(type) {
	case string:
		raw = []string{x}
	case []string:
		raw = x
	case []any:
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, fmt.Errorf("keys are written as strings, not %T", e)
			}
			raw = append(raw, s)
		}
	default:
		return nil, fmt.Errorf("give a key as a string or a list of strings, not %T", v)
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, r := range raw {
		var key string
		var err error
		if spec.Chord {
			key, err = parseChord(r)
		} else {
			if strings.Contains(strings.TrimSpace(r), " ") {
				return nil, fmt.Errorf("%q has a space in it: only next_tab and prev_tab take chords", r)
			}
			key, err = ParseKey(strings.TrimSpace(r))
		}
		if err != nil {
			return nil, err
		}
		for _, part := range strings.Fields(key) {
			if why, bad := reserved[part]; bad {
				return nil, fmt.Errorf("%s cannot be bound: %s", part, why)
			}
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out, nil
}

// check refuses two actions that would answer to the same key at the same time:
// within a scope, and between the shell (which sees every key first) and anything
// else. A chord's first key counts as bound to the shell.
func (k Map) check() error {
	type owner struct{ id, scope string }
	claims := map[string][]owner{} // key -> who has it
	for _, s := range registry {
		for _, key := range k.keys[s.ID] {
			first, _, isChord := strings.Cut(key, " ")
			if isChord {
				claims[first] = append(claims[first], owner{s.ID, string(Shell)})
				continue
			}
			claims[key] = append(claims[key], owner{s.ID, s.scope()})
		}
	}
	keys := make([]string, 0, len(claims))
	for key := range claims {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		owners := claims[key]
		for i := range owners {
			for j := i + 1; j < len(owners); j++ {
				a, b := owners[i], owners[j]
				// An action never conflicts with itself (a chord twice, say).
				if a.id == b.id || yields(a.id, b.id) || yields(b.id, a.id) {
					continue
				}
				switch {
				case a.scope == b.scope:
					return errf("%s is bound to both %s and %s", display(key), a.id, b.id)
				case a.scope == string(Shell) || b.scope == string(Shell):
					return errf("%s is bound to both %s and %s, and shell keys work everywhere, so one would hide the other", display(key), a.id, b.id)
				}
			}
		}
	}
	return nil
}

// yields reports a shell key that may share with an action: the database list
// stands aside where its key scrolls half a page, in the JSON viewer (and in the
// query editor, whose keys are not listed here).
func yields(shell, other string) bool {
	return shell == Databases && (other == ViewerPageDown || other == ViewerPageUp)
}

func validContext(c string) bool {
	for _, x := range Contexts {
		if string(x) == c {
			return true
		}
	}
	return false
}

func contextNames() []string {
	out := make([]string, len(Contexts))
	for i, c := range Contexts {
		out[i] = string(c)
	}
	return out
}

func actionNames(ctx string) []string {
	var out []string
	for _, s := range registry {
		if string(s.context()) == ctx {
			out = append(out, s.name())
		}
	}
	return out
}

// suggest says "(did you mean x?)" when a word is close to one of the options.
func suggest(word string, options []string) string {
	best, bestD := "", 3
	for _, o := range options {
		if d := distance(word, o); d < bestD {
			best, bestD = o, d
		}
	}
	if best == "" {
		return " (known: " + strings.Join(options, ", ") + ")"
	}
	return " (did you mean " + best + "?)"
}

func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// ---- writing it out ---------------------------------------------------------------------

// TOML writes the map as the [keys.*] tables of a settings file, with each action's
// meaning as a comment: what `tql -print-keys` shows, and a starting point to edit.
func (k Map) TOML() string {
	var b strings.Builder
	for i, c := range Contexts {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "[keys.%s]\n", c)
		for _, s := range registry {
			if s.context() != c {
				continue
			}
			var items []string
			for _, key := range k.Keys(s.ID) {
				items = append(items, quote(key))
			}
			fmt.Fprintf(&b, "%-16s = [%s]%s# %s\n", s.name(), strings.Join(items, ", "), pad(items), s.Desc)
		}
	}
	return b.String()
}

func pad(items []string) string {
	n := 0
	for _, it := range items {
		n += len(it) + 2
	}
	return strings.Repeat(" ", max(24-n, 1))
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
