package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/connection"
	"tql/internal/rail"
)

// fakeTypesense serves a "books" collection of 230 documents and an empty "authors",
// and records the search requests it gets.
type fakeTypesense struct {
	mu       sync.Mutex
	searches []url.Values
	status   int // when non-zero, every request gets this status
	srv      *httptest.Server
}

func newFakeTypesense(t *testing.T) *fakeTypesense {
	t.Helper()
	f := &fakeTypesense{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeTypesense) settings(name string) connection.TypesenseSettings {
	u, _ := url.Parse(f.srv.URL)
	port, _ := strconv.Atoi(u.Port())
	return connection.TypesenseSettings{Name: name, Host: u.Hostname(), Port: port, APIKey: "k"}
}

func (f *fakeTypesense) conn(name string) connection.Connection {
	return connection.Typesense(f.settings(name))
}

func (f *fakeTypesense) searchLog() []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]url.Values(nil), f.searches...)
}

func (f *fakeTypesense) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if f.status != 0 {
		w.WriteHeader(f.status)
		fmt.Fprint(w, `{"message":"Forbidden - a valid `+"`x-typesense-api-key`"+` header must be sent."}`)
		return
	}
	switch {
	case r.URL.Path == "/collections":
		fmt.Fprint(w, `[{"name":"books","num_documents":230,"fields":[]},{"name":"authors","num_documents":0,"fields":[]}]`)
	case r.URL.Path == "/collections/books":
		fmt.Fprint(w, `{"name":"books","num_documents":230,"fields":[
			{"name":"title","type":"string","sort":false},
			{"name":"year","type":"int32","sort":true},
			{"name":"tags","type":"string[]","optional":true}]}`)
	case r.URL.Path == "/collections/authors":
		fmt.Fprint(w, `{"name":"authors","num_documents":0,"fields":[{"name":"name","type":"string"}]}`)
	case strings.HasSuffix(r.URL.Path, "/documents/search"):
		f.mu.Lock()
		f.searches = append(f.searches, r.URL.Query())
		f.mu.Unlock()
		q := r.URL.Query()
		off, _ := strconv.Atoi(q.Get("offset"))
		lim, _ := strconv.Atoi(q.Get("limit"))
		total := 230
		if strings.Contains(r.URL.Path, "authors") {
			total = 0
		}
		desc := strings.HasPrefix(q.Get("sort_by"), "year:desc")
		var hits []string
		for i := off; i < min(off+lim, total); i++ {
			n := i + 1
			if desc {
				n = total - i
			}
			hits = append(hits, fmt.Sprintf(`{"document":{"id":"%d","title":"Book %d","year":%d,"tags":["t%d"]}}`, n, n, 1900+n%100, n))
		}
		fmt.Fprintf(w, `{"found":%d,"out_of":%d,"hits":[%s]}`, total, total, strings.Join(hits, ","))
	default:
		w.WriteHeader(404)
		fmt.Fprint(w, `{"message":"Not Found"}`)
	}
}

func TestATypesenseServerListsItsCollectionsAndOpensOneInATab(t *testing.T) {
	f := newFakeTypesense(t)
	h := multi(t, 150, 40, f.conn("local ts"))
	h.wantSidebar("local ts")
	h.wantSidebar("authors")
	h.wantSidebar("books")
	h.wantSidebar("230")
	if h.m.Bench().Tab() != nil {
		t.Error("a saved connection never opens by itself")
	}
	h.clickTreeRow(2) // books (authors < books, so authors is row 1)
	if h.openTitle() != "local ts : books" {
		t.Fatalf("opened %q", h.openTitle())
	}
	h.wantText("Book 1")
	h.wantText("title")
	h.wantText("string[]")
	// The first page was asked for the way the table pages: offset and limit, no sort.
	log := f.searchLog()
	if len(log) == 0 || log[0].Get("offset") != "0" || log[0].Get("limit") != "100" || log[0].Get("sort_by") != "" || log[0].Get("q") != "*" {
		t.Errorf("first request %v", log)
	}
}

func TestSortingAndPagingAreDoneByTheServer(t *testing.T) {
	f := newFakeTypesense(t)
	h := multi(t, 150, 40, f.conn("ts"))
	h.clickTreeRow(2)
	h.wantText("rows 1–100 of 230")
	h.clickArrow("year", 0)
	h.wantText("Book 230") // descending: the server's answer, not a local reorder
	var sorted bool
	for _, q := range f.searchLog() {
		if q.Get("sort_by") == "year:desc" {
			sorted = true
		}
	}
	if !sorted {
		t.Errorf("the sort went to the server: %v", f.searchLog())
	}
	h.clickBar(" › ")
	h.wantText("rows 101–200 of 230")
	last := f.searchLog()[len(f.searchLog())-1]
	if last.Get("offset") != "100" || last.Get("sort_by") != "year:desc" {
		t.Errorf("page two keeps the sort: %v", last)
	}
	// Only fields the collection sorts on have arrows: title and tags do not.
	head := ansi.Strip(h.headerLine())
	for _, plain := range []string{"title string", "tags string[]"} {
		i := strings.Index(head, plain)
		if i < 0 || strings.ContainsAny(head[i:i+len(plain)+3], "▲▼") {
			t.Errorf("%q has no sort arrow: %q", plain, head)
		}
	}
	if !strings.Contains(head, "year int32") || !strings.ContainsAny(head, "▲▼") {
		t.Errorf("year does: %q", head)
	}
}

