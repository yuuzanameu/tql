// Package connform is the pop-up for adding, editing and removing a connection.
// It only collects settings: it validates them, builds the connection and tells
// the shell what was asked for (SaveMsg, RemoveMsg, CancelMsg, HideMsg). Nothing
// is written to disk: connections made or changed here last for the session.
package connform

import (
	"errors"
	"image"
	"io/fs"
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/source/memory"
	"github.com/yuuzanameu/tql/internal/textedit"
	"github.com/yuuzanameu/tql/internal/theme"
)

// SaveMsg asks the shell to add a connection (Index -1) or replace one.
type SaveMsg struct {
	Index int
	Conn  connection.Connection
}

// RemoveMsg asks the shell to remove a connection.
type RemoveMsg struct{ Index int }

// CancelMsg closes the form and throws away what was typed (the Cancel button).
type CancelMsg struct{}

// HideMsg closes the form but keeps what was typed, to come back to (esc).
type HideMsg struct{}

const (
	maxBoxW = 64
	padX    = 2
	padY    = 1
	labelW  = 12 // "Default DB  "
)

// kind is what sort of connection the form is making.
type kind int

const (
	kindFile kind = iota
	kindTypesense
	kindPostgres
)

var kinds = []struct{ label string }{{"file"}, {"typesense"}, {"postgres"}}

// sslModes are the offered values of a Postgres connection's sslmode; one a settings
// file uses that is not among them is added when that connection is edited.
var sslModes = []string{"prefer", "disable", "require", "verify-full"}

var formats = []struct{ label, value string }{{"auto", ""}, {"csv", "csv"}, {"json", "json"}}

var protocols = []struct{ label, value string }{{"http", "http"}, {"https", "https"}}

// rowID names a row of the form.
type rowID int

const (
	rKind rowID = iota
	rPath
	rFormat
	rName
	rHost
	rPort
	rProtocol
	rKey
	rUser
	rPassword
	rDatabase
	rSSL
	rSSHHost
	rSSHUser
	rSSHPort
	rSSHKey
)

var (
	panel    = lipgloss.NewStyle().Background(theme.Chrome)
	titleSty = panel.Bold(true).Foreground(lipgloss.Color("#FFD479"))
	label    = panel.Foreground(lipgloss.Color("#657B83"))
	labelHot = panel.Bold(true).Foreground(lipgloss.Color("#FFD479"))
	valueSty = panel.Foreground(lipgloss.Color("#B5C0C0"))
	errSty   = panel.Foreground(lipgloss.Color("#E5A15B"))
	hintSty  = panel.Foreground(lipgloss.Color("#3F6671"))
	buttonSt = lipgloss.NewStyle().Foreground(lipgloss.Color("#B5C0C0")).Background(theme.Raised)
	primary  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFE08A")).Background(theme.Raised)
	danger   = lipgloss.NewStyle().Foreground(lipgloss.Color("#E5A15B")).Background(theme.Raised)
	hotSt    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#002B36")).Background(lipgloss.Color("#FFB454"))
)

// hitKind says what a clickable area does.
type hitKind int

const (
	hitNone   hitKind = iota
	hitSave           // the Save button
	hitRemove         // the Remove button
	hitCancel         // the Cancel button
	hitRow            // a row: focus it
	hitOption         // an option of a choice row: select it
)

// target identifies a clickable area.
type target struct {
	kind hitKind
	row  rowID
	idx  int
}

type hit struct {
	rect image.Rectangle // in screen coordinates
	t    target
}

// Model is the form.
type Model struct {
	index    int // the connection being edited, or -1 when adding
	readOnly bool
	kind     kind
	focus    rowID

	path, name, host, port, key textedit.Input
	user, pass, database        textedit.Input // Postgres
	sshHost, sshUser, sshPort   textedit.Input // reaching the server through an SSH host
	sshKey                      textedit.Input
	format                      int // index into formats
	protocol                    int // index into protocols
	ssl                         int // index into sslChoices
	sslChoices                  []string

	keyEnv  string // the environment variable an edited connection takes its key from, if any
	passEnv string // the same for a Postgres password
	note    string // where a saved connection is kept, shown under the fields ("" = this session only)

	err    string
	origin image.Point // the box's top-left corner on screen
	hover  target
	width  int // the box's width: the standard one, or less on a narrow terminal
}

