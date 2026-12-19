package typesense

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yuuzanameu/tql/internal/source"
)

// server is a stand-in Typesense: it records requests and answers from a script.
type server struct {
	t        *testing.T
	mu       sync.Mutex
	requests []*http.Request
	handler  func(w http.ResponseWriter, r *http.Request)
	ts       *httptest.Server
}

func newServer(t *testing.T, h func(w http.ResponseWriter, r *http.Request)) *server {
	t.Helper()
	s := &server{t: t, handler: h}
	s.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.Clone(r.Context()))
		s.mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(s.ts.Close)
	return s
}

func (s *server) client(key string) *Client {
	u, _ := url.Parse(s.ts.URL)
	host, port := u.Hostname(), u.Port()
	p := 0
	for _, c := range port {
		p = p*10 + int(c-'0')
	}
	return New(Config{Host: host, Port: p, APIKey: key})
}

func (s *server) last() *http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[len(s.requests)-1]
}

func (s *server) count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.requests) }

func reply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

const booksSchema = `{"name":"books","num_documents":1200,"default_sorting_field":"year","enable_nested_fields":true,"fields":[
 {"name":"title","type":"string","optional":false,"facet":false,"sort":false},
 {"name":"authors","type":"string[]","sort":false},
 {"name":"year","type":"int32","sort":true},
 {"name":"rating","type":"float","optional":true,"sort":true},
 {"name":"in_print","type":"bool","sort":true},
 {"name":"genre","type":"string","facet":true,"sort":true},
 {"name":"location","type":"geopoint","optional":true,"sort":true},
 {"name":"meta","type":"object","optional":true,"sort":false},
 {"name":"meta.tags","type":"string[]","optional":true},
 {"name":"meta.dims.w","type":"int64","optional":true,"sort":true},
 {"name":"embedding","type":"float[]","num_dim":384,"optional":true},
 {"name":"author_id","type":"string","reference":"authors.id","sort":false,"index":false}
]}`

func TestListingCollections(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, `[`+booksSchema+`,{"name":"authors","num_documents":17,"fields":[]}]`)
	})
	cols, err := srv.client("k3y").Collections(context.Background())
	if err != nil || len(cols) != 2 || cols[0].Name != "books" || cols[0].NumDocuments != 1200 || cols[1].NumDocuments != 17 {
		t.Fatalf("%+v %v", cols, err)
	}
	r := srv.last()
	if r.URL.Path != "/collections" || r.Method != "GET" {
		t.Errorf("%s %s", r.Method, r.URL.Path)
	}
	if r.Header.Get("X-TYPESENSE-API-KEY") != "k3y" {
		t.Errorf("the key goes in the header, never the URL: %v %s", r.Header, r.URL)
	}
	if strings.Contains(r.URL.String(), "k3y") {
		t.Error("the key must not appear in the URL")
	}
}

func TestSchemaMapping(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) { reply(w, 200, booksSchema) })
	src := NewSource(srv.client("k"), "books")
	sch, err := src.Schema(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]source.Column{}
	var order []string
	for _, c := range sch.Columns {
		byName[c.Name] = c
		order = append(order, c.Name)
	}
	if got := strings.Join(order, " "); got != "id title authors year rating in_print genre location meta embedding author_id" {
		t.Errorf("id first, then the schema's order, without nested children:\n%s", got)
	}
	if sch.KeyCol != 0 || byName["id"].Flags&source.PrimaryKey == 0 || byName["id"].Flags&source.Sortable != 0 {
		t.Errorf("id is the key and is not sortable: %+v", byName["id"])
	}
	check := func(name string, kind source.Kind, label string, sortable bool) {
		t.Helper()
		c := byName[name]
		if c.Kind != kind || c.Label != label || (c.Flags&source.Sortable != 0) != sortable {
			t.Errorf("%s: %+v, want kind %v label %q sortable %v", name, c, kind, label, sortable)
		}
	}
	check("title", source.KindText, "string", false)
	check("authors", source.KindJSON, "string[]", false)
	check("year", source.KindNumber, "int32", true)
	check("rating", source.KindNumber, "float", true)
	check("in_print", source.KindBool, "bool", true)
	check("genre", source.KindText, "string", true)
	check("location", source.KindGeo, "geopoint", false) // geopoints do not sort with a plain field name
	check("meta", source.KindJSON, "object", false)
	check("embedding", source.KindUnknown, "vector", false)
	if byName["rating"].Flags&source.Nullable == 0 || byName["genre"].Flags&source.Facet == 0 {
		t.Error("optional and facet flags")
	}
	if c := byName["author_id"]; c.Flags&source.Reference == 0 || c.Ref != "authors.id" || c.Flags&source.Unindexed == 0 {
		t.Errorf("reference and unindexed: %+v", c)
	}
	// The schema is read once.
	n := srv.count()
	_, _ = src.Schema(context.Background())
	if srv.count() != n {
		t.Error("a schema that was read is cached")
	}
	if c := src.Caps(); c.MaxSortKeys != 3 || c.MaxLimit != 250 || c.Local {
		t.Errorf("caps %+v", c)
	}
}