func TestSavedConnectionsAreListedInTheConnectionsView(t *testing.T) {
	f := newFakeTypesense(t)
	h := multi(t, 150, 40, f.conn("prod"), connection.File(newFile(t, "a.csv", "id\n1\n"), ""))
	h.toConnections()
	h.wantText("prod")
	h.wantText("typesense")
	if h.m.List().Len() != 1 {
		t.Errorf("the file is not saved: %d listed", h.m.List().Len())
	}
	h.clickListRow(0)
	if !h.m.FormOpen() || h.m.Form().Kind() != "typesense" || h.m.Form().Name() != "prod" || h.m.Form().Host() == "" {
		t.Errorf("a click opens its settings: %v %q", h.m.Form().Kind(), h.m.Form().Name())
	}
	h.wantText("Edit connection")
	h.wantNoText("API key   k") // the key is masked, never drawn
	h.key("esc")
}

func TestAddingATypesenseServerFromThePopup(t *testing.T) {
	f := newFakeTypesense(t)
	s := f.settings("")
	h := multi(t, 150, 40, newSaved(newFile(t, "x.csv", "id\n1\n")))
	h.press('n', tea.ModCtrl)
	h.wantText("Add connection")
	x, y := h.find("○ typesense")
	h.click(x+1, y) // choose the kind
	h.wantText("API key")
	h.typeText("mine") // goes to the name, the first field of the new kind
	h.key("down")
	h.typeText(s.Host)
	h.key("down")
	h.typeText(strconv.Itoa(s.Port))
	h.key("down") // protocol
	h.key("down")
	h.typeText("k")
	h.wantNoText("API key  k") // masked
	h.key("enter")
	if h.m.FormOpen() {
		t.Fatalf("saved: %q", h.m.Form().Err())
	}
	if len(h.m.Connections()) != 2 || h.m.Connections()[1].Name() != "mine" {
		t.Fatalf("connections: %d", len(h.m.Connections()))
	}
	// It is a saved connection: the tree lists it (the sidebar stays on Tables)...
	h.wantSidebar("mine")
	h.wantSidebar("books")
	h.wantSidebar("230")
	h.clickTreeRow(4) // rows: x.csv, its table, mine, authors, books
	if !strings.Contains(h.openTitle(), "books") {
		t.Errorf("opened %q", h.openTitle())
	}
	h.wantText("Book 1")
	// ...and so does the Connections view.
	h.toConnections()
	h.wantSidebar("mine")
	if h.m.List().Len() != 2 { // the test's own saved stand-in and the new server
		t.Errorf("two saved connections: %d", h.m.List().Len())
	}
}

func TestEditingATypesenseConnectionReconnectsAndClosesItsTabs(t *testing.T) {
	f := newFakeTypesense(t)
	h := multi(t, 150, 40, f.conn("ts"))
	h.clickTreeRow(2)
	if len(h.m.Bench().Tabs()) != 1 {
		t.Fatal("books is open")
	}
	h.toConnections()
	h.clickListRow(0)
	h.key("shift+tab") // from the host (where an edit starts) to the name
	h.typeText("-renamed")
	h.key("enter")
	if h.m.FormOpen() {
		t.Fatalf("saved: %q", h.m.Form().Err())
	}
	if len(h.m.Bench().Tabs()) != 0 {
		t.Error("its tabs are closed: what it offers may have changed")
	}
	h.click(1, rail.GlyphY(rail.Tables))
	h.wantSidebar("ts-renamed")
	h.wantSidebar("books")
}

func TestTypesenseProblemsAreShownInTheSidebar(t *testing.T) {
	f := newFakeTypesense(t)
	f.status = 401
	s := f.settings("locked")
	h := multi(t, 150, 40, connection.Typesense(s))
	h.wantSidebar("locked")
	h.wantSidebar("this API key cannot") // the rest is cut by the narrow sidebar
	// The same with the names given: the key may search but not list.
	s.Collections = []string{"books"}
	g := multi(t, 150, 40, connection.Typesense(s))
	g.wantSidebar("books")

	dead := multi(t, 150, 40, connection.Typesense(connection.TypesenseSettings{Name: "dead", Host: "127.0.0.1", Port: 1, APIKey: "k"}))
	dead.wantSidebar("dead")
	dead.wantSidebar("cannot reach")
}