// NewAdd returns an empty form.
func NewAdd() Model { return newModel(-1) }

// NewEdit returns the form for connection i, filled in with its settings. A
// connection without editable settings (the generated rows) gets a read-only form
// that can still remove it.
func NewEdit(i int, c connection.Connection) Model {
	m := newModel(i)
	switch e := c.(type) {
	case connection.TypesenseEditable:
		s := e.TypesenseSettings()
		m.kind, m.focus = kindTypesense, rHost
		m.name.Set(s.Name)
		m.host.Set(s.Host)
		if s.Port != 0 {
			m.port.Set(strconv.Itoa(s.Port))
		}
		for i, p := range protocols {
			if p.value == s.Protocol {
				m.protocol = i
			}
		}
		m.setSSH(s.SSH)
		if s.APIKeyEnv != "" {
			m.keyEnv = s.APIKeyEnv // the secret stays out of the form, and out of the file
		} else {
			m.key.Set(s.APIKey)
		}
		return m
	case connection.PostgresEditable:
		s := e.PostgresSettings()
		m.kind, m.focus = kindPostgres, rHost
		m.name.Set(s.Name)
		m.host.Set(s.Host)
		if s.Port != 0 {
			m.port.Set(strconv.Itoa(s.Port))
		}
		m.setSSH(s.SSH)
		m.user.Set(s.User)
		m.database.Set(s.Database)
		if s.PasswordEnv != "" {
			m.passEnv = s.PasswordEnv
		} else {
			m.pass.Set(s.Password)
		}
		if s.SSLMode != "" {
			m.ssl = m.sslIndex(s.SSLMode)
		}
		return m
	case connection.Editable:
		path, format := e.Settings()
		m.path.Set(path)
		for i, f := range formats {
			if f.value == format {
				m.format = i
			}
		}
		return m
	}
	m.readOnly = true
	m.err = c.Name() + " has no settings to edit"
	return m
}

func newModel(index int) Model {
	return Model{index: index, kind: kindFile, focus: rPath, width: maxBoxW, sslChoices: sslModes}
}

func (m *Model) setSSH(s connection.SSHSettings) {
	m.sshHost.Set(s.Host)
	m.sshUser.Set(s.User)
	if s.Port != 0 {
		m.sshPort.Set(strconv.Itoa(s.Port))
	}
	m.sshKey.Set(s.KeyFile)
}

// sslIndex finds mode among the choices, adding it if the file used one not offered.
func (m *Model) sslIndex(mode string) int {
	for i, c := range m.sslChoices {
		if c == mode {
			return i
		}
	}
	m.sslChoices = append(append([]string(nil), m.sslChoices...), mode)
	return len(m.sslChoices) - 1
}

// SetNote says where a saved (Typesense) connection is kept, for the line under the
// fields; empty means it lasts for this session only.
func (m *Model) SetNote(where string) { m.note = where }

// WithError returns the form showing a problem, for the shell to report one it found.
func (m Model) WithError(msg string) Model { m.err = msg; return m }

// Adding reports whether the form is for a new connection.
func (m Model) Adding() bool { return m.index < 0 }

// Path and Format are the file fields' values (for tests).
func (m Model) Path() string   { return m.path.Value() }
func (m Model) Format() string { return formats[m.format].value }

// Kind is "file", "typesense" or "postgres".
func (m Model) Kind() string { return kinds[m.kind].label }

