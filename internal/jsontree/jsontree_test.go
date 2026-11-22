package jsontree

import (
	"fmt"
	"strings"
	"testing"
)

const doc = `{"a":1,"tags":["x","y","z"],"o":{"k":null,"n":[true,{"q":2.50}]},"e":{},"s":"hi"}`

func mustParse(t *testing.T, s string) *Tree {
	t.Helper()
	tr, err := Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// lines renders the visible lines compactly, for comparing.
func lines(t *Tree) []string {
	var out []string
	for p := 0; p < t.Visible(); p++ {
		n := t.Node(t.At(p))
		pre := strings.Repeat(" ", int(n.Depth))
		key := ""
		if n.HasKey {
			key = n.Key + ":"
		}
		switch {
		case n.Kind == Close:
			out = append(out, pre+"close")
		case n.IsContainer():
			kind := "{"
			if n.Kind == Array {
				kind = "["
			}
			fold := ""
			if n.Collapsed && n.N > 0 {
				fold = fmt.Sprintf("…%d", n.N)
			}
			out = append(out, pre+key+kind+fold)
		default:
			out = append(out, pre+key+n.Text)
		}
	}
	return out
}

func TestParseKeepsOrderTypesAndNumberText(t *testing.T) {
	tr := mustParse(t, doc)
	got := strings.Join(lines(tr), "|")
	want := `{| a:1| tags:[|  x|  y|  z| close| o:{|  k:null|  n:[|   true|   {|    q:2.50|   close|  close| close| e:{| s:hi|close`
	if got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if n := tr.Node(0); n.N != 5 || n.Kind != Object {
		t.Errorf("root: %+v", n)
	}
	// An empty container has no closing line and cannot fold.
	for i := 0; i < tr.Len(); i++ {
		if n := tr.Node(i); n.HasKey && n.Key == "e" && (n.End != int32(i) || n.Foldable()) {
			t.Errorf("empty object: %+v", n)
		}
	}
}

func TestScalarsAndTopLevelValues(t *testing.T) {
	for in, want := range map[string]string{`"str"`: "str", `12`: "12", `true`: "true", `null`: "null", `[]`: "[", `[1]`: "["} {
		tr := mustParse(t, in)
		if got := lines(tr)[0]; got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
	if _, err := Parse([]byte(`{"a":`)); err == nil {
		t.Error("truncated input is an error")
	}
	if _, err := Parse([]byte(``)); err == nil {
		t.Error("empty input is an error")
	}
	if _, err := Parse([]byte(`{"a" 1}`)); err == nil {
		t.Error("malformed input is an error")
	}
}

func TestValuesKeepStringContentAndBigNumbers(t *testing.T) {
	tr := mustParse(t, `{"s":"a\"b\n","n":12345678901234567890123,"u":"é"}`)
	got := lines(tr)
	if got[1] != ` s:a"b`+"\n" || got[2] != ` n:12345678901234567890123` || got[3] != ` u:é` {
		t.Errorf("%q", got)
	}
}

func find(t *Tree, key string) int {
	for i := 0; i < t.Len(); i++ {
		if n := t.Node(i); n.HasKey && n.Key == key {
			return i
		}
	}
	return -1
}

func TestFoldingHidesAndRestoresLines(t *testing.T) {
	tr := mustParse(t, doc)
	all := tr.Visible()
	tags := find(tr, "tags")
	if !tr.Collapse(tags) || tr.Collapse(tags) {
		t.Error("collapse reports a change once")
	}
	if tr.Visible() != all-4 { // three elements and the closing line
		t.Errorf("visible %d, was %d", tr.Visible(), all)
	}
	if got := lines(tr)[2]; got != " tags:[…3" {
		t.Errorf("a folded container is one line: %q", got)
	}
	if !tr.Expand(tags) || tr.Visible() != all {
		t.Error("expand brings it back")
	}
	if tr.Collapse(find(tr, "e")) || tr.Collapse(find(tr, "a")) {
		t.Error("scalars and empty containers do not fold")
	}
}

func TestCollapseInsideFoldsEverythingBelowButNotTheNode(t *testing.T) {
	tr := mustParse(t, doc)
	o := find(tr, "o")
	tr.CollapseInside(o)
	got := strings.Join(lines(tr), "|")
	if !strings.Contains(got, "o:{|  k:null|  n:[…2| close") {
		t.Errorf("o stays open, its n folds: %s", got)
	}
	// Folding o first and then collapsing inside it leaves o folded.
	tr = mustParse(t, doc)
	tr.Collapse(find(tr, "o"))
	tr.CollapseInside(find(tr, "o"))
	if !strings.Contains(strings.Join(lines(tr), "|"), "o:{…2") {
		t.Error("a folded node stays folded")
	}
	tr.ExpandAll(find(tr, "o"))
	if strings.Contains(strings.Join(lines(tr), "|"), "…") {
		t.Errorf("shift+right opens everything beneath: %v", lines(tr))
	}
}

func TestCollapseFromDepth(t *testing.T) {
	tr := mustParse(t, doc)
	tr.CollapseFrom(2)
	got := strings.Join(lines(tr), "|")
	if !strings.Contains(got, "tags:[|  x") || !strings.Contains(got, "o:{|  k:null|  n:[…2") {
		t.Errorf("depth 0 and 1 stay open, depth 2 folds: %s", got)
	}
	tr.CollapseFrom(1)
	if got := strings.Join(lines(tr), "|"); !strings.Contains(got, "tags:[…3") || !strings.Contains(got, "o:{…2") {
		t.Errorf("from depth 1: %s", got)
	}
	tr.CollapseFrom(99)
	if strings.Contains(strings.Join(lines(tr), "|"), "…") {
		t.Error("nothing is that deep: everything opens")
	}
}

func TestEveryShowingLineIsAStopClosingBracketsIncluded(t *testing.T) {
	tr := mustParse(t, doc)
	var seen []string
	for p := 0; p >= 0; p = tr.NextStop(p) {
		n := tr.Node(tr.At(p))
		switch {
		case n.Kind == Close:
			seen = append(seen, "end")
		case n.HasKey:
			seen = append(seen, n.Key)
		case n.Idx >= 0:
			seen = append(seen, fmt.Sprint(n.Idx))
		default:
			seen = append(seen, "root")
		}
	}
	// Document order, with each container's closing bracket after its last child.
	want := "root a tags 0 1 2 end o k n 0 1 q end end end e s end"
	if got := strings.Join(seen, " "); got != want {
		t.Errorf("down order:\n got %s\nwant %s", got, want)
	}
	if len(seen) != tr.Visible() {
		t.Error("one stop per showing line")
	}
	// Folding tags drops its elements and its closing bracket from the walk.
	tr.Collapse(find(tr, "tags"))
	p := tr.PosOf(find(tr, "o"))
	if prev := tr.Node(tr.At(tr.PrevStop(p))); prev.Key != "tags" {
		t.Errorf("above o is the folded tags: %+v", prev)
	}
	if tr.PrevStop(0) != -1 || tr.NextStop(tr.Visible()-1) != -1 {
		t.Error("the ends")
	}
}

func TestContainerOfALine(t *testing.T) {
	tr := mustParse(t, doc)
	tags := find(tr, "tags")
	if tr.Container(tags) != tags {
		t.Error("an array is its own container")
	}
	if got := tr.Container(int(tr.Node(tags).End)); got != tags {
		t.Errorf("a closing bracket belongs to what it closes: %d", got)
	}
	if tr.Container(find(tr, "a")) != -1 {
		t.Error("a scalar has none")
	}
}

func TestPathsAndFind(t *testing.T) {
	tr := mustParse(t, doc)
	q := find(tr, "q")
	path := tr.Path(q)
	if len(path) != 4 || path[0].Key != "o" || path[1].Key != "n" || path[2].Idx != 1 || path[3].Key != "q" {
		t.Fatalf("path %+v", path)
	}
	if got := tr.Find(path); got != q {
		t.Errorf("round trip: %d, want %d", got, q)
	}
	// A path into another document lands on the deepest line that exists.
	other := mustParse(t, `{"o":{"n":[1]},"a":2}`)
	got := other.Find(path)
	if n := other.Node(got); n.Kind != Array {
		t.Errorf("the nearest ancestor of a missing place: %+v", n)
	}
	if other.Find(nil) != 0 {
		t.Error("the empty path is the root")
	}
	if got := tr.Path(int(tr.Node(find(tr, "tags")).End)); len(got) != 1 || got[0].Key != "tags" {
		t.Errorf("a closing line's path is its container's: %+v", got)
	}
}

func TestRevealUnfoldsAnAncestor(t *testing.T) {
	tr := mustParse(t, doc)
	tr.CollapseFrom(0)
	q := find(tr, "q")
	if tr.At(tr.PosOf(q)) == q {
		t.Fatal("hidden to begin with")
	}
	tr.Reveal(q)
	if tr.At(tr.PosOf(q)) != q {
		t.Error("Reveal shows it")
	}
}

func TestLargeDocumentFoldsQuickly(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"rows":[`)
	for i := 0; i < 100000; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"id":%d,"tags":["a","b"],"v":{"x":%d}}`, i, i)
	}
	b.WriteString(`]}`)
	tr := mustParse(t, b.String())
	if tr.Len() < 800000 {
		t.Fatalf("only %d lines", tr.Len())
	}
	tr.CollapseFrom(2)
	tr.ExpandAll(0)
	tr.CollapseInside(0)
	if tr.Visible() > 10 {
		t.Errorf("everything below the root folded: %d lines", tr.Visible())
	}
}

func TestJSONOfAValueIsIndentedAndFaithful(t *testing.T) {
	tr := mustParse(t, `{"a":1,"s":"x \"q\" <b>","n":null,"o":{"k":[1,{"z":true}],"e":{}},"arr":[]}`)
	got := tr.JSON(0)
	want := "{\n  \"a\": 1,\n  \"s\": \"x \\\"q\\\" <b>\",\n  \"n\": null,\n  \"o\": {\n    \"k\": [\n      1,\n      {\n        \"z\": true\n      }\n    ],\n    \"e\": {}\n  },\n  \"arr\": []\n}"
	if got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
	// A sub-tree is indented from its own root, and the result parses back.
	o := find(tr, "o")
	sub := tr.JSON(o)
	if !strings.HasPrefix(sub, "{\n  \"k\": [") {
		t.Errorf("sub-tree: %q", sub)
	}
	if _, err := Parse([]byte(sub)); err != nil {
		t.Errorf("round trip: %v", err)
	}
	// A closing bracket stands for its container.
	if tr.JSON(int(tr.Node(o).End)) != sub {
		t.Error("the closing bracket yanks its container")
	}
}

func TestValueKeyAndPathText(t *testing.T) {
	tr := mustParse(t, `{"user":{"first name":"Ann","tags":["a","b"],"id":7},"1x":null}`)
	first := -1
	for i := 0; i < tr.Len(); i++ {
		if tr.Node(i).Key == "first name" {
			first = i
		}
	}
	if tr.Value(first) != "Ann" {
		t.Errorf("a string's value has no quotes: %q", tr.Value(first))
	}
	if tr.PathText(first) != `.user["first name"]` {
		t.Errorf("path %q", tr.PathText(first))
	}
	if tr.KeyText(first) != "first name" {
		t.Errorf("key %q", tr.KeyText(first))
	}
	b := -1
	for i := 0; i < tr.Len(); i++ {
		if tr.Node(i).Idx == 1 {
			b = i
		}
	}
	if tr.PathText(b) != ".user.tags[1]" || tr.KeyText(b) != "1" || tr.Value(b) != "b" {
		t.Errorf("array element: %q %q %q", tr.PathText(b), tr.KeyText(b), tr.Value(b))
	}
	if got := tr.PathText(find(tr, "1x")); got != `["1x"]` {
		t.Errorf("a key that is not an identifier: %q", got)
	}
	if tr.PathText(0) != "." || tr.KeyText(0) != "" {
		t.Error("the root")
	}
	id := find(tr, "id")
	if tr.Value(id) != "7" {
		t.Errorf("number %q", tr.Value(id))
	}
	if v := tr.Value(find(tr, "tags")); v != "[\n  \"a\",\n  \"b\"\n]" {
		t.Errorf("a container is JSON: %q", v)
	}
}

func TestSearchMatchesKeysAndValuesIgnoringCase(t *testing.T) {
	tr := mustParse(t, `{"Name":"Ann Lee","tags":["lee","Z"],"o":{"lee":null,"n":10,"flag":true}}`)
	names := func(q string) []string {
		var out []string
		for _, i := range tr.Search(q) {
			n := tr.Node(i)
			switch {
			case n.HasKey:
				out = append(out, n.Key)
			default:
				out = append(out, n.Text)
			}
		}
		return out
	}
	if got := strings.Join(names("LEE"), ","); got != "Name,lee,lee" {
		t.Errorf("keys and values, in document order: %s", got)
	}
	if got := strings.Join(names("tru"), ","); got != "flag" {
		t.Errorf("booleans match by text (the line is the key flag): %s", got)
	}
	if got := strings.Join(names("10"), ","); got != "n" {
		t.Errorf("numbers: %s", got)
	}
	if len(tr.Search("")) != 0 || len(tr.Search("zzz")) != 0 {
		t.Error("nothing for an empty query or a miss")
	}
	// A container matches by its key only, never by its brackets or its children's text.
	if got := names("tags"); len(got) != 1 {
		t.Errorf("%v", got)
	}
	u := mustParse(t, `{"café":"NAÏVE","名前":"x"}`)
	if len(u.Search("CAFÉ")) != 1 || len(u.Search("naïve")) != 1 || len(u.Search("名")) != 1 {
		t.Error("non-ASCII queries fold too")
	}
}

func TestContainsFold(t *testing.T) {
	for _, c := range []struct {
		s, sub string
		want   bool
	}{{"Hello", "ell", true}, {"Hello", "LL", true}, {"Hello", "lo!", false}, {"", "a", false}, {"abc", "", true}, {"ab", "abc", false}} {
		if got := ContainsFold(c.s, c.sub); got != c.want {
			t.Errorf("ContainsFold(%q, %q) = %v", c.s, c.sub, got)
		}
	}
}
