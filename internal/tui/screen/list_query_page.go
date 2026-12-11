package screen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/filter"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	tea "github.com/charmbracelet/bubbletea"
)

const (
	// listCustomCap bounds a non-pageable (ListFunc) result: more rows than this
	// are cut and reported as capped, never as complete.
	listCustomCap = 5000
	// listNearEnd is how close to the last loaded row the cursor must come
	// before the next page is requested.
	listNearEnd     = 10
	listPageTimeout = 30 * time.Second
	// listRefreshPages caps the pages one refresh fetches (the first included)
	// while it works its way back to where the user was.
	listRefreshPages = 10
)

// refreshState is a refresh that is still walking back to the user's depth.
// The old rows stay on screen (l.all is untouched) while the new pages
// collect here; commitRefresh swaps them in at once, so the list never blanks
// and the cursor never visits a wrong row.
type refreshState struct {
	depth int // rows loaded when the refresh began
	pages int
	rows  []json.RawMessage
}

// listPageMsg is the result of one page request. Query and Seq identify the
// request: a reply that is not the current one is dropped.
type listPageMsg struct {
	Seq    int64
	Query  string
	First  bool
	Result fetch.PageResult
	Err    error
}

// listPager is the paging state of the committed query.
type listPager struct {
	query     string // identity of the query the rows answer
	seq       int64  // the one request whose reply is accepted (0 = none)
	first     bool   // that request is a first page (not a continuation)
	traversal *api.PageTraversal
	last      fetch.PageResult // the last applied page, to rebuild the guard
	cancel    context.CancelFunc
	next      string // continuation of the last applied page
	more      bool
	complete  bool
	capped    bool
	total     *int
	fetchedAt time.Time
	stale     bool  // showing a cached result that is being refreshed
	pageErr   error // the last continuation failed; rows are kept
	cancelled bool
	loopNote  string
}

func (p *listPager) inflight() bool { return p.seq != 0 }

// pageSource is everything a page request needs, copied so the goroutine
// running it never reads the screen.
type pageSource struct {
	entry   tui.ResourceEntry
	q       listQuery
	sort    string // server sort, "" when sorting is local
	server  bool   // the server applies the query's search and filters
	fetcher *fetch.Fetcher
}

// serverQuery: the schema says the endpoint filters (and searches) itself.
func (l *ListScreen) serverQuery() bool {
	return l.entry.ListFunc == nil && l.entry.ListEndpoint != "" && l.entry.Schema.FilterSupport &&
		(l.entry.ClientType == tui.ClientV1 || l.entry.ClientType == tui.ClientV2)
}

// serverSort: the schema says the endpoint sorts itself.
func (l *ListScreen) serverSort() bool {
	return l.entry.ListFunc == nil && l.entry.ListEndpoint != "" && l.entry.Schema.SortSupport &&
		(l.entry.ClientType == tui.ClientV1 || l.entry.ClientType == tui.ClientV2)
}

// pageable: continuation pages exist (everything but a ListFunc).
func (l *ListScreen) pageable() bool { return l.entry.ListFunc == nil }

func (l *ListScreen) source() pageSource {
	q := l.currentQuery()
	s := pageSource{entry: l.entry, q: q, server: l.serverQuery(), fetcher: l.fetcher}
	if l.serverSort() {
		s.sort = q.Sort
	}
	return s
}

// raw requests exactly the continuation it is given.
func (s pageSource) raw(ctx context.Context, cont string) (*api.Page, error) {
	e := s.entry
	var filters []filter.Expression
	search := ""
	if s.server {
		filters, search = s.q.Filters, s.q.Search
	}
	switch e.ClientType {
	case tui.ClientV1:
		client, err := s.fetcher.NewV1Client()
		if err != nil {
			return nil, err
		}
		if search != "" && e.SearchEndpoint != "" {
			body := map[string]any{"searchFilter": map[string]any{"searchTerm": search, "fields": e.SearchFields}}
			if len(filters) > 0 {
				body["filter"] = filter.ToV1Queries(filters)
			}
			return client.SearchPage(ctx, e.SearchEndpoint, body, api.SearchOptions{Sort: s.sort}, cont)
		}
		opts := api.ListOptions{Sort: s.sort, Search: search}
		if len(filters) > 0 {
			opts.Filter = filter.ToV1Queries(filters)
		}
		return client.ListPage(ctx, e.ListEndpoint, opts, cont)
	case tui.ClientV2:
		client, err := s.fetcher.NewV2Client()
		if err != nil {
			return nil, err
		}
		opts := api.V2ListOptions{Sort: s.sort, ResponseKey: e.ResponseKey, Search: search}
		if len(filters) > 0 {
			opts.Filter = filter.ToV2Queries(filters)
		}
		return client.ListPage(ctx, e.ListEndpoint, opts, cont, true)
	}
	return nil, errors.New("this resource type is not supported for browsing in the TUI")
}