// Host, Port, Name and APIKey are the Typesense fields' values (for tests).
func (m Model) Host() string     { return m.host.Value() }
func (m Model) Port() string     { return m.port.Value() }
func (m Model) Name() string     { return m.name.Value() }
func (m Model) APIKey() string   { return m.key.Value() }
func (m Model) Protocol() string { return protocols[m.protocol].value }

// User, Database, Password and SSLMode are the Postgres fields' values (for tests).
func (m Model) User() string     { return m.user.Value() }
func (m Model) Database() string { return m.database.Value() }
func (m Model) Password() string { return m.pass.Value() }
func (m Model) SSLMode() string  { return m.sslChoices[m.ssl] }

// SSH returns the tunnel's fields as typed (for tests).
func (m Model) SSH() (host, user, port, key string) {
	return m.sshHost.Value(), m.sshUser.Value(), m.sshPort.Value(), m.sshKey.Value()
}

// Focus is the row that has the keyboard.
func (m Model) Focus() rowID { return m.focus }

// Err is the problem currently shown, if any.
func (m Model) Err() string { return m.err }

// SetOrigin places the box's top-left corner on screen, which is how mouse
// positions are mapped onto its rows and buttons.
func (m *Model) SetOrigin(x, y int) { m.origin = image.Pt(x, y) }

// Size is the box's width and height in cells.
func (m Model) Size() (w, h int) { return m.width, len(m.body()) + 2 + 2*padY }

func (m Model) contentWidth() int { return max(m.width-2-2*padX, 8) }

// FitTo narrows the box to a terminal that is less than a standard box wide.
func (m *Model) FitTo(termWidth int) { m.width = min(maxBoxW, max(termWidth-2, 14)) }

// ---- rows --------------------------------------------------------------------

func (m Model) rows() []rowID {
	var rows []rowID
	switch m.kind {
	case kindTypesense:
		rows = []rowID{rKind, rName, rHost, rPort, rProtocol, rKey}
	case kindPostgres:
		rows = []rowID{rKind, rName, rHost, rPort, rUser, rPassword, rDatabase, rSSL}
	default:
		return []rowID{rKind, rPath, rFormat}
	}
	rows = append(rows, rSSHHost)
	if strings.TrimSpace(m.sshHost.Value()) != "" { // the rest only matters once there is a tunnel
		rows = append(rows, rSSHUser, rSSHPort, rSSHKey)
	}
	return rows
}

func rowLabel(id rowID) string {
	switch id {
	case rKind:
		return "Kind"
	case rPath:
		return "Path"
	case rFormat:
		return "Format"
	case rName:
		return "Name"
	case rHost:
		return "Host"
	case rPort:
		return "Port"
	case rProtocol:
		return "Protocol"
	case rUser:
		return "User"
	case rPassword:
		return "Password"
	case rDatabase:
		return "Default DB"
	case rSSL:
		return "SSL mode"
	case rSSHHost:
		return "SSH host"
	case rSSHUser:
		return "SSH user"
	case rSSHPort:
		return "SSH port"
	case rSSHKey:
		return "SSH key"
	}
	return "API key"
}

func (m Model) rowPlaceholder(id rowID) string {
	switch id {
	case rSSHHost:
		return "optional: an alias from ~/.ssh/config, or a host"
	case rSSHUser:
		return "from the alias, else your user"
	case rSSHPort:
		return "22"
	case rSSHKey:
		return "from the alias, else ssh-agent"
	case rHost:
		if strings.TrimSpace(m.sshHost.Value()) != "" {
			return "as the SSH host sees it, e.g. 127.0.0.1"
		}
	}
	if m.kind == kindPostgres {
		switch id {
		case rName:
			return "optional: defaults to database@host:port"
		case rHost:
			return "localhost or db.example.com"
		case rPort:
			return "5432"
		case rUser:
			return "a read-only role"
		case rPassword:
			return "optional"
		case rDatabase:
			return "opened first; switch in the sidebar"
		}
	}
	switch id {
	case rPath:
		return "path to a .csv or .json file"
	case rName:
		return "optional: defaults to host:port"
	case rHost:
		return "localhost or search.example.com"
	case rPort:
		return "8108"
	case rKey:
		return "a read-only API key"
	}
	return ""
}

