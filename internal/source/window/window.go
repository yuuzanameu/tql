// Package window adapts a source.Source to the table widget's Data interface.
//
// It keeps a bounded cache of fixed-size pages and fetches only what is about
// to be visible. Requests are de-duplicated, debounced (so dragging a
// scrollbar across millions of rows does not fire a request per cell) and
// tagged with a generation so replies that arrive after the query changed are
// dropped.
//
// A Window is used from the Bubble Tea event loop only: every method except
// the commands it returns must be called from Update/View. The commands
// themselves touch nothing but the (immutable) source.
package window

import (
	"context"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/table"
)

const (
	// DefaultPageSize is the number of rows per fetched page.
	DefaultPageSize = 200
	// DefaultMaxPages bounds the cache (pages, not rows).
	DefaultMaxPages = 64

	// maxWait bounds how long a stream of Want calls may postpone a fetch.
	maxWait = 250 * time.Millisecond
	// localPageSize loads an in-memory source in one go.
	localPageSize = 1 << 30
)

// nextID gives every Window a unique identity. Commands deliver their results
// as ordinary messages that the program broadcasts, so each message carries the
// ID of the window it belongs to and every other window ignores it.
var nextID atomic.Int64

// debounce is how long the wanted range must stay put before missing pages are
// fetched. A variable so tests can shorten it.
var debounce = 40 * time.Millisecond

type page struct {
	rows  [][]table.Cell
	raw   [][]source.Value // the rows as the source returned them (nested values intact)
	stamp int              // last time this page was in the wanted range (for LRU eviction)
}

// Window implements table.Data over a source.Source.
type Window struct {
	id       int64
	src      source.Source
	pageSize int
	maxPages int
	margin   int // extra pages fetched either side of what is visible
	local    bool

	ctx    context.Context
	cancel context.CancelFunc
	gen    int
	query  source.Query // sort etc.; Offset/Limit are filled in per page

	schema    source.Schema
	hasSchema bool
	loaded    bool // the first page of this generation has arrived
	total     source.Total
	pages     map[int]*page
	inflight  map[int]struct{}
	failed    map[int]error
	err       error
	stamp     int
	ver       int // changes whenever the cached rows do (see Version)

	// How Want waits. debounce is how long the wanted range must stay put before
	// missing pages are fetched; maxWait stops constant motion from starving the
	// fetch; leading, when set, fetches at once the first time the range changes
	// after that long a quiet spell (so a lone page flip is not delayed), leaving
	// only the changes that follow close on its heels to be debounced.
	debounce, maxWait, leading time.Duration
	lastChange                 time.Time

	// Debounce state for Want.
	wantSeq   int
	wantLo    int
	wantHi    int
	wantSince time.Time
}

var _ table.Data = (*Window)(nil)

// Option configures a Window.
type Option func(*Window)

// WithPageSize sets the page size (clamped to the source's MaxLimit).
func WithPageSize(n int) Option { return func(w *Window) { w.pageSize = n } }

// WithMargin sets how many extra pages are prefetched on each side of the
// visible range (default 1). Use 0 when the UI shows one page at a time.
func WithMargin(n int) Option { return func(w *Window) { w.margin = max(n, 0) } }

// WithDebounce sets how long the wanted range must stay put before missing pages
// are fetched, and the longest a stream of changes may postpone the fetch. Use a
// longer wait when each fetch is expensive and the range can change in bursts,
// such as paging with a held key.
func WithDebounce(wait, max time.Duration) Option {
	return func(w *Window) { w.debounce, w.maxWait = wait, max }
}

// WithLeadingFetch makes the first change of the wanted range after a quiet spell
// of at least quiet fetch immediately instead of waiting out the debounce.
func WithLeadingFetch(quiet time.Duration) Option {
	return func(w *Window) { w.leading = quiet }
}

// WithMaxPages sets how many pages the cache may hold.
func WithMaxPages(n int) Option { return func(w *Window) { w.maxPages = n } }

func New(src source.Source, opts ...Option) *Window {
	w := &Window{
		id:       nextID.Add(1),
		src:      src,
		pageSize: DefaultPageSize,
		maxPages: DefaultMaxPages,
		margin:   1,
		debounce: debounce,
		maxWait:  maxWait,
		pages:    map[int]*page{},
		inflight: map[int]struct{}{},
		failed:   map[int]error{},
	}
	for _, o := range opts {
		o(w)
	}
	caps := src.Caps()
	if caps.MaxLimit > 0 {
		w.pageSize = min(w.pageSize, caps.MaxLimit)
	}
	if caps.Local {
		w.local, w.pageSize = true, localPageSize
	}
	w.pageSize = max(w.pageSize, 1)
	w.maxPages = max(w.maxPages, 1)
	w.ctx, w.cancel = context.WithCancel(context.Background())
	return w
}

// ---- messages -------------------------------------------------------------

type schemaMsg struct {
	win    int64
	gen    int
	schema source.Schema
	err    error
}

type pageMsg struct {
	win  int64
	gen  int
	idx  int
	page source.Page
	err  error
}

type wantMsg struct {
	win int64
	seq int
}