// load fetches the next page of the traversal.
func (s pageSource) load(ctx context.Context, t *api.PageTraversal) (fetch.PageResult, error) {
	e := s.entry
	if e.ListFunc != nil { // not pageable: bounded, complete-or-capped
		client, err := s.fetcher.NewV2Client()
		if err != nil {
			return fetch.PageResult{}, err
		}
		rows, n, err := e.ListFunc(ctx, client)
		if err != nil {
			return fetch.PageResult{}, err
		}
		if e.FlattenFunc != nil {
			rows = e.FlattenFunc(rows)
		}
		if len(rows) > listCustomCap {
			if n < len(rows) {
				n = len(rows)
			}
			return fetch.PageResult{Rows: rows[:listCustomCap], Total: &n}, nil
		}
		return fetch.CompleteResult(rows, listCustomCap)
	}
	p, err := t.Next(ctx, s.raw)
	if err != nil {
		return fetch.PageResult{}, err
	}
	res := fetch.PageResult{Rows: p.Rows, Total: p.Total, Continuation: p.Next, Complete: p.Complete}
	if e.FlattenFunc != nil {
		// Flattening changes the row count, so the server's total no longer counts rows.
		res.Rows, res.Total = e.FlattenFunc(p.Rows), nil
	}
	return res, nil
}

func (s pageSource) key(page string) fetch.PageKey {
	return fetch.PageKey{Kind: "list", Resource: s.entry.Key, Query: s.q.identity(), Order: s.sort, Page: page}
}

// replayTraversal rebuilds the continuation guard after res was shown from the
// cache (or from a refresh): the next request continues from res.
func replayTraversal(res fetch.PageResult) *api.PageTraversal {
	t := &api.PageTraversal{}
	_, _ = t.Next(context.Background(), func(context.Context, string) (*api.Page, error) {
		return &api.Page{Rows: res.Rows, Next: res.Continuation, Complete: res.Complete}, nil
	})
	return t
}

// startFirst requests the first page of the current query. A cached result is
// shown at once (stale-while-revalidate); refresh bypasses the cache. Rows on
// screen stay until the reply arrives.
func (l *ListScreen) startFirst(refresh bool) tea.Cmd {
	l.cancelLoad()
	if l.entry.ClientType != tui.ClientV1 && l.entry.ClientType != tui.ClientV2 && l.entry.ListFunc == nil {
		l.loading = false
		l.loadErr = errors.New("this resource type is not supported for browsing in the TUI")
		return nil
	}
	src := l.source()
	seq := fetch.NextGeneration()
	id := src.q.identity() + "|" + src.sort
	l.rf = nil
	keepDepth := 0
	if refresh && l.pg.query == id && !l.provisional {
		keepDepth = len(l.all)
	}
	if l.pg.query != id { // another query: nothing of the old paging state applies
		l.pg = listPager{}
		l.provisional = len(l.all) > 0 // old rows stay up, marked, until the new reply
	}
	l.pg.query, l.pg.seq, l.pg.first = id, seq, true
	l.pg.pageErr, l.pg.cancelled, l.pg.loopNote = nil, false, ""
	l.loading, l.loadErr, l.notFound, l.refreshErr, l.started = true, nil, false, nil, l.now()
	cached, run, cancel := l.fetcher.PageRequest(context.Background(), src.key(""), seq, fetch.ListTTL, listPageTimeout, refresh,
		func(ctx context.Context) (fetch.PageResult, error) { return src.load(ctx, &api.PageTraversal{}) })
	l.pg.cancel = cancel
	if cached != nil {
		l.applyFirst(*cached, run != nil)
	}
	if run == nil { // a fresh cache hit: no request at all
		l.pg.seq, l.pg.cancel = 0, nil
		return nil
	}
	if keepDepth > 0 {
		l.rf = &refreshState{depth: keepDepth}
	}
	return l.pageCmd(run, seq, l.pg.query, true)
}