func searchBody(found, outOf int, docs ...string) string {
	hits := make([]string, len(docs))
	for i, d := range docs {
		hits[i] = `{"document":` + d + `}`
	}
	return `{"found":` + itoa(found) + `,"out_of":` + itoa(outOf) + `,"page":1,"search_cutoff":false,"hits":[` + strings.Join(hits, ",") + `]}`
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func routed(search func(w http.ResponseWriter, r *http.Request)) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/documents/search") {
			search(w, r)
			return
		}
		reply(w, 200, booksSchema)
	}
}

func TestFetchBuildsTheRequestAndMapsDocuments(t *testing.T) {
	srv := newServer(t, routed(func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, searchBody(1200, 1200,
			`{"id":"7","title":"Dune","authors":["Frank","Herbert"],"year":1965,"rating":4.5,"in_print":true,"genre":"scifi","location":[48.85,2.35],"meta":{"isbn":"9","dims":{"w":10}}}`,
			`{"id":"9007199254740993","title":"Big <id> & \"quotes\"","year":1900,"in_print":false,"genre":"noir"}`))
	}))
	src := NewSource(srv.client("k"), "books")
	page, err := src.Fetch(context.Background(), source.Query{Offset: 200, Limit: 2, Sort: []source.SortKey{{Column: "year", Desc: true}, {Column: "genre"}}})
	if err != nil {
		t.Fatal(err)
	}
	q := srv.last().URL.Query()
	for k, want := range map[string]string{"q": "*", "offset": "200", "limit": "2", "sort_by": "year:desc,genre:asc", "exclude_fields": "embedding"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q (%s)", k, q.Get(k), want, srv.last().URL.RawQuery)
		}
	}
	if srv.last().URL.Path != "/collections/books/documents/search" {
		t.Errorf("path %s", srv.last().URL.Path)
	}
	if page.Offset != 200 || len(page.Rows) != 2 || !page.Total.Known || page.Total.N != 1200 || !page.Total.Exact {
		t.Errorf("page %+v", page)
	}
	cols := []string{"id", "title", "authors", "year", "rating", "in_print", "genre", "location", "meta", "embedding", "author_id"}
	row := page.Rows[0]
	if len(row) != len(cols) {
		t.Fatalf("%d cells for %d columns", len(row), len(cols))
	}
	text := func(r []source.Value, name string) source.Value {
		for i, c := range cols {
			if c == name {
				return r[i]
			}
		}
		t.Fatalf("no %s", name)
		return source.Value{}
	}
	for name, want := range map[string]string{
		"id": "7", "title": "Dune", "authors": `["Frank","Herbert"]`, "year": "1965", "rating": "4.5",
		"in_print": "true", "genre": "scifi", "location": "[48.85,2.35]", "meta": `{"dims":{"w":10},"isbn":"9"}`,
	} {
		if got := text(row, name); got.Text != want || got.Null {
			t.Errorf("%s: %+v, want %q", name, got, want)
		}
	}
	if v := text(row, "authors"); v.Raw == nil {
		t.Error("an array keeps its structure for the JSON viewer")
	}
	if v := text(row, "year"); v.Raw != nil {
		t.Error("a scalar has no Raw: its column's kind types it")
	}
	if v := text(row, "embedding"); v.Text != "(vector)" || v.Null {
		t.Errorf("a vector column is a placeholder: %+v", v)
	}
	second := page.Rows[1]
	if got := text(second, "id"); got.Text != "9007199254740993" {
		t.Errorf("a large number is not rounded through a float: %q", got.Text)
	}
	if got := text(second, "title"); got.Text != `Big <id> & "quotes"` {
		t.Errorf("text is not HTML-escaped: %q", got.Text)
	}
	for _, name := range []string{"rating", "location", "meta", "author_id"} {
		if v := text(second, name); !v.Null {
			t.Errorf("a field the document lacks is NULL: %s %+v", name, v)
		}
	}
}