// ---- commands -------------------------------------------------------------

// Init loads the schema, then the first page. Return it from your Init.
func (w *Window) Init() tea.Cmd {
	src, ctx, gen, id := w.src, w.ctx, w.gen, w.id
	return func() tea.Msg {
		s, err := src.Schema(ctx)
		return schemaMsg{win: id, gen: gen, schema: s, err: err}
	}
}

func (w *Window) fetchCmd(idx int) tea.Cmd {
	src, ctx, gen, id := w.src, w.ctx, w.gen, w.id
	q := w.query
	q.Offset = idx * w.pageSize
	q.Limit = w.pageSize
	if w.local {
		q.Limit = 0 // everything
	}
	return func() tea.Msg {
		p, err := src.Fetch(ctx, q)
		return pageMsg{win: id, gen: gen, idx: idx, page: p, err: err}
	}
}

// request marks pages in flight and returns the commands that fetch them.
func (w *Window) request(idxs []int) tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(idxs))
	for _, idx := range idxs {
		w.inflight[idx] = struct{}{}
		cmds = append(cmds, w.fetchCmd(idx))
	}
	return tea.Batch(cmds...)
}

// Update handles this package's messages; pass every message through it and
// batch the returned command.
func (w *Window) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case schemaMsg:
		if msg.win != w.id || msg.gen != w.gen {
			return nil
		}
		if msg.err != nil {
			w.err = msg.err
			return nil
		}
		w.schema, w.hasSchema, w.err = msg.schema, true, nil
		return w.request([]int{0})

	case pageMsg:
		if msg.win != w.id || msg.gen != w.gen {
			return nil // reply to a query that has since changed
		}
		delete(w.inflight, msg.idx)
		if msg.err != nil {
			w.failed[msg.idx] = msg.err
			w.err = msg.err
			return nil
		}
		rows := make([][]table.Cell, len(msg.page.Rows))
		for i, r := range msg.page.Rows {
			rows[i] = make([]table.Cell, len(r))
			for j, v := range r {
				rows[i][j] = table.Cell{Text: v.Text, Null: v.Null}
			}
		}
		w.stamp++
		w.pages[msg.idx] = &page{rows: rows, raw: msg.page.Rows, stamp: w.stamp}
		w.ver++
		w.total, w.loaded = msg.page.Total, true
		if len(w.failed) == 0 {
			w.err = nil
		}
		w.evict()
		return nil

	case wantMsg:
		if msg.win != w.id || msg.seq != w.wantSeq {
			return nil // superseded by a later Want
		}
		w.wantSince = time.Time{}
		return w.request(w.missing(w.neededPages(w.wantLo, w.wantHi)))
	}
	return nil
}

// SetQuery changes the query (for now only sorting): it cancels outstanding
// requests, drops the cached rows and reloads from the top. Replies still in
// flight are ignored by generation.
//
// The row count is kept: sorting does not change it, and keeping it means the
// table shows placeholders while the new order loads instead of collapsing.
func (w *Window) SetQuery(q source.Query) tea.Cmd {
	w.cancel()
	w.ctx, w.cancel = context.WithCancel(context.Background())
	w.gen++
	w.query = source.Query{Sort: q.Sort}
	w.pages = map[int]*page{}
	w.ver++
	w.inflight = map[int]struct{}{}
	w.failed = map[int]error{}
	w.err = nil // loaded and total are kept, see above
	w.wantSeq++
	w.wantSince = time.Time{}
	return w.request([]int{0})
}

// Retry clears recorded failures so the next Want fetches again.
func (w *Window) Retry() tea.Cmd {
	w.failed = map[int]error{}
	w.err = nil
	switch {
	case !w.hasSchema:
		return w.Init()
	case !w.loaded:
		if _, busy := w.inflight[0]; !busy {
			return w.request([]int{0})
		}
	}
	return nil
}

// ---- table.Data -----------------------------------------------------------

// Len reports the number of rows. It is 0 until the first page arrives.
func (w *Window) Len() (int, bool) {
	if !w.loaded {
		return 0, false
	}
	if w.total.Known {
		return w.total.N, w.total.Exact
	}
	end := 0
	for idx, p := range w.pages {
		end = max(end, idx*w.pageSize+len(p.rows))
	}
	return end, false
}

func (w *Window) Row(i int) ([]table.Cell, bool) {
	if i < 0 {
		return nil, false
	}
	p := w.pages[i/w.pageSize]
	if p == nil || i%w.pageSize >= len(p.rows) {
		return nil, false
	}
	return p.rows[i%w.pageSize], true
}

// Version changes whenever the rows the window holds do (a page arrived, was
// evicted, or the query changed), so something derived from the rows, such as a
// filtered view, knows when to be rebuilt.
func (w *Window) Version() int { return w.ver }

// Values returns row i as the source returned it, with nested values intact
// (source.Value.Raw), for anything that inspects a row beyond its display text.
// The slice is the source's own: do not modify it.
func (w *Window) Values(i int) ([]source.Value, bool) {
	if i < 0 {
		return nil, false
	}
	p := w.pages[i/w.pageSize]
	if p == nil || i%w.pageSize >= len(p.raw) {
		return nil, false
	}
	return p.raw[i%w.pageSize], true
}