// more requests the next page, or retries the one that failed.
func (l *ListScreen) loadMore() tea.Cmd {
	if !l.pg.more || l.pg.inflight() || l.pg.traversal == nil || !l.pageable() {
		return nil
	}
	src := l.source()
	seq := fetch.NextGeneration()
	t := l.pg.traversal
	run, cancel := l.fetcher.LoadPage(context.Background(), src.key(l.pg.next), seq, fetch.ListTTL, listPageTimeout,
		func(ctx context.Context) (fetch.PageResult, error) { return src.load(ctx, t) })
	l.pg.seq, l.pg.first, l.pg.cancel, l.pg.pageErr, l.pg.cancelled = seq, false, cancel, nil, false
	return tea.Batch(l.pageCmd(run, seq, l.pg.query, false), l.tick())
}

func (l *ListScreen) pageCmd(run func() (fetch.PageResult, error), seq int64, query string, first bool) tea.Cmd {
	if run == nil {
		return nil
	}
	return tea.Batch(func() tea.Msg {
		res, err := run()
		return listPageMsg{Seq: seq, Query: query, First: first, Result: res, Err: err}
	}, l.tick())
}

// cancelLoad stops the request in flight; its reply, if it still arrives, is stale.
func (l *ListScreen) cancelLoad() {
	if l.pg.cancel != nil {
		l.pg.cancel()
	}
	if l.pg.inflight() && !l.pg.first && l.pg.traversal != nil {
		// The cancelled goroutine may still hold the traversal: continue on a copy.
		l.pg.traversal = replayTraversal(l.pg.last)
	}
	l.pg.cancel, l.pg.seq = nil, 0
}

// Dispose releases the request when the screen is unmounted.
func (l *ListScreen) Dispose() { l.cancelLoad() }

// nearEnd: the cursor is close enough to the last row to want the next page.
func (l *ListScreen) nearEnd() bool {
	return l.table.Cursor >= len(l.table.Rows)-listNearEnd
}

// maybeMore loads the next page when the cursor nears the end of the loaded
// rows. Only the cursor triggers it: typing never does.
func (l *ListScreen) maybeMore() tea.Cmd {
	if l.pg.pageErr != nil || l.pg.cancelled || l.previewOn() || !l.nearEnd() {
		return nil
	}
	return l.loadMore()
}

// applyPage handles a reply. It reports whether the reply was current.
func (l *ListScreen) applyPage(m listPageMsg) tea.Cmd {
	if m.Seq != l.pg.seq || m.Query != l.pg.query {
		return nil // cancelled, superseded or for another query
	}
	l.pg.seq, l.pg.cancel = 0, nil
	if m.Err != nil {
		if l.rf != nil && m.First {
			l.rf = nil // the old rows are still the answer; pageFailed says the refresh failed
		} else if l.rf != nil {
			l.commitRefresh() // keep the fresh pages that did arrive; the error is the next page's
		}
		return l.pageFailed(m)
	}
	// Only the cursor requests the next page (maybeMore), except while a
	// refresh walks back to the user's place: a reply never chains otherwise,
	// so a local match cannot walk the whole tenant.
	switch {
	case l.rf != nil:
		if m.First {
			l.rf.rows = append([]json.RawMessage(nil), m.Result.Rows...)
			l.setPager(m.Result, false)
		} else {
			l.rf.rows = append(l.rf.rows, m.Result.Rows...)
			l.appendState(m.Result)
		}
		return l.refreshAdvance()
	case m.First:
		l.applyFirst(m.Result, false)
	default:
		l.appendPage(m.Result)
	}
	return nil
}

// refreshAdvance asks for one more page of a refresh, or ends it: the row the
// user is on is back, the old depth is reached, the data ran out, or the page
// cap was hit. At most one request is ever outstanding; Esc cancels it.
func (l *ListScreen) refreshAdvance() tea.Cmd {
	rs := l.rf
	rs.pages++
	if k := l.selectedKey(); rs.pages < listRefreshPages && l.pg.more && len(rs.rows) < rs.depth && (k == "" || l.indexOfKey(rs.rows, k) < 0) {
		if cmd := l.loadMore(); cmd != nil {
			return cmd
		}
	}
	l.commitRefresh()
	return nil
}