func TestFetchLimitIsClampedAndSortIsChecked(t *testing.T) {
	srv := newServer(t, routed(func(w http.ResponseWriter, r *http.Request) { reply(w, 200, searchBody(5, 5)) }))
	src := NewSource(srv.client("k"), "books")
	if _, err := src.Fetch(context.Background(), source.Query{Limit: 0}); err != nil {
		t.Fatal(err)
	}
	if srv.last().URL.Query().Get("limit") != "250" {
		t.Errorf("no limit means a full page: %s", srv.last().URL.RawQuery)
	}
	if _, err := src.Fetch(context.Background(), source.Query{Limit: 9999}); err != nil {
		t.Fatal(err)
	}
	if srv.last().URL.Query().Get("limit") != "250" {
		t.Error("never more than the server serves")
	}
	if srv.last().URL.Query().Has("sort_by") {
		t.Error("no sort asked, none sent: the server's own order")
	}
	n := srv.count()
	for _, keys := range [][]source.SortKey{{{Column: "title"}}, {{Column: "authors"}}, {{Column: "nope"}}, {{Column: "location"}}, {{Column: "id"}}} {
		if _, err := src.Fetch(context.Background(), source.Query{Sort: keys}); err == nil || !strings.Contains(err.Error(), "cannot sort") {
			t.Errorf("%v: sorting on a column the collection does not sort on is refused here: %v", keys, err)
		}
	}
	four := []source.SortKey{{Column: "year"}, {Column: "rating"}, {Column: "in_print"}, {Column: "genre"}}
	if _, err := src.Fetch(context.Background(), source.Query{Sort: four}); err == nil {
		t.Error("four sort keys")
	}
	if srv.count() != n {
		t.Error("a refused sort sends nothing")
	}
}

func TestACappedResultIsReportedAsNotExact(t *testing.T) {
	// A key with limit_hits set serves 100 of 1200 found: past it, no documents.
	srv := newServer(t, routed(func(w http.ResponseWriter, r *http.Request) {
		off := r.URL.Query().Get("offset")
		switch off {
		case "0":
			var docs []string
			for i := 0; i < 50; i++ {
				docs = append(docs, `{"id":"`+itoa(i)+`","title":"t","year":1900,"in_print":true,"genre":"g"}`)
			}
			reply(w, 200, searchBody(1200, 1200, docs...))
		case "50":
			var docs []string
			for i := 0; i < 50; i++ {
				docs = append(docs, `{"id":"`+itoa(50+i)+`","title":"t","year":1900,"in_print":true,"genre":"g"}`)
			}
			reply(w, 200, searchBody(1200, 1200, docs...))
		default:
			reply(w, 200, searchBody(1200, 1200))
		}
	}))
	src := NewSource(srv.client("k"), "books")
	p0, _ := src.Fetch(context.Background(), source.Query{Offset: 0, Limit: 50})
	if p0.Total.N != 1200 || !p0.Total.Exact {
		t.Errorf("full pages say nothing about a cap: %+v", p0.Total)
	}
	p2, _ := src.Fetch(context.Background(), source.Query{Offset: 100, Limit: 50})
	if len(p2.Rows) != 0 || p2.Total.N != 100 || p2.Total.Exact || !p2.Total.Known {
		t.Errorf("past the cap the count is where the rows stop, not exact: %+v", p2.Total)
	}
	// The same when the cap falls inside a page.
	srv2 := newServer(t, routed(func(w http.ResponseWriter, r *http.Request) {
		var docs []string
		for i := 0; i < 10; i++ {
			docs = append(docs, `{"id":"`+itoa(i)+`","title":"t","year":1900,"in_print":true,"genre":"g"}`)
		}
		reply(w, 200, searchBody(1200, 1200, docs...))
	}))
	p, _ := NewSource(srv2.client("k"), "books").Fetch(context.Background(), source.Query{Offset: 90, Limit: 20})
	if len(p.Rows) != 10 || p.Total.N != 100 || p.Total.Exact {
		t.Errorf("a short page with matches unseen: %d rows, %+v", len(p.Rows), p.Total)
	}
	// An honestly short last page is exact.
	srv3 := newServer(t, routed(func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, searchBody(1203, 1203, `{"id":"1","title":"t","year":1,"in_print":true,"genre":"g"}`, `{"id":"2","title":"t","year":1,"in_print":true,"genre":"g"}`, `{"id":"3","title":"t","year":1,"in_print":true,"genre":"g"}`))
	}))
	last, _ := NewSource(srv3.client("k"), "books").Fetch(context.Background(), source.Query{Offset: 1200, Limit: 250})
	if len(last.Rows) != 3 || last.Total.N != 1203 || !last.Total.Exact {
		t.Errorf("the real end: %+v", last.Total)
	}
}