// placeholder is the hint shown in an empty field.
func (m Model) placeholder(id rowID) string {
	if id == rKey && m.keyEnv != "" {
		return "from $" + m.keyEnv + " (type to replace it)"
	}
	if id == rPassword && m.passEnv != "" {
		return "from $" + m.passEnv + " (type to replace it)"
	}
	return m.rowPlaceholder(id)
}

func (m *Model) input(id rowID) *textedit.Input {
	switch id {
	case rPath:
		return &m.path
	case rName:
		return &m.name
	case rHost:
		return &m.host
	case rPort:
		return &m.port
	case rKey:
		return &m.key
	case rUser:
		return &m.user
	case rPassword:
		return &m.pass
	case rDatabase:
		return &m.database
	case rSSHHost:
		return &m.sshHost
	case rSSHUser:
		return &m.sshUser
	case rSSHPort:
		return &m.sshPort
	case rSSHKey:
		return &m.sshKey
	}
	return nil
}

// choices are the options of a choice row and which is selected.
func (m Model) choices(id rowID) (labels []string, selected int) {
	switch id {
	case rKind:
		for _, k := range kinds {
			labels = append(labels, k.label)
		}
		return labels, int(m.kind)
	case rFormat:
		for _, f := range formats {
			labels = append(labels, f.label)
		}
		return labels, m.format
	case rProtocol:
		for _, p := range protocols {
			labels = append(labels, p.label)
		}
		return labels, m.protocol
	case rSSL:
		return m.sslChoices, m.ssl
	}
	return nil, 0
}

func (m *Model) choose(id rowID, i int) {
	switch id {
	case rKind:
		if i >= 0 && i < len(kinds) {
			m.kind = kind(i)
		}
	case rFormat:
		m.format = min(max(i, 0), len(formats)-1)
	case rProtocol:
		m.protocol = min(max(i, 0), len(protocols)-1)
	case rSSL:
		m.ssl = min(max(i, 0), len(m.sslChoices)-1)
	}
	m.err = ""
}

// ---- drawing ---------------------------------------------------------------------

type line struct {
	text string
	hits []hit // x relative to the content's left edge, y filled in by hits()
}

func button(s string, st lipgloss.Style) string { return st.Render(" " + s + " ") }

func (m Model) buttons() (string, []hit) {
	var out strings.Builder
	var hits []hit
	x := 0
	add := func(text string, k hitKind, st lipgloss.Style) {
		if out.Len() > 0 {
			out.WriteString(panel.Render("  "))
			x += 2
		}
		if m.hover.kind == k {
			st = hotSt
		}
		out.WriteString(button(text, st))
		w := ansi.StringWidth(text) + 2
		hits = append(hits, hit{rect: image.Rect(x, 0, x+w, 1), t: target{kind: k}})
		x += w
	}
	if !m.readOnly {
		add("Save", hitSave, primary)
	}
	if !m.Adding() {
		add("Remove", hitRemove, danger)
	}
	add("Cancel", hitCancel, buttonSt)
	return out.String(), hits
}