// commitRefresh swaps the collected rows in, keeping the cursor on its row.
func (l *ListScreen) commitRefresh() {
	rs := l.rf
	l.rf = nil
	if rs == nil || rs.pages == 0 {
		return
	}
	keep, cursor := l.selectedKey(), l.table.Cursor
	l.all, l.loading = rs.rows, false
	if len(l.entry.Schema.DefaultFields) == 0 && len(rs.rows) > 0 {
		if cols := columnNames(rs.rows[0]); len(cols) > 0 {
			l.setColumns(cols)
		}
	}
	l.rebuild(keep, cursor)
}

func (l *ListScreen) pageFailed(m listPageMsg) tea.Cmd {
	var loop *api.PageLoopError
	var fe *fetch.FetchError
	switch {
	case m.First && !l.provisional && len(l.all) > 0:
		// A refresh failed: the rows already shown are still this query's.
		l.loading, l.refreshErr = false, m.Err
	case m.First:
		// The rows on screen answer another query: drop them rather than show
		// them as this one's result.
		l.loading, l.all, l.provisional = false, nil, false
		l.rebuild("", -1)
		l.notFound = notFound(m.Err) && integrationName(l.entry.Key) != ""
		l.loadErr = m.Err
	case errors.As(m.Err, &loop):
		l.pg.more, l.pg.loopNote = false, "stopped: the server repeated a page"
	case errors.As(m.Err, &fe) && fe.Kind == fetch.ErrorCancelled:
		l.pg.cancelled = true
	default:
		l.pg.pageErr = m.Err
	}
	return nil
}

// applyFirst replaces the rows with a first page, keeping the cursor on the
// same row when it is still there. stale marks a cached result whose refresh
// is still running.
func (l *ListScreen) applyFirst(res fetch.PageResult, stale bool) {
	keep := l.selectedKey()
	cursor := l.table.Cursor
	if l.provisional {
		keep, cursor = "", -1 // a different query: start at the top
	}
	l.all = append([]json.RawMessage(nil), res.Rows...)
	l.provisional, l.loading = false, stale
	l.setPager(res, stale)
	if len(l.entry.Schema.DefaultFields) == 0 && len(res.Rows) > 0 {
		if cols := columnNames(res.Rows[0]); len(cols) > 0 {
			l.setColumns(cols)
		}
	}
	l.rebuild(keep, cursor)
}

// setPager records a first page's paging state (not its rows).
func (l *ListScreen) setPager(res fetch.PageResult, stale bool) {
	l.pg.traversal, l.pg.last, l.refreshErr = replayTraversal(res), res, nil
	l.pg.next, l.pg.more, l.pg.complete, l.pg.total = res.Continuation, res.Continuation != "", res.Complete, res.Total
	l.pg.capped = !res.Complete && res.Continuation == "" && res.Total != nil && *res.Total > len(res.Rows)
	l.pg.fetchedAt, l.pg.stale = res.FetchedAt, stale
	l.loadErr = nil
}

// appendPage adds a continuation page without moving the cursor off its row.
func (l *ListScreen) appendPage(res fetch.PageResult) {
	keep, cursor := l.selectedKey(), l.table.Cursor
	l.all = append(l.all, res.Rows...)
	l.appendState(res)
	l.rebuild(keep, cursor)
}

// appendState records a continuation page's paging state (not its rows).
func (l *ListScreen) appendState(res fetch.PageResult) {
	l.pg.last = res
	l.pg.next, l.pg.more, l.pg.complete = res.Continuation, res.Continuation != "", res.Complete
	if res.Total != nil {
		l.pg.total = res.Total
	}
	l.pg.fetchedAt = res.FetchedAt
}

func notFound(err error) bool {
	var ae *api.APIError
	return errors.As(err, &ae) && ae.StatusCode == 404
}

// integrationName names resources whose list answers 404 when the org has not
// set the integration up. A 404 anywhere else is an error, not an empty list.
func integrationName(key string) string {
	switch key {
	case "gsuite":
		return "Google Workspace"
	case "office365":
		return "Microsoft 365"
	case "duo":
		return "Duo Security"
	}
	return ""
}

// countText is the honest size of the result.
func (l *ListScreen) countText() string {
	n := len(l.all)
	switch {
	case l.pg.complete:
		return fmt.Sprintf("%d", n)
	case l.pg.capped:
		return fmt.Sprintf("first %d of %d (capped)", n, *l.pg.total)
	case l.pg.total != nil:
		return fmt.Sprintf("%d of %d", n, *l.pg.total)
	case l.pg.more:
		return fmt.Sprintf("%d loaded (more available)", n)
	}
	return fmt.Sprintf("%d loaded", n)
}
