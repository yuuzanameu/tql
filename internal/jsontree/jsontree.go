// Package jsontree holds a parsed JSON document as a flat list of lines in
// document order, one per value plus one per closing bracket, with folding done by
// a flag on a container: a folded container hides the lines up to its end. That is
// what makes a large document cheap to browse: folding and unfolding touch a flag
// and a list of visible lines, never a tree of objects, and drawing reads only the
// lines on screen. It knows nothing about the terminal.
package jsontree

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Kind is what a line is.
type Kind uint8

const (
	Object Kind = iota
	Array
	String
	Number
	Bool
	Null
	Close // the closing bracket of a container that has children
)

// Node is one line of the document.
type Node struct {
	Kind      Kind
	Depth     int32  // nesting: 0 for the root
	Parent    int32  // the enclosing container, -1 for the root
	End       int32  // the last line of this value (its Close for a container with children)
	N         int32  // children, for a container
	Idx       int32  // position in the enclosing array, -1 otherwise
	HasKey    bool   // a member of an object
	Key       string // its name
	Text      string // a scalar's text: the string's value, the number as written, true, false or null
	Collapsed bool   // folded: the lines between this and End are hidden
}

// IsContainer reports whether the line opens an object or array.
func (n Node) IsContainer() bool { return n.Kind == Object || n.Kind == Array }

// Foldable reports whether the line is a container with something to fold.
func (n Node) Foldable() bool { return n.IsContainer() && n.N > 0 }

// Tree is a document.
type Tree struct {
	nodes []Node
	vis   []int32 // indexes of the lines that are showing, ascending
	ver   int     // changes whenever the showing lines do
}

// Parse reads one JSON document. Key order and number text are kept as written.
func Parse(b []byte) (*Tree, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	t := &Tree{}
	type frame struct {
		idx       int32
		obj       bool
		expectKey bool
		pending   string
	}
	var stack []frame

	// add appends a line for a value that starts here, filling in its place in the
	// enclosing container.
	add := func(n Node) int32 {
		n.Depth, n.Parent, n.Idx = int32(len(stack)), -1, -1
		if len(stack) > 0 {
			top := &stack[len(stack)-1]
			n.Parent = top.idx
			p := &t.nodes[top.idx]
			if top.obj {
				n.HasKey, n.Key = true, top.pending
			} else {
				n.Idx = p.N
			}
			p.N++
		}
		i := int32(len(t.nodes))
		n.End = i
		t.nodes = append(t.nodes, n)
		return i
	}
	valueDone := func() {
		if len(stack) > 0 && stack[len(stack)-1].obj {
			stack[len(stack)-1].expectKey = true
		}
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch tk := tok.(type) {
		case json.Delim:
			switch tk {
			case '{', '[':
				k := Object
				if tk == '[' {
					k = Array
				}
				i := add(Node{Kind: k})
				stack = append(stack, frame{idx: i, obj: k == Object, expectKey: k == Object})
			default: // } or ]
				f := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if t.nodes[f.idx].N > 0 {
					c := int32(len(t.nodes))
					t.nodes = append(t.nodes, Node{Kind: Close, Depth: int32(len(stack)), Parent: f.idx, End: c, Idx: -1})
					t.nodes[f.idx].End = c
				}
				valueDone()
			}
		default:
			if len(stack) > 0 {
				top := &stack[len(stack)-1]
				if top.obj && top.expectKey {
					s, _ := tok.(string)
					top.pending, top.expectKey = s, false
					continue
				}
			}
			switch v := tk.(type) {
			case string:
				add(Node{Kind: String, Text: v})
			case json.Number:
				add(Node{Kind: Number, Text: v.String()})
			case bool:
				if v {
					add(Node{Kind: Bool, Text: "true"})
				} else {
					add(Node{Kind: Bool, Text: "false"})
				}
			default:
				add(Node{Kind: Null, Text: "null"})
			}
			valueDone()
		}
	}
	if len(t.nodes) == 0 {
		return nil, errors.New("empty document")
	}
	if len(stack) != 0 {
		return nil, errors.New("unexpected end of JSON")
	}
	t.rebuild()
	return t, nil
}

// Len is the number of lines, showing or not.
func (t *Tree) Len() int { return len(t.nodes) }

// Node returns line i.
func (t *Tree) Node(i int) Node { return t.nodes[i] }

// rebuild recomputes which lines are showing.
func (t *Tree) rebuild() {
	t.ver++
	t.vis = t.vis[:0]
	for i := 0; i < len(t.nodes); {
		t.vis = append(t.vis, int32(i))
		if n := t.nodes[i]; n.Collapsed && n.N > 0 {
			i = int(n.End) + 1
		} else {
			i++
		}
	}
}

