package app

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/connform"
)

func setName(s connection.Settings) string {
	switch x := s.(type) {
	case connection.TypesenseSettings:
		return x.Name
	case connection.PostgresSettings:
		return x.Name
	}
	return ""
}

type fakeStore struct {
	log  []string
	fail error
}

func (f *fakeStore) Add(s connection.Settings) error {
	f.log = append(f.log, "add "+setName(s))
	return f.fail
}
func (f *fakeStore) Replace(old string, s connection.Settings) error {
	f.log = append(f.log, "replace "+old+"->"+setName(s))
	return f.fail
}
func (f *fakeStore) Remove(n string) error {
	f.log = append(f.log, "remove "+n)
	return f.fail
}

func tsConn(name string) connection.Connection {
	return connection.Typesense(connection.TypesenseSettings{Name: name, Host: name + ".example.com", APIKey: "k"})
}

func storeHarness(t *testing.T, st ConnectionStore, conns ...connection.Connection) *harness {
	t.Helper()
	h := &harness{t: t, m: New(Options{Connections: conns, PageSize: 100, Store: st, StorePath: "/x/config.toml"})}
	h.deliver(tea.WindowSizeMsg{Width: 150, Height: 40})
	return h
}

func (h *harness) openFormFor(f connform.Model) {
	h.m.openForm(f)
}

func TestSavedServersGoToTheStoreAndFilesDoNot(t *testing.T) {
	st := &fakeStore{}
	h := storeHarness(t, st, tsConn("old"))
	h.deliver(connform.SaveMsg{Index: -1, Conn: tsConn("new")})
	h.deliver(connform.SaveMsg{Index: 0, Conn: tsConn("renamed")})
	h.deliver(connform.SaveMsg{Index: -1, Conn: connection.File("/tmp/a.csv", "")})
	h.deliver(connform.RemoveMsg{Index: 2}) // the file
	h.deliver(connform.RemoveMsg{Index: 1}) // "new"
	if got := strings.Join(st.log, "; "); got != "add new; replace old->renamed; remove new" {
		t.Errorf("%s", got)
	}
	if len(h.m.Connections()) != 1 || h.m.Connections()[0].Name() != "renamed" {
		t.Errorf("%d connections", len(h.m.Connections()))
	}
}

func TestAFailedSaveKeepsTheFormAndTheSessionUnchanged(t *testing.T) {
	st := &fakeStore{fail: errors.New("disk is full")}
	h := storeHarness(t, st, tsConn("one"))
	h.openFormFor(connform.NewAdd())
	h.deliver(connform.SaveMsg{Index: -1, Conn: tsConn("two")})
	if !h.m.FormOpen() || !strings.Contains(h.m.Form().Err(), "could not save the settings: disk is full") {
		t.Errorf("open=%v err=%q", h.m.FormOpen(), h.m.Form().Err())
	}
	if len(h.m.Connections()) != 1 {
		t.Error("not added to the session when it could not be saved")
	}
	h.deliver(connform.RemoveMsg{Index: 0})
	if len(h.m.Connections()) != 1 {
		t.Error("not removed either")
	}
}

func TestTwoSavedConnectionsCannotShareAName(t *testing.T) {
	st := &fakeStore{}
	h := storeHarness(t, st, tsConn("a"), tsConn("b"))
	h.openFormFor(connform.NewAdd())
	h.deliver(connform.SaveMsg{Index: -1, Conn: tsConn("a")})
	if !h.m.FormOpen() || !strings.Contains(h.m.Form().Err(), "already exists") || len(st.log) != 0 {
		t.Errorf("%q %v", h.m.Form().Err(), st.log)
	}
	h.deliver(connform.SaveMsg{Index: 1, Conn: tsConn("b")}) // editing itself is fine
	if len(st.log) != 1 {
		t.Errorf("%v", st.log)
	}
}

func TestWithoutAStoreEditsLastForTheSession(t *testing.T) {
	h := storeHarness(t, nil)
	h.deliver(connform.SaveMsg{Index: -1, Conn: tsConn("x")})
	if len(h.m.Connections()) != 1 {
		t.Error("added")
	}
}
