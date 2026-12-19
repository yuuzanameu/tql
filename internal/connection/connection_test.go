package connection

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/source/fake"
)

func write(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

var ctx = context.Background()

func TestFileConnection(t *testing.T) {
	p := write(t, "people.csv", "id,name\n1,ann\n2,bob\n3,cy\n")
	c := File(p, "")
	if c.Name() != "people.csv" || c.Kind() != "file" {
		t.Fatalf("%q %q", c.Name(), c.Kind())
	}
	objs, err := c.Objects(ctx)
	if err != nil || len(objs) != 1 || objs[0] != (Object{Name: "people.csv", Count: 3}) {
		t.Fatalf("objects %+v %v", objs, err)
	}
	src, err := c.Open(ctx, objs[0])
	if err != nil {
		t.Fatal(err)
	}
	page, err := src.Fetch(ctx, source.Query{})
	if err != nil || len(page.Rows) != 3 {
		t.Fatalf("rows %d %v", len(page.Rows), err)
	}
	if Title(c, objs[0]) != "people.csv" {
		t.Errorf("a file's tab is just its name, got %q", Title(c, objs[0]))
	}
}

func TestJSONFileWithAnExplicitFormat(t *testing.T) {
	p := write(t, "export", `[{"a":1},{"a":2}]`) // no extension
	if _, err := File(p, "").Objects(ctx); err == nil {
		t.Error("an unknown extension needs -format")
	}
	objs, err := File(p, "json").Objects(ctx)
	if err != nil || objs[0].Count != 2 {
		t.Errorf("%+v %v", objs, err)
	}
}

func TestTheFileIsReadOnceAndKept(t *testing.T) {
	p := write(t, "a.csv", "x\n1\n")
	c := File(p, "")
	a, _ := c.Objects(ctx)
	if err := os.WriteFile(p, []byte("x\n1\n2\n3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := c.Objects(ctx)
	if a[0].Count != 1 || b[0].Count != 1 {
		t.Errorf("a loaded file is kept, not re-read: %d then %d", a[0].Count, b[0].Count)
	}
	s1, _ := c.Open(ctx, a[0])
	s2, _ := c.Open(ctx, a[0])
	if s1 != s2 {
		t.Error("Open must hand out the same loaded source")
	}
}

func TestAFailedLoadIsNotRememberedSoRetryWorks(t *testing.T) {
	p := write(t, "bad.json", `{"not":"an array"}`)
	c := File(p, "")
	_, err := c.Objects(ctx)
	if err == nil || !strings.Contains(err.Error(), "expected a JSON array at the root") {
		t.Fatalf("first attempt: %v", err)
	}
	if strings.Contains(err.Error(), p) {
		t.Errorf("the error should not repeat the path (the sidebar names the file already): %v", err)
	}
	// The user fixes the file and retries.
	if err := os.WriteFile(p, []byte(`[{"a":1}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	objs, err := c.Objects(ctx)
	if err != nil || objs[0].Count != 1 {
		t.Fatalf("retry: %+v %v", objs, err)
	}
}

func TestOpenReturnsAnErrorNotATypedNil(t *testing.T) {
	// The Go trap: returning a nil *Source as a source.Source makes a non-nil
	// interface that panics when used. A failed Open must give a true nil.
	c := File(filepath.Join(t.TempDir(), "gone.csv"), "")
	src, err := c.Open(ctx, Object{Name: "gone.csv"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if src != nil {
		t.Fatalf("a failed Open returned a non-nil source: %#v", src)
	}
}

func TestOpeningAnUnknownObject(t *testing.T) {
	p := write(t, "a.csv", "x\n1\n")
	for _, c := range []Connection{File(p, ""), FromSource("s", "generated", 1, fake.New(1))} {
		if _, err := c.Open(ctx, Object{Name: "nope"}); err == nil || !strings.Contains(err.Error(), `no object "nope"`) {
			t.Errorf("%s: %v", c.Name(), err)
		}
	}
}

func TestFromSourceAndGenerated(t *testing.T) {
	g := Generated(5000, 12, 0)
	if g.Name() != "generated rows" || g.Kind() != "generated" {
		t.Fatalf("%q %q", g.Name(), g.Kind())
	}
	objs, err := g.Objects(ctx)
	if err != nil || objs[0].Count != 5000 {
		t.Fatalf("%+v %v", objs, err)
	}
	src, err := g.Open(ctx, objs[0])
	if err != nil {
		t.Fatal(err)
	}
	sch, _ := src.Schema(ctx)
	if len(sch.Columns) != 12 {
		t.Errorf("columns %d", len(sch.Columns))
	}
	unknown := FromSource("x", "file", -1, fake.New(1))
	if o, _ := unknown.Objects(ctx); o[0].Count != -1 {
		t.Errorf("an unknown count stays -1: %d", o[0].Count)
	}
}

func TestTitle(t *testing.T) {
	same := FromSource("a.csv", "file", 1, fake.New(1))
	if got := Title(same, Object{Name: "a.csv"}); got != "a.csv" {
		t.Errorf("%q", got)
	}
	if got := Title(same, Object{Name: "books"}); got != "books" {
		t.Errorf("%q", got)
	}
}

func TestListingIsSafeToCallConcurrently(t *testing.T) {
	c := File(write(t, "a.csv", "x\n1\n2\n"), "")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if o, err := c.Objects(ctx); err != nil || o[0].Count != 2 {
				t.Errorf("%+v %v", o, err)
			}
		}()
	}
	wg.Wait()
}

func TestOneOffConnectionsAreFilesAndGeneratedRows(t *testing.T) {
	file := File(write(t, "a.csv", "x\n1\n"), "")
	generated := Generated(10, 0, 0)
	server := FromSource("prod", "typesense", -1, fake.New(1))
	if !OneOff(file) || !OneOff(generated) {
		t.Error("files and generated rows are one-offs")
	}
	if OneOff(server) {
		t.Error("a server is a saved connection")
	}
	if file.Kind() != KindFile || generated.Kind() != KindGenerated {
		t.Errorf("%q %q", file.Kind(), generated.Kind())
	}
}