func TestASearchCutoffIsNotExact(t *testing.T) {
	srv := newServer(t, routed(func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, `{"found":10,"out_of":10,"search_cutoff":true,"hits":[]}`)
	}))
	p, _ := NewSource(srv.client("k"), "books").Fetch(context.Background(), source.Query{Limit: 10})
	if p.Total.Exact {
		t.Error("the server gave up early: the figure is a lower bound")
	}
}

func TestErrorsCarryTheServersOwnWords(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   string
	}{
		{401, `{"message": "Forbidden - a valid ` + "`x-typesense-api-key`" + ` header must be sent."}`, "Forbidden"},
		{404, `{"message": "Not Found"}`, "Not Found"},
		{422, `{"message": "Only upto 250 hits can be fetched per page."}`, "Only upto 250"},
		{500, `<html>oops</html>`, "Internal Server Error"},
		{503, ``, "Service Unavailable"},
		{400, `plain text problem`, "plain text problem"},
	}
	for _, c := range cases {
		srv := newServer(t, func(w http.ResponseWriter, r *http.Request) { reply(w, c.status, c.body) })
		_, err := srv.client("k").Collections(context.Background())
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%d: %v, want it to say %q", c.status, err, c.want)
		}
		var e *Error
		if !asError(err, &e) || e.Status != c.status {
			t.Errorf("%d: the status is kept", c.status)
		}
	}
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) { reply(w, 401, `{"message":"no"}`) })
	if _, err := srv.client("k").Collections(context.Background()); !Forbidden(err) || NotFound(err) {
		t.Error("Forbidden")
	}
	srv = newServer(t, func(w http.ResponseWriter, r *http.Request) { reply(w, 404, `{"message":"no"}`) })
	if _, err := srv.client("k").Collection(context.Background(), "x"); !NotFound(err) || Forbidden(err) {
		t.Error("NotFound")
	}
	srv = newServer(t, func(w http.ResponseWriter, r *http.Request) { reply(w, 200, `not json`) })
	if _, err := srv.client("k").Collections(context.Background()); err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Errorf("garbage: %v", err)
	}
}

func asError(err error, target **Error) bool {
	e, ok := err.(*Error)
	if ok {
		*target = e
	}
	return ok
}

func TestUnreachableServersGetAReadableError(t *testing.T) {
	c := New(Config{Host: "127.0.0.1", Port: 1, APIKey: "k"}) // nothing listens on port 1
	_, err := c.Collections(context.Background())
	if err == nil || !strings.Contains(err.Error(), "cannot reach http://127.0.0.1:1") || strings.Contains(err.Error(), "dial tcp") {
		t.Errorf("%v", err)
	}
	slow := newServer(t, func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond); reply(w, 200, "[]") })
	u, _ := url.Parse(slow.ts.URL)
	port := 0
	for _, ch := range u.Port() {
		port = port*10 + int(ch-'0')
	}
	c = New(Config{Host: u.Hostname(), Port: port, APIKey: "k", Timeout: 50 * time.Millisecond})
	if _, err := c.Collections(context.Background()); err == nil || !strings.Contains(err.Error(), "did not answer in time") {
		t.Errorf("a timeout: %v", err)
	}
	// A cancelled context is reported as such, not as an unreachable server.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := slow.client("k").Collections(ctx); err != context.Canceled {
		t.Errorf("cancelled: %v", err)
	}
}

