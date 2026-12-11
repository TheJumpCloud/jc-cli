package screen

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/config"
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/TheJumpCloud/jc-cli/internal/tui/fetch"
	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	tea "github.com/charmbracelet/bubbletea"
)

// t42Users builds n users u001..: every tenth is in Eng, the rest in Ops.
func t42Users(n int) []json.RawMessage {
	rows := make([]json.RawMessage, n)
	for i := 1; i <= n; i++ {
		dept := "Ops"
		if i%10 == 0 {
			dept = "Eng"
		}
		rows[i-1] = uxRaw(`{"_id":"u%03d","username":"user%03d","email":"user%03d@example.com","firstname":"F%03d","lastname":"L%03d","activated":true,"suspended":false,"department":%q,"created":"2024-01-%02dT00:00:00Z"}`,
			i, i, i, i, i, dept, i%28+1)
	}
	return rows
}

// t42Backend is a fake paged JumpCloud v1 tenant: skip/limit paging, server-side
// filter on department, POST search, and a log of every request.
type t42Backend struct {
	mu       sync.Mutex
	rows     []json.RawMessage
	reqs     []string
	failSkip map[int]int // skip -> failures still to serve before succeeding
}

func newT42Backend(n int) *t42Backend {
	return &t42Backend{rows: t42Users(n), failSkip: map[int]int{}}
}