// rowLine draws one row of the form.
func (m Model) rowLine(id rowID, cw int) line {
	lab := label
	if id == m.focus && !m.readOnly {
		lab = labelHot
	}
	text := lab.Render(pad(rowLabel(id), labelW))
	whole := hit{rect: image.Rect(0, 0, cw, 1), t: target{kind: hitRow, row: id}}
	if labels, sel := m.choices(id); labels != nil {
		var b strings.Builder
		hits := []hit{whole}
		x := labelW
		for i, l := range labels {
			g := "○ "
			if i == sel {
				g = "◉ "
			}
			t := g + l
			st := valueSty
			if i == sel {
				st = panel.Bold(true).Foreground(lipgloss.Color("#EEE8D5"))
			}
			if m.hover == (target{kind: hitOption, row: id, idx: i}) {
				st = panel.Bold(true).Foreground(lipgloss.Color("#FFB454"))
			}
			b.WriteString(st.Render(t) + panel.Render("  "))
			hits = append(hits, hit{rect: image.Rect(x, 0, x+ansi.StringWidth(t), 1), t: target{kind: hitOption, row: id, idx: i}})
			x += ansi.StringWidth(t) + 2
		}
		return line{text: text + b.String(), hits: hits}
	}
	in := m.inputOf(id)
	focused := id == m.focus && !m.readOnly
	var body string
	switch {
	case (id == rKey || id == rPassword) && in.Value() != "":
		body = valueSty.Render(in.RenderMasked(focused))
	case in.Value() == "" && !focused:
		body = hintSty.Render(m.placeholder(id))
	case in.Value() == "":
		hint := []rune(m.placeholder(id) + " ")
		body = hintSty.Render(theme.Caret(string(hint[0])) + string(hint[1:]))
	case focused:
		body = valueSty.Render(in.Render())
	default:
		body = valueSty.Render(in.Value())
	}
	return line{text: text + ansi.Truncate(body, max(cw-labelW, 1), "…"), hits: []hit{whole}}
}

func (m Model) inputOf(id rowID) textedit.Input {
	switch id {
	case rPath:
		return m.path
	case rName:
		return m.name
	case rHost:
		return m.host
	case rPort:
		return m.port
	case rKey:
		return m.key
	case rUser:
		return m.user
	case rPassword:
		return m.pass
	case rDatabase:
		return m.database
	case rSSHHost:
		return m.sshHost
	case rSSHUser:
		return m.sshUser
	case rSSHPort:
		return m.sshPort
	case rSSHKey:
		return m.sshKey
	}
	return textedit.Input{}
}

func (m Model) body() []line {
	cw := m.contentWidth()
	title := "Add connection"
	if !m.Adding() {
		title = "Edit connection"
	}
	ls := []line{{text: titleSty.Render(title)}, {}}
	if m.readOnly {
		ls = append(ls, line{text: label.Render(pad("Kind", labelW)) + valueSty.Render("generated rows")}, line{})
	} else {
		for _, id := range m.rows() {
			ls = append(ls, m.rowLine(id, cw))
		}
	}
	ls = append(ls, line{})
	switch {
	case m.err != "":
		ls = append(ls, line{text: errSty.Render(ansi.Truncate(m.err, cw, "…"))})
	case m.readOnly:
		ls = append(ls, line{})
	case m.kind != kindFile && m.note != "":
		ls = append(ls, line{text: hintSty.Render(ansi.Truncate("enter saves to "+m.note, cw, "…"))})
	case m.kind != kindFile:
		ls = append(ls, line{text: hintSty.Render("enter adds it for this session only")})
	default:
		ls = append(ls, line{text: hintSty.Render("tab moves, enter saves, esc keeps it for later")})
	}
	ls = append(ls, line{})
	b, hits := m.buttons()
	ls = append(ls, line{text: b, hits: hits})
	return ls
}

func pad(s string, w int) string { return s + strings.Repeat(" ", max(w-len(s), 0)) }

// hits returns every clickable area in screen coordinates. Areas listed later
// win where they overlap (an option sits on top of its row).
func (m Model) hits() []hit {
	var out []hit
	for y, l := range m.body() {
		for _, h := range l.hits {
			r := h.rect.Add(image.Pt(m.origin.X+1+padX, m.origin.Y+1+padY+y))
			out = append(out, hit{rect: r, t: h.t})
		}
	}
	return out
}

func (m Model) hitAt(x, y int) target {
	var found target
	for _, h := range m.hits() {
		if image.Pt(x, y).In(h.rect) {
			found = h.t
		}
	}
	return found
}

