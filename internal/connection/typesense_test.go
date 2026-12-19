package connection

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/yuuzanameu/tql/internal/source/typesense"
)

func tsServer(t *testing.T, h http.HandlerFunc) TypesenseSettings {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port := 0
	for _, c := range u.Port() {
		port = port*10 + int(c-'0')
	}
	return TypesenseSettings{Host: u.Hostname(), Port: port, APIKey: "k"}
}

func jsonReply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func TestATypesenseConnectionListsCollectionsWithCounts(t *testing.T) {
	s := tsServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonReply(w, 200, `[{"name":"zebras","num_documents":3,"fields":[]},{"name":"books","num_documents":1200,"fields":[]}]`)
	})
	c := Typesense(s)
	if c.Kind() != KindTypesense || OneOff(c) {
		t.Error("a saved connection")
	}
	objs, err := c.Objects(context.Background())
	if err != nil || len(objs) != 2 || objs[0] != (Object{Name: "books", Count: 1200}) || objs[1] != (Object{Name: "zebras", Count: 3}) {
		t.Errorf("sorted by name, with counts: %v %v", objs, err)
	}
	if c.Name() != s.Host+":"+itoa(s.Port) {
		t.Errorf("the default name is host:port: %q", c.Name())
	}
	named := s
	named.Name = "prod"
	if Typesense(named).Name() != "prod" {
		t.Error("a given name wins")
	}
	if got := c.(TypesenseEditable).TypesenseSettings(); got.Host != s.Host || got.Port != s.Port || got.APIKey != "k" || got.Name != "" {
		t.Errorf("settings round trip: %+v", got)
	}
	if Title(c, Object{Name: "books"}) != "books" {
		t.Error("a tab is titled by the collection alone")
	}
}

func itoa(n int) string {
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestAKeyThatCannotListFallsBackToTheNamedCollections(t *testing.T) {
	s := tsServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonReply(w, 401, `{"message":"Forbidden - a valid `+"`x-typesense-api-key`"+` header must be sent."}`)
	})
	s.Collections = []string{"books", "authors"}
	objs, err := Typesense(s).Objects(context.Background())
	if err != nil || len(objs) != 2 || objs[0] != (Object{Name: "books", Count: -1}) || objs[1] != (Object{Name: "authors", Count: -1}) {
		t.Errorf("the configured names, counts unknown, in the order given: %v %v", objs, err)
	}
	s.Collections = nil
	_, err = Typesense(s).Objects(context.Background())
	if err == nil || !strings.Contains(err.Error(), "cannot list collections") || !strings.Contains(err.Error(), "collections = [") {
		t.Errorf("it says what to do about it: %v", err)
	}
}

func TestOtherListingFailuresAreShownAsTheyAre(t *testing.T) {
	s := tsServer(t, func(w http.ResponseWriter, r *http.Request) { jsonReply(w, 500, `{"message":"boom"}`) })
	if _, err := Typesense(s).Objects(context.Background()); err == nil || err.Error() != "boom" {
		t.Errorf("%v", err)
	}
	dead := TypesenseSettings{Host: "127.0.0.1", Port: 1, APIKey: "k"}
	if _, err := Typesense(dead).Objects(context.Background()); err == nil || !strings.Contains(err.Error(), "cannot reach") {
		t.Errorf("%v", err)
	}
}

func TestOpeningACollectionGivesASource(t *testing.T) {
	s := tsServer(t, func(w http.ResponseWriter, r *http.Request) { jsonReply(w, 200, `{"name":"books","fields":[]}`) })
	c := Typesense(s)
	src, err := c.Open(context.Background(), Object{Name: "books"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := src.(*typesense.Source); !ok {
		t.Errorf("%T", src)
	}
	if caps := src.Caps(); caps.MaxSortKeys != 3 || caps.Local {
		t.Errorf("caps %+v", caps)
	}
	if _, err := c.Open(context.Background(), Object{}); err == nil {
		t.Error("an object with no name")
	}
}
