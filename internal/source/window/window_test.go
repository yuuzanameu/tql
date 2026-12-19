package window

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/source/fake"
	"github.com/yuuzanameu/tql/internal/source/memory"
)

func init() { debounce = time.Millisecond }

// drive runs cmds the way Bubble Tea would: execute, feed the message to
// Update, follow up with whatever that returns, until nothing is left.
func drive(w *Window, cmds ...tea.Cmd) {
	for len(cmds) > 0 {
		c := cmds[0]
		cmds = cmds[1:]
		if c == nil {
			continue
		}
		switch m := c().(type) {
		case tea.BatchMsg:
			cmds = append(cmds, m...)
		default:
			cmds = append(cmds, w.Update(m))
		}
	}
}

func loaded(t *testing.T, rows int, opts ...Option) (*Window, *fake.Source) {
	t.Helper()
	src := fake.New(rows)
	w := New(src, opts...)
	drive(w, w.Init())
	if !w.Ready() {
		t.Fatalf("not ready, err=%v", w.Err())
	}
	return w, src
}

func offsets(src *fake.Source) map[int]int {
	m := map[int]int{}
	for _, q := range src.Calls() {
		m[q.Offset]++
	}
	return m
}

func TestInitialLoad(t *testing.T) {
	w, src := loaded(t, 1000)
	if n, exact := w.Len(); n != 1000 || !exact {
		t.Fatalf("len %d %v", n, exact)
	}
	if _, ok := w.Row(0); !ok {
		t.Error("row 0 should be loaded")
	}
	if c, ok := w.Row(199); !ok || c[0].Text != "200" {
		t.Errorf("row 199: %v %v", c, ok)
	}
	if _, ok := w.Row(200); ok {
		t.Error("row 200 is on an unfetched page")
	}
	if calls := src.Calls(); len(calls) != 1 || calls[0].Offset != 0 || calls[0].Limit != DefaultPageSize {
		t.Errorf("calls %+v", calls)
	}
}

func TestWantFetchesVisibleAndNeighbours(t *testing.T) {
	w, src := loaded(t, 5000)
	cmd := w.Want(450, 480)
	if len(src.Calls()) != 1 {
		t.Fatal("Want itself must not touch the source")
	}
	drive(w, cmd)
	if c, ok := w.Row(450); !ok || c[0].Text != "451" {
		t.Fatalf("row 450: %v %v", c, ok)
	}
	got := offsets(src)
	for _, off := range []int{0, 200, 400, 600} {
		if got[off] != 1 {
			t.Errorf("offset %d fetched %d times, want 1 (all: %v)", off, got[off], got)
		}
	}
	if len(got) != 4 {
		t.Errorf("unexpected pages fetched: %v", got)
	}
}

func TestDebounceOnlyFetchesWhereYouStopped(t *testing.T) {
	w, src := loaded(t, 100_000)
	var cmds []tea.Cmd
	for k := 1; k <= 20; k++ { // a fast drag across the table
		cmds = append(cmds, w.Want(k*2000, k*2000+30))
	}
	drive(w, cmds...)
	got := offsets(src)
	for off := range got {
		if off != 0 && (off < 39_800 || off > 40_200) { // only pages around the final row 40000
			t.Errorf("fetched page at %d, which was only passed over", off)
		}
	}
	if _, ok := w.Row(40_000); !ok {
		t.Error("final position should be loaded")
	}
}

func TestInflightPagesAreNotRequestedTwice(t *testing.T) {
	w, src := loaded(t, 5000)
	tick := w.Want(1000, 1030)
	fetch := w.Update(tick()) // debounce fires: pages are now in flight
	if fetch == nil {
		t.Fatal("expected fetch commands")
	}
	if again := w.Want(1000, 1030); again != nil {
		t.Error("pages already in flight must not be requested again")
	}
	drive(w, fetch)
	for off, n := range offsets(src) {
		if n != 1 {
			t.Errorf("page %d fetched %d times", off, n)
		}
	}
}