// View draws the box (border and all).
func (m Model) View() string {
	cw := m.contentWidth()
	var rows []string
	for _, l := range m.body() {
		t := ansi.Truncate(l.text, cw, "")
		rows = append(rows, t+panel.Render(strings.Repeat(" ", max(cw-ansi.StringWidth(t), 0))))
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2F6F7E")).
		Padding(padY, padX).
		Render(strings.Join(rows, "\n"))
	return theme.Paint(box, lipgloss.Width(box), lipgloss.Height(box), theme.Chrome)
}

// ---- behaviour ----------------------------------------------------------------------

// getenv resolves an api_key_env (a variable so that tests can supply one).
var getenv = os.Getenv

// build validates the fields and makes the connection.
func (m Model) build() (connection.Connection, string) {
	switch m.kind {
	case kindTypesense:
		return m.buildTypesense()
	case kindPostgres:
		return m.buildPostgres()
	}
	path := strings.TrimSpace(m.path.Value())
	if path == "" {
		return nil, "enter the path of a file"
	}
	if err := memory.Check(path, formats[m.format].value); err != nil {
		return nil, plain(err, path)
	}
	return connection.File(path, formats[m.format].value), ""
}

func (m Model) buildTypesense() (connection.Connection, string) {
	host := strings.TrimSpace(m.host.Value())
	switch {
	case host == "":
		return nil, "enter the server's host"
	case strings.ContainsAny(host, " /\t"):
		return nil, "the host is a name or an address, without http:// or a path"
	}
	port := 0
	if p := strings.TrimSpace(m.port.Value()); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return nil, "the port is a number from 1 to 65535"
		}
		port = n
	}
	ssh, problem := m.buildSSH()
	if problem != "" {
		return nil, problem
	}
	key, keyEnv := strings.TrimSpace(m.key.Value()), ""
	if key == "" && m.keyEnv != "" { // keep taking it from the environment
		if key = getenv(m.keyEnv); key == "" {
			return nil, "$" + m.keyEnv + " is not set: type a key, or set it and try again"
		}
		keyEnv = m.keyEnv
	}
	if key == "" {
		return nil, "enter an API key (a read-only one is enough)"
	}
	return connection.Typesense(connection.TypesenseSettings{
		Name: strings.TrimSpace(m.name.Value()), Host: host, Port: port,
		Protocol: protocols[m.protocol].value, APIKey: key, APIKeyEnv: keyEnv, SSH: ssh,
	}), ""
}

func (m Model) buildPostgres() (connection.Connection, string) {
	host := strings.TrimSpace(m.host.Value())
	switch {
	case host == "":
		return nil, "enter the server's host"
	case strings.ContainsAny(host, " /\t@"):
		return nil, "the host is a name or an address, without postgres:// or a user"
	}
	port := 0
	if p := strings.TrimSpace(m.port.Value()); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return nil, "the port is a number from 1 to 65535"
		}
		port = n
	}
	db := strings.TrimSpace(m.database.Value())
	if db == "" {
		return nil, "enter a default database"
	}
	ssh, problem := m.buildSSH()
	if problem != "" {
		return nil, problem
	}
	pass, passEnv := m.pass.Value(), ""
	if pass == "" && m.passEnv != "" { // keep taking it from the environment
		if pass = getenv(m.passEnv); pass == "" {
			return nil, "$" + m.passEnv + " is not set: type a password, or set it and try again"
		}
		passEnv = m.passEnv
	}
	return connection.Postgres(connection.PostgresSettings{
		Name: strings.TrimSpace(m.name.Value()), Host: host, Port: port,
		User: strings.TrimSpace(m.user.Value()), Password: pass, PasswordEnv: passEnv,
		Database: db, SSLMode: m.sslChoices[m.ssl], SSH: ssh,
	}), ""
}