func TestAddressAndDefaults(t *testing.T) {
	for _, c := range []struct {
		cfg  Config
		want string
	}{
		{Config{Host: "h"}, "http://h:8108"},
		{Config{Host: "h", Port: 443, Protocol: "HTTPS"}, "https://h:443"},
		{Config{Host: " h ", Port: 8108, Path: "typesense/"}, "http://h:8108/typesense"},
		{Config{Host: "::1", Port: 9}, "http://[::1]:9"},
	} {
		if got := New(c.cfg).Address(); got != c.want {
			t.Errorf("%+v: %s, want %s", c.cfg, got, c.want)
		}
	}
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) { reply(w, 200, `{"name":"a b/c","fields":[]}`) })
	_, _ = srv.client("k").Collection(context.Background(), "a b/c")
	if got := srv.last().URL.EscapedPath(); got != "/collections/a%20b%2Fc" {
		t.Errorf("collection names are escaped: %s", got)
	}
}

func TestASearchOnlyKeyStillBrowsesFromASample(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/documents/search") {
			reply(w, 200, searchBody(3, 3,
				`{"id":"1","name":"ann","age":31,"tags":["a"],"extra":null}`,
				`{"id":"2","name":"bob","active":true,"extra":"x"}`,
				`{"id":"3","name":"cy","age":40,"note":null}`))
			return
		}
		reply(w, 401, `{"message":"Forbidden - a valid `+"`x-typesense-api-key`"+` header must be sent."}`)
	})
	src := NewSource(srv.client("search-only"), "people")
	sch, err := src.Schema(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	kinds := map[string]source.Kind{}
	for _, c := range sch.Columns {
		names = append(names, c.Name)
		kinds[c.Name] = c.Kind
		if c.Flags&source.Sortable != 0 {
			t.Errorf("which fields sort is not known, so none is offered: %s", c.Name)
		}
	}
	if got := strings.Join(names, " "); got != "id active age extra name note tags" {
		t.Errorf("id first, the rest sorted: %s", got)
	}
	if kinds["age"] != source.KindNumber || kinds["active"] != source.KindBool || kinds["name"] != source.KindText || kinds["tags"] != source.KindJSON {
		t.Errorf("kinds come from the values: %v", kinds)
	}
	if kinds["extra"] != source.KindText {
		t.Errorf("a key that is null in one document takes its type from another: %v", kinds["extra"])
	}
	if kinds["note"] != source.KindUnknown {
		t.Errorf("null everywhere: unknown: %v", kinds["note"])
	}
	page, err := src.Fetch(context.Background(), source.Query{Limit: 10})
	if err != nil || len(page.Rows) != 3 {
		t.Fatalf("%v %v", page, err)
	}
	// Other failures to read the schema are real errors.
	srv404 := newServer(t, func(w http.ResponseWriter, r *http.Request) { reply(w, 404, `{"message":"Not Found"}`) })
	if _, err := NewSource(srv404.client("k"), "gone").Schema(context.Background()); !NotFound(err) {
		t.Errorf("a missing collection is an error: %v", err)
	}
	// And a failure is not remembered: the next call tries again.
	var fail = true
	flaky := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if fail {
			reply(w, 500, `{"message":"boom"}`)
			return
		}
		reply(w, 200, booksSchema)
	})
	fs := NewSource(flaky.client("k"), "books")
	if _, err := fs.Schema(context.Background()); err == nil {
		t.Fatal("first call fails")
	}
	fail = false
	if _, err := fs.Schema(context.Background()); err != nil {
		t.Errorf("retry works: %v", err)
	}
}

func TestWildcardFieldsAddColumnsFoundInTheData(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/documents/search") {
			reply(w, 200, searchBody(2, 2, `{"id":"1","title":"a","attr_color":"red","attr_size":3}`, `{"id":"2","title":"b","attr_color":"blue","zzz":true}`))
			return
		}
		reply(w, 200, `{"name":"things","fields":[{"name":"title","type":"string","sort":true},{"name":"attr_.*","type":"auto"},{"name":".*","type":"auto"}]}`)
	})
	sch, err := NewSource(srv.client("k"), "things").Schema(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range sch.Columns {
		names = append(names, c.Name)
	}
	if got := strings.Join(names, " "); got != "id title attr_color attr_size zzz" {
		t.Errorf("the pattern fields are replaced by the columns the documents have: %s", got)
	}
}

// ---- against a real server, when there is one ------------------------------------