func TestStaleGenerationIsDropped(t *testing.T) {
	w, _ := loaded(t, 5000)
	tick := w.Want(1000, 1030)
	oldFetch := w.Update(tick()) // requests for generation 0, not yet answered

	newFirst := w.SetQuery(source.Query{}) // generation 1: cached rows dropped
	if _, ok := w.Row(0); ok {
		t.Fatal("cached rows should be gone after SetQuery")
	}
	drive(w, oldFetch) // late replies from generation 0
	if _, ok := w.Row(1000); ok {
		t.Error("stale reply leaked into the new generation")
	}
	drive(w, newFirst)
	if _, ok := w.Row(0); !ok {
		t.Error("new generation should load")
	}
}

func TestSetQueryKeepsTheRowCount(t *testing.T) {
	w, src := loaded(t, 5000)
	cmd := w.SetQuery(source.Query{Sort: []source.SortKey{{Column: "id", Desc: true}}})
	if n, exact := w.Len(); n != 5000 || !exact {
		t.Fatalf("count dropped while reloading: %d %v", n, exact)
	}
	if !w.Ready() {
		t.Error("the table must keep drawing (with placeholders) while the new order loads")
	}
	drive(w, cmd)
	if c, ok := w.Row(0); !ok || c[0].Text != "5000" {
		t.Errorf("row 0 of the descending order: %v %v", c, ok)
	}
	calls := src.Calls()
	if last := calls[len(calls)-1]; len(last.Sort) != 1 || !last.Sort[0].Desc || last.Offset != 0 {
		t.Errorf("last query %+v", last)
	}
	if w.Caps().MaxSortKeys != 1 {
		t.Error("Caps should come from the source")
	}
}

func TestCacheIsBounded(t *testing.T) {
	w, _ := loaded(t, 100_000, WithMaxPages(4))
	for k := 1; k < 200; k++ {
		drive(w, w.Want(k*400, k*400+30))
		if len(w.pages) > 4 {
			t.Fatalf("cache holds %d pages, max 4", len(w.pages))
		}
	}
	if _, ok := w.Row(199 * 400); !ok {
		t.Error("the most recent position must still be cached")
	}
}

func TestPageSizeNeverExceedsMaxLimit(t *testing.T) {
	src := fake.New(10_000) // errors on limits above 250
	w := New(src, WithPageSize(5000))
	drive(w, w.Init())
	drive(w, w.Want(3000, 3030))
	if w.Err() != nil {
		t.Fatalf("a request exceeded the source's MaxLimit: %v", w.Err())
	}
	for _, q := range src.Calls() {
		if q.Limit > fake.MaxLimit {
			t.Errorf("limit %d", q.Limit)
		}
	}
}

func TestFailuresDoNotLoopAndCanBeRetried(t *testing.T) {
	src := fake.New(5000)
	src.Fail = func(q source.Query) error {
		if q.Offset >= 1000 {
			return errors.New("boom")
		}
		return nil
	}
	w := New(src)
	drive(w, w.Init())
	drive(w, w.Want(2000, 2030))
	if w.Err() == nil {
		t.Fatal("expected an error")
	}
	before := len(src.Calls())
	for range 5 { // the host calls Want after every message
		drive(w, w.Want(2000, 2030))
	}
	if after := len(src.Calls()); after != before {
		t.Fatalf("failed pages were re-requested: %d -> %d calls", before, after)
	}

	src.Fail = nil
	drive(w, w.Retry())
	drive(w, w.Want(2000, 2030))
	if _, ok := w.Row(2000); !ok || w.Err() != nil {
		t.Errorf("retry did not recover: err=%v", w.Err())
	}
}

func TestSchemaFailure(t *testing.T) {
	w := New(failingSchema{})
	drive(w, w.Init())
	if w.Err() == nil || w.Ready() {
		t.Fatal("schema error should surface")
	}
	if cmd := w.Retry(); cmd == nil {
		t.Error("retry should reload the schema")
	}
}

type failingSchema struct{ *fake.Source }

func (failingSchema) Schema(context.Context) (source.Schema, error) {
	return source.Schema{}, errors.New("no schema")
}
func (failingSchema) Caps() source.Caps { return source.Caps{MaxLimit: 10} }