// buildSSH validates the tunnel's fields. No host means no tunnel.
func (m Model) buildSSH() (connection.SSHSettings, string) {
	host := strings.TrimSpace(m.sshHost.Value())
	if host == "" {
		return connection.SSHSettings{}, ""
	}
	if strings.ContainsAny(host, " /\t@") {
		return connection.SSHSettings{}, "the SSH host is a name, an address or an alias, without ssh:// or a user"
	}
	port := 0
	if p := strings.TrimSpace(m.sshPort.Value()); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return connection.SSHSettings{}, "the SSH port is a number from 1 to 65535"
		}
		port = n
	}
	return connection.SSHSettings{Host: host, Port: port, User: strings.TrimSpace(m.sshUser.Value()), KeyFile: strings.TrimSpace(m.sshKey.Value())}, ""
}

// plain is a problem in words, without the path the user just typed in front.
func plain(err error, path string) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error() // "no such file or directory"
	}
	return strings.TrimPrefix(err.Error(), path+": ")
}

func (m Model) save() (Model, tea.Cmd) {
	c, problem := m.build()
	if problem != "" {
		m.err = problem
		return m, nil
	}
	i := m.index
	return m, func() tea.Msg { return SaveMsg{Index: i, Conn: c} }
}

// click applies a click on a target.
func (m Model) click(t target) (Model, tea.Cmd) {
	switch t.kind {
	case hitCancel:
		return m, func() tea.Msg { return CancelMsg{} }
	case hitRemove:
		if !m.Adding() {
			i := m.index
			return m, func() tea.Msg { return RemoveMsg{Index: i} }
		}
	case hitSave:
		if !m.readOnly {
			return m.save()
		}
	case hitRow:
		if !m.readOnly {
			m.focus = t.row
		}
	case hitOption:
		if !m.readOnly {
			m.choose(t.row, t.idx)
			if t.row == rKind {
				m.focus = m.rows()[1] // a kind chosen with the mouse: typing goes to its first field
			} else {
				m.focus = t.row
			}
		}
	}
	return m, nil
}

// step moves the focus to the next (d = 1) or previous (d = -1) row, wrapping.
func (m *Model) step(d int) {
	rows := m.rows()
	at := 0
	for i, id := range rows {
		if id == m.focus {
			at = i
		}
	}
	m.focus = rows[(at+d+len(rows))%len(rows)]
}

// Update handles keys (typing, moving between rows, enter, esc) and the mouse.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch ev := msg.(type) {
	case tea.KeyPressMsg:
		switch ev.String() {
		case "esc":
			return m, func() tea.Msg { return HideMsg{} }
		case "enter":
			if !m.readOnly {
				return m.save()
			}
			return m, nil
		case "tab", "down":
			if !m.readOnly {
				m.step(1)
			}
			return m, nil
		case "shift+tab", "up":
			if !m.readOnly {
				m.step(-1)
			}
			return m, nil
		}
		if m.readOnly {
			return m, nil
		}
		if labels, sel := m.choices(m.focus); labels != nil {
			switch ev.String() {
			case "left", "h":
				m.choose(m.focus, (sel+len(labels)-1)%len(labels))
			case "right", "l", "space", " ":
				m.choose(m.focus, (sel+1)%len(labels))
			}
			return m, nil
		}
		if in := m.input(m.focus); in != nil {
			if (m.focus == rPort || m.focus == rSSHPort) && ev.Text != "" && digits(ev.Text) != ev.Text {
				return m, nil // a port is digits
			}
			if out := in.Key(ev); out == textedit.Edited {
				m.err = ""
			}
		}
		return m, nil
	case tea.PasteMsg:
		if in := m.input(m.focus); in != nil && !m.readOnly {
			text := ev.Content
			if m.focus == rPort || m.focus == rSSHPort {
				text = digits(text)
			}
			in.Insert(text)
			m.err = ""
		}
		return m, nil
	case tea.MouseMotionMsg:
		m.hover = m.hitAt(ev.X, ev.Y)
		if m.hover.kind == hitRow {
			m.hover = target{}
		}
	case tea.MouseClickMsg:
		if ev.Button == tea.MouseLeft {
			return m.click(m.hitAt(ev.X, ev.Y))
		}
	}
	return m, nil
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