// Want declares rows [lo, hi) about to be visible. It returns a command only
// when pages are missing, and then only after the range has settled.
func (w *Window) Want(lo, hi int) tea.Cmd {
	if !w.loaded || hi <= lo {
		return nil // the first page also tells us the total; Init/SetQuery load it
	}
	first, last := w.neededPages(lo, hi)
	for idx := first; idx <= last; idx++ {
		if p := w.pages[idx]; p != nil {
			w.stamp++
			p.stamp = w.stamp
		}
	}
	if len(w.missing(first, last)) == 0 {
		w.wantSeq++ // cancel any pending debounce
		w.wantSince = time.Time{}
		return nil
	}

	if !w.wantSince.IsZero() && lo == w.wantLo && hi == w.wantHi && time.Since(w.wantSince) < w.maxWait {
		// The same range was asked for already and its fetch is waiting out the
		// debounce. Asking again (as the host does after every message, mouse motion
		// included) must not restart the wait.
		return nil
	}
	w.wantSeq++
	w.wantLo, w.wantHi = lo, hi
	now := time.Now()
	changedAfterQuiet := w.leading > 0 && now.Sub(w.lastChange) >= w.leading
	w.lastChange = now
	if w.wantSince.IsZero() {
		w.wantSince = now
	}
	if changedAfterQuiet || now.Sub(w.wantSince) >= w.maxWait {
		// A lone change, or constant motion that must not starve the fetch.
		w.wantSince = time.Time{}
		return w.request(w.missing(first, last))
	}
	seq, id := w.wantSeq, w.id
	return tea.Tick(w.debounce, func(time.Time) tea.Msg { return wantMsg{win: id, seq: seq} })
}

// ---- helpers --------------------------------------------------------------

// neededPages is the page range covering [lo, hi) plus the configured margin
// either side, so scrolling in either direction usually finds its data ready.
func (w *Window) neededPages(lo, hi int) (first, last int) {
	first = max(lo/w.pageSize-w.margin, 0)
	last = (hi-1)/w.pageSize + w.margin
	if n, _ := w.Len(); n > 0 {
		last = min(last, (n-1)/w.pageSize)
	}
	return first, last
}

// missing lists pages in [first, last] that are neither cached, in flight nor
// known to fail.
func (w *Window) missing(first, last int) []int {
	var out []int
	for idx := first; idx <= last; idx++ {
		if w.pages[idx] != nil {
			continue
		}
		if _, busy := w.inflight[idx]; busy {
			continue
		}
		if _, bad := w.failed[idx]; bad {
			continue
		}
		out = append(out, idx)
	}
	return out
}

// evict drops the least recently wanted pages beyond maxPages, never touching
// the range currently wanted.
func (w *Window) evict() {
	keepFirst, keepLast := -1, -2
	if w.wantHi > w.wantLo {
		keepFirst, keepLast = w.neededPages(w.wantLo, w.wantHi)
	}
	for len(w.pages) > w.maxPages {
		victim, oldest := -1, int(^uint(0)>>1)
		for idx, p := range w.pages {
			if idx >= keepFirst && idx <= keepLast {
				continue
			}
			if p.stamp < oldest {
				victim, oldest = idx, p.stamp
			}
		}
		if victim < 0 {
			return // everything left is wanted; allow the overshoot
		}
		delete(w.pages, victim)
		w.ver++
	}
}

// ---- status ---------------------------------------------------------------

// Close cancels everything in flight. The window is not used afterwards; it is
// what closing a tab calls so its requests stop.
func (w *Window) Close() { w.cancel() }

// Caps returns the source's capabilities.
func (w *Window) Caps() source.Caps { return w.src.Caps() }

// Ready reports that the schema and the first page are available.
func (w *Window) Ready() bool { return w.hasSchema && w.loaded }

// Schema returns the source's schema once loaded.
func (w *Window) Schema() (source.Schema, bool) { return w.schema, w.hasSchema }

// Err is the most recent unresolved fetch error, if any.
func (w *Window) Err() error { return w.err }

// ErrIn is the error affecting rows [lo, hi): a load-time failure (schema or
// first page) or a failed page overlapping the range. Failures of pages out of
// view are not reported, so a bad page does not colour the ones that work.
func (w *Window) ErrIn(lo, hi int) error {
	if !w.hasSchema || !w.loaded {
		return w.err
	}
	if hi <= lo {
		return nil
	}
	for idx := lo / w.pageSize; idx <= (hi-1)/w.pageSize; idx++ {
		if err, bad := w.failed[idx]; bad {
			return err
		}
	}
	return nil
}

// Sample returns the first page as plain text rows, for sizing columns.
func (w *Window) Sample() [][]string {
	p := w.pages[0]
	if p == nil {
		return nil
	}
	out := make([][]string, len(p.rows))
	for i, r := range p.rows {
		out[i] = make([]string, len(r))
		for j, c := range r {
			out[i][j] = c.Text
		}
	}
	return out
}