func TestLocalSourceLoadsInOneGo(t *testing.T) {
	var b strings.Builder
	b.WriteString("n\n")
	for range 1000 {
		b.WriteString("x\n")
	}
	src, err := memory.FromCSV(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	w := New(src)
	drive(w, w.Init())
	if _, ok := w.Row(999); !ok {
		t.Fatal("a local source should be fully loaded after the first page")
	}
	if cmd := w.Want(0, 1000); cmd != nil {
		t.Error("nothing is ever missing for a local source")
	}
}

func TestSampleForColumnSizing(t *testing.T) {
	w, _ := loaded(t, 1000)
	s := w.Sample()
	if len(s) != DefaultPageSize || len(s[0]) != 8 {
		t.Fatalf("sample %d rows x %d cols", len(s), len(s[0]))
	}
}

func TestOnlyTheLastWantFires(t *testing.T) {
	w, _ := loaded(t, 100_000)
	first := w.Want(10_000, 10_030)
	second := w.Want(50_000, 50_030) // the pointer kept moving
	if cmd := w.Update(first()); cmd != nil {
		t.Error("a superseded debounce tick must not start any fetch")
	}
	if cmd := w.Update(second()); cmd == nil {
		t.Error("the latest debounce tick must start the fetch")
	}
}

func TestNoPrefetchMarginFetchesOnlyTheVisiblePage(t *testing.T) {
	src := fake.New(5000)
	w := New(src, WithPageSize(100), WithMargin(0))
	drive(w, w.Init())
	drive(w, w.Want(1000, 1030))
	got := offsets(src)
	if len(got) != 2 || got[0] != 1 || got[1000] != 1 {
		t.Errorf("only the first page and the wanted one should be fetched: %v", got)
	}
	// A range spanning two pages fetches exactly those two.
	drive(w, w.Want(1090, 1110))
	got = offsets(src)
	if len(got) != 3 || got[1100] != 1 {
		t.Errorf("want pages 1000 and 1100 only: %v", got)
	}
}

func TestErrInOnlyReportsTheRangeInView(t *testing.T) {
	src := fake.New(5000)
	src.Fail = func(q source.Query) error {
		if q.Offset == 1000 {
			return errors.New("boom")
		}
		return nil
	}
	w := New(src, WithPageSize(100), WithMargin(0))
	drive(w, w.Init())
	drive(w, w.Want(1000, 1030))
	if w.Err() == nil {
		t.Fatal("the failure should be recorded")
	}
	if w.ErrIn(1000, 1100) == nil || w.ErrIn(1090, 1210) == nil {
		t.Error("a range overlapping the failed page reports it")
	}
	if w.ErrIn(0, 100) != nil || w.ErrIn(1100, 1200) != nil {
		t.Error("ranges that do not touch the failed page must not report it")
	}
	if w.ErrIn(5, 5) != nil {
		t.Error("an empty range has no error")
	}
	// A failure to load the first page is reported for every range.
	broken := New(failingSchema{})
	drive(broken, broken.Init())
	if broken.ErrIn(0, 10) == nil || broken.ErrIn(900, 910) == nil {
		t.Error("load-time errors apply everywhere")
	}
}

func TestWindowsIgnoreEachOthersMessages(t *testing.T) {
	// Two windows over different data; every message is delivered to both, as
	// the program broadcasts them.
	a, b := New(fake.New(1000)), New(fake.New(10))
	cmds := []tea.Cmd{a.Init(), b.Init()}
	for len(cmds) > 0 {
		c := cmds[0]
		cmds = cmds[1:]
		if c == nil {
			continue
		}
		switch m := c().(type) {
		case tea.BatchMsg:
			cmds = append(cmds, m...)
		default:
			cmds = append(cmds, a.Update(m), b.Update(m))
		}
	}
	if n, _ := a.Len(); n != 1000 {
		t.Errorf("window a has %d rows, want 1000", n)
	}
	if n, _ := b.Len(); n != 10 {
		t.Errorf("window b has %d rows, want 10 (it took a's page?)", n)
	}
}

func TestCloseStopsRequestsInFlight(t *testing.T) {
	src := fake.New(1000)
	src.Latency = 5 * time.Second
	w := New(src)
	schema := w.Init()()
	fetch := w.Update(schema) // the first page, which will take five seconds
	if fetch == nil {
		t.Fatal("expected a fetch")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- fetch() }()
	time.Sleep(20 * time.Millisecond)
	w.Close()
	select {
	case msg := <-done:
		if pm, ok := msg.(pageMsg); !ok || pm.err == nil {
			t.Errorf("a cancelled fetch should report an error, got %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not cancel the request in flight")
	}
}

func TestValuesKeepTheSourcesOriginalRows(t *testing.T) {
	w, _ := loaded(t, 30)
	vals, ok := w.Values(3)
	if !ok || len(vals) == 0 {
		t.Fatal("row 3 is loaded")
	}
	cells, _ := w.Row(3)
	for i, v := range vals {
		if v.Text != cells[i].Text || v.Null != cells[i].Null {
			t.Errorf("column %d: value %+v does not match the displayed cell %+v", i, v, cells[i])
		}
	}
	if _, ok := w.Values(-1); ok {
		t.Error("negative rows do not exist")
	}
	if _, ok := w.Values(10_000); ok {
		t.Error("rows that are not loaded are not there")
	}
}

func TestAskingForTheSameRangeAgainDoesNotRestartTheWait(t *testing.T) {
	w, src := loaded(t, 5000, WithDebounce(time.Millisecond, time.Hour))
	tick := w.Want(1000, 1030)
	if tick == nil {
		t.Fatal("the first ask schedules the fetch")
	}
	// The host asks again after every message (mouse motion included): none of
	// those may cancel the wait that is already running.
	for range 200 {
		if again := w.Want(1000, 1030); again != nil {
			t.Fatal("the same range is already scheduled: no new wait, no new command")
		}
	}
	drive(w, tick)
	if _, ok := w.Row(1000); !ok {
		t.Errorf("the original wait still delivers the page (fetched %v)", offsets(src))
	}
}

func TestALostWaitIsNotWaitedForForever(t *testing.T) {
	w, _ := loaded(t, 5000, WithDebounce(time.Millisecond, 20*time.Millisecond))
	if tick := w.Want(1000, 1030); tick == nil {
		t.Fatal("scheduled")
	} // ...and the command is dropped by a careless host
	time.Sleep(30 * time.Millisecond)
	if again := w.Want(1000, 1030); again == nil {
		t.Error("after maxWait the same range is asked for again, so a dropped wait cannot strand the page")
	}
}

func TestALoneChangeFetchesAtOnceButABurstIsDebounced(t *testing.T) {
	w, src := loaded(t, 100_000, WithDebounce(30*time.Millisecond, time.Hour), WithLeadingFetch(100*time.Millisecond))
	time.Sleep(110 * time.Millisecond) // a quiet spell
	first := w.Want(10_000, 10_030)
	if first == nil {
		t.Fatal("a command")
	}
	if _, isWait := first().(wantMsg); isWait {
		t.Fatal("the first change after quiet fetches right away, not after the debounce")
	}
	// A burst of changes close behind it is debounced: only where it stops is fetched.
	var cmds []tea.Cmd
	for k := 1; k <= 25; k++ {
		cmds = append(cmds, w.Want(10_000+k*500, 10_000+k*500+30))
	}
	drive(w, append([]tea.Cmd{first}, cmds...)...)
	fetched := offsets(src)
	for off := range fetched {
		first := off >= 9_800 && off <= 10_200 // the immediate fetch, with a page of margin either side
		if off != 0 && !first && (off < 22_000 || off > 22_800) {
			t.Errorf("fetched the page at %d, which the burst only passed over", off)
		}
	}
	if _, ok := w.Row(22_500); !ok {
		t.Errorf("where the burst stopped is loaded (fetched %v)", fetched)
	}
}

func TestWithoutLeadingFetchTheFirstAskIsDebouncedToo(t *testing.T) {
	w, _ := loaded(t, 5000)
	first := w.Want(1000, 1030)
	if _, isWait := first().(wantMsg); !isWait {
		t.Error("the default is to wait")
	}
}