// Version changes whenever the set of lines showing does, so something worked out
// from it (a layout) knows when to be worked out again.
func (t *Tree) Version() int { return t.ver }

// Visible is the number of lines showing.
func (t *Tree) Visible() int { return len(t.vis) }

// At returns the line at visible position p.
func (t *Tree) At(p int) int { return int(t.vis[p]) }

// PosOf returns the visible position of line i, or the position of the folded
// container that hides it (the nearest showing line at or before i).
func (t *Tree) PosOf(i int) int {
	p := sort.Search(len(t.vis), func(k int) bool { return int(t.vis[k]) > i }) - 1
	return max(p, 0)
}

// Collapse folds container i. It reports whether anything changed.
func (t *Tree) Collapse(i int) bool {
	n := &t.nodes[i]
	if !n.Foldable() || n.Collapsed {
		return false
	}
	n.Collapsed = true
	t.rebuild()
	return true
}

// Expand unfolds container i.
func (t *Tree) Expand(i int) bool {
	n := &t.nodes[i]
	if !n.Foldable() || !n.Collapsed {
		return false
	}
	n.Collapsed = false
	t.rebuild()
	return true
}

// ExpandAll unfolds container i and everything inside it.
func (t *Tree) ExpandAll(i int) {
	t.setFolds(i, true, false)
	t.rebuild()
}

// CollapseInside folds every container inside i, at any depth, leaving i's own
// state alone: on a key holding an object, its nested values fold up and the
// object's own members stay listed.
func (t *Tree) CollapseInside(i int) {
	t.setFolds(i, false, true)
	t.rebuild()
}

// CollapseFrom folds every container at depth d or deeper, and opens the rest:
// the starting state of a document.
func (t *Tree) CollapseFrom(d int) {
	for i := range t.nodes {
		if n := &t.nodes[i]; n.Foldable() {
			n.Collapsed = int(n.Depth) >= d
		}
	}
	t.rebuild()
}

func (t *Tree) setFolds(i int, includeSelf, collapsed bool) {
	n := t.nodes[i]
	if !n.IsContainer() {
		return
	}
	for j := i; j <= int(n.End); j++ {
		if j == i && !includeSelf {
			continue
		}
		if m := &t.nodes[j]; m.Foldable() {
			m.Collapsed = collapsed
		}
	}
}

// Part is one step of a path: an object member by name, or an array element by
// position.
type Part struct {
	Key string
	Idx int
	Obj bool
}

// Path is the steps from the root to line i (the container, for a closing line).
func (t *Tree) Path(i int) []Part {
	if t.nodes[i].Kind == Close {
		i = int(t.nodes[i].Parent)
	}
	var rev []Part
	for ; i >= 0 && t.nodes[i].Parent >= 0; i = int(t.nodes[i].Parent) {
		n := t.nodes[i]
		rev = append(rev, Part{Key: n.Key, Idx: int(n.Idx), Obj: n.HasKey})
	}
	for a, b := 0, len(rev)-1; a < b; a, b = a+1, b-1 {
		rev[a], rev[b] = rev[b], rev[a]
	}
	return rev
}

// Find walks a path from the root and returns the line it reaches, or the deepest
// line that exists along it (so a cursor can follow "the same place" into a
// different document).
func (t *Tree) Find(path []Part) int {
	cur := 0
	for _, p := range path {
		n := t.nodes[cur]
		if !n.Foldable() {
			break
		}
		found := -1
		for c := cur + 1; c < int(n.End); c = int(t.nodes[c].End) + 1 {
			m := t.nodes[c]
			if (p.Obj && m.HasKey && m.Key == p.Key) || (!p.Obj && !m.HasKey && int(m.Idx) == p.Idx) {
				found = c
				break
			}
		}
		if found < 0 {
			break
		}
		cur = found
	}
	return cur
}

// Reveal unfolds whatever hides line i so that it is showing.
func (t *Tree) Reveal(i int) {
	changed := false
	for p := int(t.nodes[i].Parent); p >= 0; p = int(t.nodes[p].Parent) {
		if t.nodes[p].Collapsed {
			t.nodes[p].Collapsed, changed = false, true
		}
	}
	if changed {
		t.rebuild()
	}
}

// NextStop returns the visible position after p, or -1 at the end. Every line
// that is showing is a place the cursor can rest, closing brackets included: from
// a closing bracket a container can be folded as well as from its opening line.
func (t *Tree) NextStop(p int) int {
	if p+1 < len(t.vis) {
		return p + 1
	}
	return -1
}