// TQL_TYPESENSE_TEST="http://127.0.0.1:18108|xyz" runs these against a server that has
// a "books" collection of 1200 documents (see PLAN.md); without it they are skipped.
func realClient(t *testing.T) *Client {
	t.Helper()
	spec := os.Getenv("TQL_TYPESENSE_TEST")
	if spec == "" {
		t.Skip("set TQL_TYPESENSE_TEST=http://host:port|apikey to run against a real Typesense")
	}
	addr, key, _ := strings.Cut(spec, "|")
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	port := 0
	for _, ch := range u.Port() {
		port = port*10 + int(ch-'0')
	}
	return New(Config{Host: u.Hostname(), Port: port, Protocol: u.Scheme, APIKey: key})
}

func TestRealServerBrowseAndSort(t *testing.T) {
	c := realClient(t)
	ctx := context.Background()
	cols, err := c.Collections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, col := range cols {
		found = found || (col.Name == "books" && col.NumDocuments == 1200)
	}
	if !found {
		t.Fatalf("no books collection with 1200 documents: %+v", cols)
	}
	src := NewSource(c, "books")
	sch, err := src.Schema(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, col := range sch.Columns {
		if strings.Contains(col.Name, ".") {
			t.Errorf("nested child %s listed", col.Name)
		}
	}
	p, err := src.Fetch(ctx, source.Query{Offset: 0, Limit: 5, Sort: []source.SortKey{{Column: "year", Desc: true}, {Column: "genre"}}})
	if err != nil || len(p.Rows) != 5 || p.Total.N != 1200 || !p.Total.Exact {
		t.Fatalf("%v %+v", err, p)
	}
	yearCol := -1
	for i, col := range sch.Columns {
		if col.Name == "year" {
			yearCol = i
		}
	}
	prev := "9999"
	for _, r := range p.Rows {
		if r[yearCol].Text > prev {
			t.Errorf("sorted by year descending: %s after %s", r[yearCol].Text, prev)
		}
		prev = r[yearCol].Text
	}
	// Paging: two adjacent pages do not overlap.
	a, _ := src.Fetch(ctx, source.Query{Offset: 0, Limit: 100, Sort: []source.SortKey{{Column: "year"}, {Column: "genre"}}})
	b, _ := src.Fetch(ctx, source.Query{Offset: 100, Limit: 100, Sort: []source.SortKey{{Column: "year"}, {Column: "genre"}}})
	if len(a.Rows) != 100 || len(b.Rows) != 100 {
		t.Fatalf("%d %d", len(a.Rows), len(b.Rows))
	}
	if _, err := src.Fetch(ctx, source.Query{Limit: 1, Sort: []source.SortKey{{Column: "title"}}}); err == nil {
		t.Error("title does not sort")
	}
	end, err := src.Fetch(ctx, source.Query{Offset: 1190, Limit: 250})
	if err != nil || len(end.Rows) != 10 || end.Total.N != 1200 || !end.Total.Exact {
		t.Errorf("the end of the collection: %v %d %+v", err, len(end.Rows), end.Total)
	}
	if _, err := New(Config{Host: c.base[strings.Index(c.base, "//")+2 : strings.LastIndex(c.base, ":")], Port: 18108, APIKey: "wrong"}).Collections(ctx); !Forbidden(err) {
		t.Errorf("a wrong key: %v", err)
	}
}

// TQL_TYPESENSE_SEARCHONLY_KEY is a key allowed only documents:search (see
// TQL_TYPESENSE_TEST above for the server).
func TestRealServerSearchOnlyKey(t *testing.T) {
	c := realClient(t)
	key := os.Getenv("TQL_TYPESENSE_SEARCHONLY_KEY")
	if key == "" {
		t.Skip("set TQL_TYPESENSE_SEARCHONLY_KEY to a documents:search-only key")
	}
	c.key = key
	ctx := context.Background()
	if _, err := c.Collections(ctx); !Forbidden(err) {
		t.Fatalf("a search-only key cannot list: %v", err)
	}
	src := NewSource(c, "books")
	sch, err := src.Schema(ctx)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, col := range sch.Columns {
		names[col.Name] = true
		if col.Flags&source.Sortable != 0 {
			t.Errorf("no sort arrows without a schema: %s", col.Name)
		}
	}
	for _, want := range []string{"id", "title", "year", "genre", "meta"} {
		if !names[want] {
			t.Errorf("column %s found from the sample", want)
		}
	}
	p, err := src.Fetch(ctx, source.Query{Limit: 10})
	if err != nil || len(p.Rows) != 10 || p.Total.N != 1200 {
		t.Errorf("browsing works: %v %+v", err, p.Total)
	}
}

// A scoped key can embed limit_hits: the server then stops serving documents at
// that count while "found" still says how many matched.
func TestRealServerLimitHitsInAScopedKey(t *testing.T) {
	c := realClient(t)
	parent := os.Getenv("TQL_TYPESENSE_SEARCHONLY_KEY")
	if parent == "" {
		t.Skip("needs TQL_TYPESENSE_SEARCHONLY_KEY as the parent of a scoped key")
	}
	params := `{"limit_hits":120}`
	mac := hmac.New(sha256.New, []byte(parent))
	mac.Write([]byte(params))
	digest := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	c.key = base64.StdEncoding.EncodeToString([]byte(digest + parent[:4] + params))
	src := NewSource(c, "books")
	ctx := context.Background()
	first, err := src.Fetch(ctx, source.Query{Offset: 0, Limit: 100})
	if err != nil || len(first.Rows) != 100 || first.Total.N != 1200 || !first.Total.Exact {
		t.Fatalf("under the cap: %v %d %+v", err, len(first.Rows), first.Total)
	}
	second, err := src.Fetch(ctx, source.Query{Offset: 100, Limit: 100})
	if err != nil || len(second.Rows) != 20 || second.Total.N != 120 || second.Total.Exact {
		t.Errorf("the cap falls inside this page: %v %d rows, %+v", err, len(second.Rows), second.Total)
	}
	third, _ := src.Fetch(ctx, source.Query{Offset: 200, Limit: 100})
	if len(third.Rows) != 0 || third.Total.N != 200 {
		t.Logf("past the cap the server serves nothing (%d rows, total %+v)", len(third.Rows), third.Total)
	}
}

func TestDescribeListsFieldsWithTheirOptions(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) { reply(w, 200, booksSchema) })
	st, err := NewSource(srv.client("k"), "books").Describe(context.Background())
	if err != nil || len(st.Sections) != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	sec := st.Sections[0]
	if sec.Name != "Columns" || strings.Join(sec.Columns, ",") != "Name,Type,Optional,Facet,Index,Sort,Reference" {
		t.Errorf("the headings are Typesense's own: %v", sec.Columns)
	}
	row := func(name string) []source.Value {
		for _, r := range sec.Rows {
			if r[0].Text == name {
				return r
			}
		}
		t.Fatalf("no %s in %v", name, sec.Rows)
		return nil
	}
	if id := row("id"); id[1].Text != "string" || id[4].Text != "✓" {
		t.Errorf("id is always there: %+v", id)
	}
	if g := row("genre"); g[3].Text != "✓" || g[5].Text != "✓" || g[2].Text != "" {
		t.Errorf("genre is a sortable facet: %+v", g)
	}
	if a := row("author_id"); a[4].Text != "" || a[6].Text != "authors.id" {
		t.Errorf("an unindexed reference: %+v", a)
	}
	if r := row("rating"); r[2].Text != "✓" {
		t.Errorf("optional: %+v", r)
	}
	for _, r := range sec.Rows {
		if strings.HasPrefix(r[0].Text, "meta.") {
			t.Errorf("a child of an object field is not its own row: %s", r[0].Text)
		}
	}
}

func TestDescribeFallsBackToTheGenericColumnsForAKeyThatCannotDescribe(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/collections/books/documents") {
			reply(w, 200, `{"found":1,"hits":[{"document":{"id":"1","title":"x"}}]}`)
			return
		}
		reply(w, 401, `{"message":"Forbidden"}`)
	})
	st, err := NewSource(srv.client("k"), "books").Describe(context.Background())
	if err != nil || len(st.Sections) != 1 || st.Sections[0].Columns[0] != "Name" {
		t.Fatalf("%+v %v", st, err)
	}
	var names []string
	for _, r := range st.Sections[0].Rows {
		names = append(names, r[0].Text)
	}
	if strings.Join(names, ",") != "id,title" {
		t.Errorf("columns found in the documents: %v", names)
	}
}