func (b *t42Backend) log(r *http.Request) {
	b.mu.Lock()
	b.reqs = append(b.reqs, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
	b.mu.Unlock()
}

// requests counts the logged requests that contain every fragment.
func (b *t42Backend) requests(frag ...string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
outer:
	for _, r := range b.reqs {
		for _, f := range frag {
			if !strings.Contains(r, f) {
				continue outer
			}
		}
		n++
	}
	return n
}

func (b *t42Backend) page(rows []json.RawMessage, skip, limit int) (int, string) {
	if rows == nil {
		rows = []json.RawMessage{} // a real server answers [], never null
	}
	total := len(rows)
	if skip > total {
		skip = total
	}
	end := min(skip+limit, total)
	out, _ := json.Marshal(map[string]any{"results": rows[skip:end], "totalCount": total})
	return http.StatusOK, string(out)
}

func (b *t42Backend) list(r *http.Request, _ []byte) (int, string) {
	b.log(r)
	q := r.URL.Query()
	skip, _ := strconv.Atoi(q.Get("skip"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit == 0 {
		limit = 100
	}
	b.mu.Lock()
	if n := b.failSkip[skip]; n > 0 {
		b.failSkip[skip] = n - 1
		b.mu.Unlock()
		return http.StatusInternalServerError, `{"message":"page failed by fixture"}`
	}
	b.mu.Unlock()
	rows := b.rows
	for _, f := range q["filter"] {
		if f == "department:$eq:Eng" {
			var keep []json.RawMessage
			for _, row := range rows {
				if strings.Contains(string(row), `"department":"Eng"`) {
					keep = append(keep, row)
				}
			}
			rows = keep
		}
	}
	return b.page(rows, skip, limit)
}

func (b *t42Backend) search(r *http.Request, body []byte) (int, string) {
	b.log(r)
	var req struct {
		SearchFilter struct {
			SearchTerm string `json:"searchTerm"`
		} `json:"searchFilter"`
		Skip, Limit int
	}
	_ = json.Unmarshal(body, &req)
	var keep []json.RawMessage
	for _, row := range b.rows {
		if strings.Contains(string(row), req.SearchFilter.SearchTerm) {
			keep = append(keep, row)
		}
	}
	return b.page(keep, req.Skip, req.Limit)
}

func (b *t42Backend) install(e *uxEnv) {
	e.Net.On("GET", "/api/systemusers", b.list)
	e.Net.On("POST", "/api/search/systemusers", b.search)
}

// t42Mount pushes l on a real App with sess and either settles or leaves the
// first replies held.
func t42Mount(e *uxEnv, l *ListScreen, w, h int, sess *session.Session, settle bool) *uxDriver {
	d := t36Mount(e, NewHomeScreen(tui.BuildRegistry()), w, h, sess)
	d.Send(tui.PushScreenMsg{Screen: l})
	if settle {
		d.Settle()
	} else {
		d.Collect()
	}
	return d
}

func t42Setup(t *testing.T, n int, w, h int) (*uxEnv, *t42Backend, *ListScreen, *uxDriver) {
	e := newUXEnv(t)
	b := newT42Backend(n)
	b.install(e)
	l := NewListScreen(uxEntry(t, "users"))
	d := t42Mount(e, l, w, h, t36WritableSession(), true)
	return e, b, l, d
}

func t42SelectedID(l *ListScreen) string { return tui.RowID(l.table.SelectedRow(), "_id") }

// A list makes exactly one request for its first page and says how much it holds.
func TestT42OneInitialPage(t *testing.T) {
	_, b, l, d := t42Setup(t, 250, 100, 30)
	if n := b.requests("GET /api/systemusers"); n != 1 {
		t.Fatalf("%d initial requests: %v", n, b.reqs)
	}
	if !strings.Contains(b.reqs[0], "skip=0") || !strings.Contains(b.reqs[0], "limit=100") {
		t.Fatalf("first page request %q", b.reqs[0])
	}
	v := d.View()
	if len(l.table.Rows) != 100 || !strings.Contains(v, "100 of 250") || !strings.Contains(v, "updated just now") {
		t.Fatalf("first page not shown as 100 of 250:\n%s", v)
	}
}

// Typing previews the loaded rows without a request; Enter makes one server query.
func TestT42PreviewVersusCommittedQuery(t *testing.T) {
	_, b, l, d := t42Setup(t, 250, 100, 30)
	before := len(b.reqs)
	d.Key("/")
	d.Type("user00")
	d.Settle()
	if len(b.reqs) != before {
		t.Fatalf("typing sent requests: %v", b.reqs[before:])
	}
	v := d.View()
	if !strings.Contains(v, "preview of loaded rows: 9 of 100 match") || !strings.Contains(v, "enter: search the server") || len(l.table.Rows) != 9 {
		t.Fatalf("no labelled preview (%d rows):\n%s", len(l.table.Rows), v)
	}
	if len(l.all) != 100 || l.currentQuery().filtered() {
		t.Fatal("a preview must not change the loaded rows or the committed query")
	}
	d.Key("enter")
	d.Settle()
	if got := b.requests("POST /api/search/systemusers"); got != 1 || len(b.reqs) != before+1 {
		t.Fatalf("enter must make exactly one server query: %v", b.reqs[before:])
	}
	v = d.View()
	if !strings.Contains(v, "[~user00]") || strings.Contains(v, "preview of loaded rows") || len(l.table.Rows) != 9 {
		t.Fatalf("committed query not shown:\n%s", v)
	}
}

// A filter expression commits as a server filter (existing --filter shorthand).
func TestT42FilterExpressionIsServerSide(t *testing.T) {
	_, b, l, d := t42Setup(t, 250, 100, 30)
	d.Key("/")
	d.Type("department:Eng")
	d.Key("enter")
	d.Settle()
	if b.requests("GET /api/systemusers", "filter=department%3A%24eq%3AEng") != 1 {
		t.Fatalf("filter not sent: %v", b.reqs)
	}
	if len(l.table.Rows) != 25 || !strings.Contains(d.View(), "[department=Eng]") {
		t.Fatalf("%d rows:\n%s", len(l.table.Rows), d.View())
	}
	// Malformed input is reported inline and sends nothing.
	n := len(b.reqs)
	d.Type("nosuchfield=1")
	d.Key("enter")
	v := d.View()
	if len(b.reqs) != n || !strings.Contains(v, `unknown field "nosuchfield"`) || strings.Contains(v, "[nosuchfield") {
		t.Fatalf("malformed expression:\n%s", v)
	}
}

// Load more near the end, one continuation at a time, cursor kept on its row.
func TestT42LoadMoreOneOutstandingCursorStable(t *testing.T) {
	_, b, l, d := t42Setup(t, 250, 100, 30)
	d.Key("G")
	if l.table.Cursor != 99 || t42SelectedID(l) != "u100" {
		t.Fatalf("G: cursor %d %s", l.table.Cursor, t42SelectedID(l))
	}
	d.Collect() // the continuation runs; its reply is held
	if n := b.requests("skip=100"); n != 1 {
		t.Fatalf("expected one continuation, got %d: %v", n, b.reqs)
	}
	d.Key("G", "m", "up", "down", "G")
	d.Collect()
	if n := b.requests("GET /api/systemusers"); n != 2 {
		t.Fatalf("a second continuation was started while one was outstanding: %v", b.reqs)
	}
	if !strings.Contains(d.View(), "loading more") {
		t.Fatalf("no loading indicator:\n%s", d.View())
	}
	d.DeliverAll()
	if len(l.table.Rows) != 200 || l.table.Cursor != 99 || t42SelectedID(l) != "u100" {
		t.Fatalf("append moved the cursor: %d rows, cursor %d, %s", len(l.table.Rows), l.table.Cursor, t42SelectedID(l))
	}
	if v := d.View(); !strings.Contains(v, "200 of 250") {
		t.Fatalf("count after append:\n%s", v)
	}
	d.Key("G")
	d.Settle()
	if len(l.table.Rows) != 250 || l.pg.more || !strings.Contains(d.View(), "250") || strings.Contains(d.View(), "more available") {
		t.Fatalf("last page: %d rows more=%v\n%s", len(l.table.Rows), l.pg.more, d.View())
	}
	if n := b.requests("GET /api/systemusers"); n != 3 {
		t.Fatalf("expected 3 requests in all: %v", b.reqs)
	}
}

// A failed continuation keeps every row and can be retried.
func TestT42FailedPageRetryKeepsRows(t *testing.T) {
	e := newUXEnv(t)
	b := newT42Backend(250)
	b.failSkip[100] = 1
	b.install(e)
	l := NewListScreen(uxEntry(t, "users"))
	d := t42Mount(e, l, 100, 30, t36WritableSession(), true)
	d.Key("G")
	d.Settle()
	v := d.View()
	if len(l.table.Rows) != 100 || !strings.Contains(v, "page failed (rows kept)") || !strings.Contains(v, "m:retry page") {
		t.Fatalf("failed page not shown with its retry:\n%s", v)
	}
	d.Key("j", "k")
	if b.requests("skip=100") != 1 {
		t.Fatal("moving the cursor must not retry on its own")
	}
	d.Key("m")
	d.Settle()
	if len(l.table.Rows) != 200 || strings.Contains(d.View(), "page failed") || b.requests("skip=100") != 2 {
		t.Fatalf("retry: %d rows\n%s", len(l.table.Rows), d.View())
	}
}

// A new search cancels the continuation in flight; its late reply is dropped.
func TestT42NewSearchCancelsAndStaleReplyIsDropped(t *testing.T) {
	_, b, l, d := t42Setup(t, 250, 100, 30)
	d.Key("G")
	d.Collect() // continuation for the old query, reply held
	stale := d.Held()
	if len(stale) != 1 {
		t.Fatalf("held %v", stale)
	}
	d.Key("/")
	d.Type("department=Eng")
	d.Key("enter")
	d.Collect()
	d.Deliver(func(m tea.Msg) bool { // the prompt commits the chip
		inner, _ := uxUnwrap(m)
		_, ok := inner.(component.FilterChangedMsg)
		return ok
	})
	d.Collect()
	isQuery := func(want bool) func(tea.Msg) bool {
		return func(m tea.Msg) bool {
			inner, _ := uxUnwrap(m)
			pm, ok := inner.(listPageMsg)
			return ok && strings.Contains(pm.Query, "department") == want
		}
	}
	d.Deliver(isQuery(true))  // the new query's page
	d.Deliver(isQuery(false)) // then the old one's late reply
	if len(l.all) != 25 || len(l.table.Rows) != 25 {
		t.Fatalf("stale reply applied: %d rows loaded\n%s", len(l.all), d.View())
	}
	if b.requests("skip=100") != 1 {
		t.Fatalf("requests: %v", b.reqs)
	}
}

// Esc and unmount cancel the request itself, and its reply cannot change the list.
func TestT42EscAndDisposeCancelRequest(t *testing.T) {
	for _, how := range []string{"esc", "dispose"} {
		t.Run(how, func(t *testing.T) {
			e := newUXEnv(t)
			started, cancelled := make(chan struct{}), make(chan struct{})
			e.Net.On("GET", "/api/systemusers", func(r *http.Request, _ []byte) (int, string) {
				close(started)
				<-r.Context().Done()
				close(cancelled)
				return http.StatusOK, `{"results":[],"totalCount":0}`
			})
			l := NewListScreen(uxEntry(t, "users"))
			l.SetFetcher(e.Net.Fetcher())
			l.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			msgs := make(chan tea.Msg, 8)
			var run func(c tea.Cmd)
			run = func(c tea.Cmd) {
				if c == nil {
					return
				}
				go func() {
					m := c()
					if b, ok := m.(tea.BatchMsg); ok {
						for _, sub := range b {
							run(sub)
						}
						return
					}
					msgs <- m
				}()
			}
			cmd := l.Init()
			// Drop the spinner so only the page request is awaited.
			run(cmd)
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("request never started")
			}
			if how == "esc" {
				l.Update(tea.KeyMsg{Type: tea.KeyEsc})
			} else {
				l.Dispose()
			}
			select {
			case <-cancelled:
			case <-time.After(3 * time.Second):
				t.Fatal("request context was not cancelled")
			}
			deadline := time.After(3 * time.Second)
			for {
				select {
				case m := <-msgs:
					if _, ok := m.(listPageMsg); !ok {
						continue
					}
					l.Update(m)
					if len(l.all) != 0 || l.pg.inflight() {
						t.Fatal("a cancelled request's reply was applied")
					}
					if how == "esc" && !strings.Contains(l.View(), "Cancelled") {
						t.Fatalf("Esc left no cancelled state:\n%s", l.View())
					}
					return
				case <-deadline:
					t.Fatal("no reply from the cancelled request")
				}
			}
		})
	}
}

// Stale cached rows show at once while the refresh runs; the result is not blanked.
func TestT42StaleWhileRevalidate(t *testing.T) {
	e := newUXEnv(t)
	b := newT42Backend(30)
	b.install(e)
	f := e.Net.Fetcher()
	l := NewListScreen(uxEntry(t, "users"))
	l.SetFetcher(f)
	l.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	stale := []json.RawMessage{uxRaw(`{"_id":"s1","username":"stale-one","email":"s@example.com"}`)}
	run, _ := f.LoadPage(context.Background(), l.source().key(""), 1, -time.Second, time.Second,
		func(context.Context) (fetch.PageResult, error) {
			return fetch.PageResult{Rows: stale, Complete: true}, nil
		})
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	cmd := l.Init()
	if v := l.View(); !strings.Contains(v, "stale-one") || !strings.Contains(v, "refreshing") {
		t.Fatalf("stale rows not shown immediately:\n%s", v)
	}
	if b.requests("GET") != 0 {
		t.Fatal("the refresh ran on the UI loop")
	}
	var page tea.Msg
	for _, sub := range cmd().(tea.BatchMsg) {
		if m := sub(); m != nil {
			if _, ok := m.(listPageMsg); ok {
				page = m
			}
		}
	}
	l.Update(page)
	if v := l.View(); strings.Contains(v, "stale-one") || !strings.Contains(v, "user001") || strings.Contains(v, "refreshing") {
		t.Fatalf("fresh data not applied:\n%s", v)
	}
	if b.requests("GET") != 1 {
		t.Fatalf("requests %v", b.reqs)
	}
}

// R2 F5: a load that started before an invalidation must not refill the cache.
func TestT42RefreshInvalidationDoesNotRefill(t *testing.T) {
	e := newUXEnv(t)
	b := newT42Backend(30)
	b.install(e)
	f := e.Net.Fetcher()
	l := NewListScreen(uxEntry(t, "users"))
	l.SetFetcher(f)
	l.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	cmd := l.startFirst(false)
	f.Cache.InvalidateResource("users") // e.g. a delete elsewhere, while the load is out
	for _, sub := range cmd().(tea.BatchMsg) {
		sub()
	}
	if _, _, ok := f.CachedPage(l.source().key(""), false); ok {
		t.Fatal("the in-flight load refilled the invalidated cache")
	}
}

// Refresh keeps the rows on screen and the cursor on its row.
func TestT42RefreshKeepsRowsAndCursor(t *testing.T) {
	_, b, l, d := t42Setup(t, 250, 100, 30)
	d.Key("j", "j", "j")
	if t42SelectedID(l) != "u004" {
		t.Fatalf("setup: %s", t42SelectedID(l))
	}
	// The tenant changes: a new user appears at the top.
	b.mu.Lock()
	b.rows = append([]json.RawMessage{uxRaw(`{"_id":"u000","username":"user000","email":"new@example.com","department":"Ops"}`)}, b.rows...)
	b.mu.Unlock()
	d.Key("r")
	d.Collect()
	if v := d.View(); !strings.Contains(v, "user001") || !strings.Contains(v, "refreshing") {
		t.Fatalf("refresh blanked the list:\n%s", v)
	}
	d.DeliverAll()
	if t42SelectedID(l) != "u004" || l.table.Cursor != 4 {
		t.Fatalf("cursor moved off its row: %s at %d", t42SelectedID(l), l.table.Cursor)
	}
	if strings.Contains(d.View(), "refreshing") || b.requests("GET /api/systemusers") != 2 {
		t.Fatalf("refresh state:\n%s", d.View())
	}
}

// Sort: the server sorts when the schema says so, the cursor restarts at the top.
func TestT42ServerSortAndLocalSortLabels(t *testing.T) {
	_, b, l, d := t42Setup(t, 250, 100, 30)
	d.Key("s")
	d.Settle()
	if b.requests("sort=") != 1 || !strings.Contains(d.View(), "(server)") {
		t.Fatalf("server sort: %v\n%s", b.reqs, d.View())
	}
	_ = l

	// A resource without server sort sorts the loaded rows and says so.
	e := newUXEnv(t)
	entry := tui.ResourceEntry{Key: "things", DisplayName: "Things", ClientType: tui.ClientV2, ListEndpoint: "/things",
		Schema: uxEntry(t, "policies").Schema}
	entry.Schema.SortSupport = false
	entry.Schema.SortFields = []string{"name"}
	rows := []json.RawMessage{uxRaw(`{"id":"b","name":"bravo"}`), uxRaw(`{"id":"a","name":"alpha"}`), uxRaw(`{"id":"c","name":"charlie"}`)}
	e.Net.On("GET", "/api/v2/things", func(r *http.Request, _ []byte) (int, string) {
		out, _ := json.Marshal(rows)
		return http.StatusOK, string(out)
	})
	l2 := NewListScreen(entry)
	d2 := t42Mount(e, l2, 100, 30, t36WritableSession(), true)
	d2.Key("s")
	if id := tui.RowID(l2.table.Rows[0], "id"); id != "a" || !strings.Contains(d2.View(), "sort name asc (local") {
		t.Fatalf("local sort: first %q\n%s", id, d2.View())
	}
	d2.Key("S")
	if id := tui.RowID(l2.table.Rows[0], "id"); id != "c" {
		t.Fatalf("reverse: first %q", id)
	}
}

// A clipboard failure is shown, and a partial export says it is partial.
func TestT42CopyErrorAndPartialExportScopeVisible(t *testing.T) {
	e, _, l, d := t42Setup(t, 250, 100, 30)
	uxSwap(t, &clipboardWriteFunc, func(string) error { return errors.New("pbcopy exploded") })
	uxSwap(t, &terminalOutput, func() (io.WriteCloser, error) { return nil, errors.New("no tty") })
	d.Key("y")
	d.Settle()
	if v := d.View(); !strings.Contains(v, "Clipboard unavailable") || !strings.Contains(v, "pbcopy exploded") {
		t.Fatalf("copy failure not visible:\n%s", v)
	}
	d.Key("ctrl+e")
	v := d.View()
	if !strings.Contains(v, "Export: 100 loaded rows of 250 (partial)") || !strings.Contains(v, "not every row is loaded") {
		t.Fatalf("export scope not shown:\n%s", v)
	}
	d.Key("c")
	d.Settle()
	v = d.View()
	if !strings.Contains(v, "Partial export (100 loaded rows of 250)") || !strings.Contains(v, "Exported 100 items") {
		t.Fatalf("partial export not flagged:\n%s", v)
	}
	// The same export of a complete result carries no caveat.
	d.Key("G")
	d.Settle()
	d.Key("G")
	d.Settle()
	d.Key("G")
	d.Settle()
	if !l.pg.complete {
		t.Fatalf("setup: %d rows", len(l.table.Rows))
	}
	d.Key("ctrl+e")
	if v := d.View(); !strings.Contains(v, "Export: all 250 rows") || strings.Contains(v, "not every row") {
		t.Fatalf("complete export scope:\n%s", v)
	}
	_ = e
}

// The prompt, its hint and the footer all fit 80 columns.
func TestT42PromptAndFooterFit80Columns(t *testing.T) {
	_, _, _, d := t42Setup(t, 250, 80, 24)
	d.Key("/")
	d.Type("department=Eng")
	d.Key("enter")
	d.Settle()
	d.Type("a-search-term-long-enough-to-overflow-an-eighty-column-prompt-by-a-wide-margin-xx")
	fr := d.Frame()
	if len(fr.Flags()) != 0 {
		t.Fatalf("frame flags %v\n%s", fr.Flags(), d.View())
	}
	v := d.View()
	for _, want := range []string{"[department=Eng]", "/ ", "enter:apply", "esc:done"} {
		if !strings.Contains(v, want) {
			t.Errorf("80 columns lost %q:\n%s", want, v)
		}
	}
	d.Key("esc")
	if fr := d.Frame(); len(fr.Flags()) != 0 || !strings.Contains(d.View(), "enter:open") {
		t.Fatalf("browse footer at 80 columns: %v\n%s", fr.Flags(), d.View())
	}
}

// Columns that do not fit are reported and scroll with h/l; h/l stay literal in the prompt.
func TestT42HorizontalScroll(t *testing.T) {
	_, _, l, d := t42Setup(t, 30, 60, 24)
	v := d.View()
	if !strings.Contains(v, "columns shown · h/l scroll") || l.hiddenRight() == 0 {
		t.Fatalf("hidden columns not reported:\n%s", v)
	}
	header := func(v string) string {
		for _, ln := range strings.Split(v, "\n") {
			if strings.Contains(ln, "username") {
				return ln
			}
		}
		return ""
	}
	h0 := header(v)
	d.Key("l")
	h1 := header(d.View())
	if h1 == h0 || !strings.Contains(h1, "username") || l.table.HorizontalOffset != 1 {
		t.Fatalf("l did not scroll:\n%s\n%s", h0, h1)
	}
	d.Key("h")
	if header(d.View()) != h0 || l.table.HorizontalOffset != 0 {
		t.Fatal("h did not scroll back")
	}
	d.Key("/")
	d.Type("hl")
	if l.table.HorizontalOffset != 0 || !strings.Contains(d.View(), "hl") {
		t.Fatalf("h/l must be literal while typing:\n%s", d.View())
	}
}

func t42Config(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "jc", "config.yaml")
	t.Setenv("JC_CONFIG", path)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
}

func t42PinSession() *session.Session {
	return session.New(session.Options{Profile: "prod", OrgID: "org-1", Hosts: api.ResolvedHosts{Region: "us"},
		Lookup: func(string) (string, bool) { return "destructive", true }})
}

// b saves the committed query as a scoped pin, and the pin reopens the same view.
func TestT42QueryPinRoundTrip(t *testing.T) {
	e := newUXEnv(t)
	t42Config(t)
	b := newT42Backend(250)
	b.install(e)
	l := NewListScreen(uxEntry(t, "users"))
	d := t42Mount(e, l, 100, 30, t42PinSession(), true)
	if strings.Contains(d.View(), "pin query") {
		t.Fatal("pin offered with nothing to pin")
	}
	d.Key("/")
	d.Type("department:Eng")
	d.Key("enter", "esc")
	d.Settle()
	d.Key("s")
	d.Settle()
	d.Key("b")
	d.Settle()
	if v := d.View(); !strings.Contains(v, "Pinned: Users: department=Eng") {
		t.Fatalf("no pin confirmation:\n%s", v)
	}
	scope := config.PinScope{Profile: "prod", OrgID: "org-1", Region: "us"}
	pins, err := config.LoadPins(scope)
	if err != nil || len(pins) != 1 || pins[0].Kind != config.PinQuery {
		t.Fatalf("pins %+v err %v", pins, err)
	}
	p := pins[0]
	if p.Resource != "users" || len(p.Filters) != 1 || p.Filters[0] != (config.PinFilter{Field: "department", Op: "eq", Value: "Eng"}) || p.Sort == "" {
		t.Fatalf("pin content %+v", p)
	}
	if other, _ := config.LoadPins(config.PinScope{Profile: "prod", OrgID: "org-2", Region: "us"}); len(other) != 0 {
		t.Fatal("pin leaked into another org")
	}
	d.Key("b")
	d.Settle()
	if v := d.View(); !strings.Contains(v, "Already pinned") {
		t.Fatalf("duplicate pin:\n%s", v)
	}

	// Reopen from the pin: same chips, same sort, same server query.
	dest := DestinationFromPin(p)
	l2 := NewListScreenForDestination(uxEntry(t, "users"), dest)
	if l2.destErr != "" || strings.Join(l2.filterBar.ChipText(), " ") != "department=Eng" || l2.sortString() != p.Sort {
		t.Fatalf("destination not restored: %+v err=%q", dest, l2.destErr)
	}
	if got := l2.Destination(); got != dest {
		t.Fatalf("destination round trip %+v != %+v", got, dest)
	}
	before := b.requests("filter=department")
	d2 := t42Mount(e, l2, 100, 30, t42PinSession(), true)
	if b.requests("filter=department") != before+1 || len(l2.table.Rows) != 25 || !strings.Contains(d2.View(), "[department=Eng]") {
		t.Fatalf("pin did not reopen the query: %v\n%s", b.reqs, d2.View())
	}
}

// A failing pin store shows an error; a credential-looking field is refused.
func TestT42PinFailureIsVisible(t *testing.T) {
	e := newUXEnv(t)
	t42Config(t)
	b := newT42Backend(30)
	b.install(e)
	l := NewListScreen(uxEntry(t, "users"))
	d := t42Mount(e, l, 100, 30, t42PinSession(), true)
	d.Key("/")
	d.Type("department=Eng")
	d.Key("enter", "esc")
	d.Settle()
	uxSwap(t, &pinSaver, func(config.PinScope, []config.Pin) error { return errors.New("config is read-only") })
	d.Key("b")
	d.Settle()
	if v := d.View(); !strings.Contains(v, "Pin failed: config is read-only") {
		t.Fatalf("pin failure hidden:\n%s", v)
	}
	// No session scope at all.
	l2 := NewListScreen(uxEntry(t, "users"))
	l2.filterBar.SetQuery("alice", nil)
	cmd := l2.pinQuery()
	if f, ok := cmd().(tui.FlashMsg); !ok || !strings.Contains(f.Text, "Pin failed") {
		t.Fatalf("unscoped pin: %#v", f)
	}
}

// Constructors: a destination opens already filtered, a picker still selects.
func TestT42DestinationConstructors(t *testing.T) {
	e := newUXEnv(t)
	b := newT42Backend(250)
	b.install(e)
	dest := session.Destination{Resource: "users", Query: "department:eq:Eng", Sort: "-username"}
	l := NewListScreenForDestination(uxEntry(t, "users"), dest)
	d := t42Mount(e, l, 100, 30, t36WritableSession(), true)
	if b.requests("filter=department", "sort=-username") != 1 || len(l.table.Rows) != 25 {
		t.Fatalf("initialised query not sent once: %v", b.reqs)
	}
	bad := NewListScreenForDestination(uxEntry(t, "users"), session.Destination{Query: "nosuchfield=1"})
	if bad.destErr == "" || bad.currentQuery().filtered() {
		t.Fatal("a query that does not parse must not be applied")
	}
	var got string
	pick := NewListPickerForDestination(uxEntry(t, "users"), dest, func(id, name string) tea.Cmd { got = id; return nil })
	d2 := t42Mount(e, pick, 100, 30, t36WritableSession(), true)
	d2.Key("enter")
	if got == "" || strings.Contains(d2.View(), "new") && strings.Contains(d2.View(), "n:new") {
		t.Fatalf("picker: %q", got)
	}
	_ = d
}

// A cursor-paged endpoint behind skip paging repeats its first page forever;
// the traversal guard stops it instead of duplicating rows.
func TestT42RepeatedPageStopsTraversal(t *testing.T) {
	e := newUXEnv(t)
	var reqs int
	same := make([]json.RawMessage, 100)
	for i := range same {
		same[i] = uxRaw(`{"id":"p%03d","name":"policy %03d"}`, i, i)
	}
	e.Net.On("GET", "/api/v2/policies", func(*http.Request, []byte) (int, string) {
		reqs++
		out, _ := json.Marshal(same) // ignores skip: always page one
		return http.StatusOK, string(out)
	})
	l := NewListScreen(uxEntry(t, "policies"))
	d := t42Mount(e, l, 100, 30, t36WritableSession(), true)
	d.Key("G")
	d.Settle()
	v := d.View()
	if len(l.table.Rows) != 100 || l.pg.more || !strings.Contains(v, "stopped: the server repeated a page") || reqs != 2 {
		t.Fatalf("%d rows, %d requests, more=%v:\n%s", len(l.table.Rows), reqs, l.pg.more, v)
	}
	d.Key("G")
	d.Settle()
	if reqs != 2 {
		t.Fatal("kept requesting after the traversal stopped")
	}
}