// PrevStop returns the visible position before p, or -1 at the start.
func (t *Tree) PrevStop(p int) int {
	if p > 0 {
		return p - 1
	}
	return -1
}

// Container returns the container a line belongs to: the line itself for an
// object or array, the container it closes for a closing bracket, -1 for a scalar.
func (t *Tree) Container(i int) int {
	switch n := t.nodes[i]; {
	case n.Kind == Close:
		return int(n.Parent)
	case n.IsContainer():
		return i
	}
	return -1
}

// ---- text of a line ----------------------------------------------------------

func marshal(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // this is for pasting, not for a web page
	if err := enc.Encode(v); err != nil {
		return "null"
	}
	return string(bytes.TrimRight(b.Bytes(), "\n"))
}

// JSON is the value at line i written as JSON, indented two spaces a level: a
// container is its whole subtree. A closing bracket stands for its container.
func (t *Tree) JSON(i int) string {
	if c := t.Container(i); c >= 0 {
		i = c
	}
	var b strings.Builder
	t.write(&b, i, 0)
	return b.String()
}

func (t *Tree) write(b *strings.Builder, i, depth int) {
	n := t.nodes[i]
	switch n.Kind {
	case String:
		b.WriteString(marshal(n.Text))
	case Number, Bool, Null:
		b.WriteString(n.Text)
	default:
		open, shut := "{", "}"
		if n.Kind == Array {
			open, shut = "[", "]"
		}
		if n.N == 0 {
			b.WriteString(open + shut)
			return
		}
		b.WriteString(open)
		pad := strings.Repeat("  ", depth+1)
		first := true
		for c := i + 1; c < int(n.End); c = int(t.nodes[c].End) + 1 {
			if !first {
				b.WriteString(",")
			}
			first = false
			b.WriteString("\n" + pad)
			if t.nodes[c].HasKey {
				b.WriteString(marshal(t.nodes[c].Key) + ": ")
			}
			t.write(b, c, depth+1)
		}
		b.WriteString("\n" + strings.Repeat("  ", depth) + shut)
	}
}

// Value is the text a "copy the value" gives: a string as it is (no quotes), a
// scalar as written, a container as JSON.
func (t *Tree) Value(i int) string {
	if c := t.Container(i); c >= 0 {
		return t.JSON(c)
	}
	return t.nodes[i].Text
}

// KeyText is the line's key, or its position in its array; empty for the root.
func (t *Tree) KeyText(i int) string {
	if c := t.Container(i); c >= 0 {
		i = c
	}
	switch n := t.nodes[i]; {
	case n.HasKey:
		return n.Key
	case n.Idx >= 0:
		return strconv.Itoa(int(n.Idx))
	}
	return ""
}

var identifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// PathText writes the path to line i the way jq and fx do: .a.b[2], with a key
// that is not a plain identifier as ["a key"]. The root is ".".
func (t *Tree) PathText(i int) string {
	var b strings.Builder
	for _, p := range t.Path(i) {
		switch {
		case p.Obj && identifier.MatchString(p.Key):
			b.WriteString("." + p.Key)
		case p.Obj:
			b.WriteString("[" + marshal(p.Key) + "]")
		default:
			b.WriteString("[" + strconv.Itoa(p.Idx) + "]")
		}
	}
	if b.Len() == 0 {
		return "."
	}
	return b.String()
}

// ---- search ----------------------------------------------------------------------

// ContainsFold reports whether s contains sub, ignoring case.
func ContainsFold(s, sub string) bool {
	if sub == "" {
		return true
	}
	ascii := true
	for i := 0; i < len(sub); i++ {
		if sub[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if !ascii {
		return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
	}
	lower := func(c byte) byte {
		if c >= 'A' && c <= 'Z' {
			return c + 32
		}
		return c
	}
	n := len(sub)
	for i := 0; i+n <= len(s); i++ {
		j := 0
		for j < n && lower(s[i+j]) == lower(sub[j]) {
			j++
		}
		if j == n {
			return true
		}
	}
	return false
}

// Search lists, in document order, the lines whose key or value contains q,
// ignoring case: keys of objects, and the text of strings, numbers, booleans and
// null. (Closing brackets and the brackets of containers do not match.)
func (t *Tree) Search(q string) []int {
	if q == "" {
		return nil
	}
	var out []int
	for i := range t.nodes {
		n := &t.nodes[i]
		if n.Kind == Close {
			continue
		}
		if (n.HasKey && ContainsFold(n.Key, q)) || (!n.IsContainer() && ContainsFold(n.Text, q)) {
			out = append(out, i)
		}
	}
	return out
}
