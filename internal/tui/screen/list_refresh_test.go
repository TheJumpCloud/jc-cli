package screen

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
)

// t5RefreshSetup loads all 250 rows (three pages of 100) and parks the cursor
// on row n (1-based).
func t5RefreshSetup(t *testing.T, n int) (*t42Backend, *ListScreen, *uxDriver) {
	t.Helper()
	_, b, l, d := t42Setup(t, 250, 100, 30)
	for i := 0; i < 4 && l.pg.more; i++ {
		d.Key("G")
		d.Settle()
	}
	if len(l.all) != 250 {
		t.Fatalf("setup loaded %d rows", len(l.all))
	}
	l.table.Cursor = n - 1
	l.table.MoveCursor(0)
	if got := t42SelectedID(l); got != tui.RowID(l.all[n-1], "_id") {
		t.Fatalf("cursor id %s", got)
	}
	return b, l, d
}

func TestRefreshRestoresDepthAndCursor(t *testing.T) {
	for _, c := range []struct {
		row, wantRows, wantReqs int
		how                     string
	}{
		{row: 50, wantRows: 100, wantReqs: 1, how: "r"},    // on the first page: one request
		{row: 100, wantRows: 100, wantReqs: 1, how: "r"},   // last row of page one
		{row: 101, wantRows: 200, wantReqs: 2, how: "r"},   // first row of page two
		{row: 200, wantRows: 200, wantReqs: 2, how: "r"},   // the R4 case
		{row: 200, wantRows: 200, wantReqs: 2, how: "msg"}, // after an edit or delete elsewhere
		{row: 201, wantRows: 250, wantReqs: 3, how: "r"},
		{row: 250, wantRows: 250, wantReqs: 3, how: "r"},
		{row: 250, wantRows: 250, wantReqs: 3, how: "msg"},
	} {
		t.Run(fmt.Sprintf("row%d/%s", c.row, c.how), func(t *testing.T) {
			b, l, d := t5RefreshSetup(t, c.row)
			want := t42SelectedID(l)
			before := b.requests("GET /api/systemusers")
			if c.how == "r" {
				d.Key("r")
			} else {
				d.Send(tui.RefreshListMsg{})
			}
			// The old rows stay up until the walk back is done.
			d.Collect()
			d.DeliverAll()
			if l.rf != nil && (len(l.all) != 250 || len(l.table.Rows) != 250 || t42SelectedID(l) != want) {
				t.Fatalf("rows changed under the user mid-refresh: %d rows, cursor %s", len(l.all), t42SelectedID(l))
			}
			d.Settle()
			if n := b.requests("GET /api/systemusers") - before; n != c.wantReqs {
				t.Fatalf("%d requests, want %d: %v", n, c.wantReqs, b.reqs)
			}
			if len(l.all) != c.wantRows || len(l.table.Rows) != c.wantRows {
				t.Fatalf("%d rows after refresh, want %d", len(l.all), c.wantRows)
			}
			if got := t42SelectedID(l); got != want {
				t.Fatalf("cursor on %s, want %s", got, want)
			}
			if l.rf != nil || l.pg.inflight() || l.loading {
				t.Fatalf("refresh did not finish: rf=%v inflight=%v loading=%v", l.rf != nil, l.pg.inflight(), l.loading)
			}
			// the pager still pages on from where the refresh stopped
			if c.wantRows < 250 {
				if !l.pg.more {
					t.Fatal("pager lost its continuation")
				}
				d.Key("G")
				d.Settle()
				if len(l.all) <= c.wantRows {
					t.Fatalf("paging after refresh stuck at %d", len(l.all))
				}
			}
		})
	}
}

// Rows keep their place while a refresh is mid-walk: never blank, never fewer.
func TestRefreshKeepsOldRowsOnScreenUntilDone(t *testing.T) {
	b, l, d := t5RefreshSetup(t, 240)
	want := t42SelectedID(l)
	page2 := b.requests("skip=100")
	d.Key("r")
	steps := 0
	for d.Pending() > 0 || len(d.Held()) > 0 {
		d.Collect()
		d.DeliverAll()
		steps++
		if l.rf != nil {
			if len(l.table.Rows) != 250 || t42SelectedID(l) != want || !strings.Contains(d.View(), "refreshing") {
				t.Fatalf("step %d: %d rows, cursor %s\n%s", steps, len(l.table.Rows), t42SelectedID(l), d.View())
			}
		}
	}
	if l.rf != nil || len(l.all) != 250 || t42SelectedID(l) != want {
		t.Fatalf("done: rf=%v rows=%d cursor=%s", l.rf != nil, len(l.all), t42SelectedID(l))
	}
	if n := b.requests("skip=100") - page2; n != 1 {
		t.Fatalf("page two requested %d times", n)
	}
}

// The user's row is gone (deleted elsewhere): the walk ends at the old depth or
// the end of the data, and the cursor stays on a nearby row.
func TestRefreshWhenTheRowIsGone(t *testing.T) {
	b, l, d := t5RefreshSetup(t, 240)
	b.mu.Lock()
	b.rows = append(append([]json.RawMessage(nil), b.rows[:239]...), b.rows[240:]...)
	b.mu.Unlock()
	before := b.requests("GET /api/systemusers")
	d.Key("r")
	d.Settle()
	if n := b.requests("GET /api/systemusers") - before; n != 3 {
		t.Fatalf("%d requests: %v", n, b.reqs)
	}
	if len(l.all) != 249 || l.pg.more || l.rf != nil {
		t.Fatalf("rows=%d more=%v", len(l.all), l.pg.more)
	}
	if l.table.Cursor < 0 || l.table.Cursor >= len(l.table.Rows) || t42SelectedID(l) == "" {
		t.Fatalf("cursor %d", l.table.Cursor)
	}
}

// Ten pages at most per refresh, one request at a time.
func TestRefreshIsCappedAtTenPages(t *testing.T) {
	_, b, l, d := t42Setup(t, 1500, 100, 30)
	for i := 0; i < 20 && l.pg.more; i++ {
		d.Key("G")
		d.Settle()
	}
	if len(l.all) != 1500 {
		t.Fatalf("setup loaded %d", len(l.all))
	}
	l.table.Cursor = 1499
	l.table.MoveCursor(0)
	before := b.requests("GET /api/systemusers")
	d.Key("r")
	for d.Pending() > 0 || len(d.Held()) > 0 {
		if d.Pending() > 1 {
			t.Fatalf("%d commands queued: more than one request outstanding", d.Pending())
		}
		d.Collect()
		d.DeliverAll()
	}
	if n := b.requests("GET /api/systemusers") - before; n != listRefreshPages {
		t.Fatalf("%d requests, want the cap %d", n, listRefreshPages)
	}
	if len(l.all) != 1000 || l.rf != nil || !l.pg.more {
		t.Fatalf("rows=%d more=%v", len(l.all), l.pg.more)
	}
	if l.table.Cursor < 0 || l.table.Cursor >= len(l.table.Rows) {
		t.Fatalf("cursor %d", l.table.Cursor)
	}
	// still paging on demand afterwards
	d.Key("G")
	d.Settle()
	if len(l.all) != 1100 {
		t.Fatalf("paging after a capped refresh: %d rows", len(l.all))
	}
}

// Esc stops the walk: no further request, the pages already fetched are kept
// and paging can resume with m.
func TestRefreshEscStopsTheWalk(t *testing.T) {
	b, l, d := t5RefreshSetup(t, 240)
	before := b.requests("GET /api/systemusers")
	d.Key("r")
	d.Collect()
	d.DeliverAll() // page one is in; page two is outstanding
	if l.rf == nil || !l.pg.inflight() || d.Pending() == 0 {
		t.Fatalf("expected a refresh mid-walk: rf=%v inflight=%v pending=%d", l.rf != nil, l.pg.inflight(), d.Pending())
	}
	d.Key("esc")
	if l.rf != nil || l.pg.inflight() || l.loading {
		t.Fatalf("esc did not stop it: rf=%v inflight=%v loading=%v", l.rf != nil, l.pg.inflight(), l.loading)
	}
	d.Drop() // the cancelled request's reply, had it run
	d.Settle()
	if n := b.requests("GET /api/systemusers") - before; n != 1 {
		t.Fatalf("%d requests after cancel, want 1: %v", n, b.reqs)
	}
	if len(l.all) != 100 || len(l.table.Rows) != 100 || l.table.Cursor >= 100 {
		t.Fatalf("after cancel: %d rows, cursor %d", len(l.all), l.table.Cursor)
	}
	if !l.pg.cancelled || !l.pg.more || l.pg.traversal == nil {
		t.Fatalf("pager not resumable: cancelled=%v more=%v", l.pg.cancelled, l.pg.more)
	}
	// m resumes; nothing was lost
	for i := 0; i < 3 && l.pg.more; i++ {
		d.Key("m")
		d.Settle()
	}
	if len(l.all) != 250 {
		t.Fatalf("resume reached %d rows", len(l.all))
	}
}

// Esc before the first page of the refresh arrives leaves the old rows alone.
func TestRefreshEscBeforeFirstPageKeepsOldRows(t *testing.T) {
	_, l, d := t5RefreshSetup(t, 240)
	want := t42SelectedID(l)
	d.Key("r")
	d.Key("esc")
	d.Drop()
	d.Settle()
	if len(l.all) != 250 || t42SelectedID(l) != want || l.rf != nil || l.loading {
		t.Fatalf("rows=%d cursor=%s rf=%v", len(l.all), t42SelectedID(l), l.rf != nil)
	}
}

// A page failing mid-walk keeps the fresh pages and offers a retry.
func TestRefreshPageErrorKeepsFreshRows(t *testing.T) {
	b, l, d := t5RefreshSetup(t, 240)
	b.mu.Lock()
	b.failSkip[100] = 1
	b.mu.Unlock()
	d.Key("r")
	d.Settle()
	if l.rf != nil || l.loading || l.pg.pageErr == nil {
		t.Fatalf("rf=%v loading=%v pageErr=%v", l.rf != nil, l.loading, l.pg.pageErr)
	}
	if len(l.all) != 100 {
		t.Fatalf("%d rows", len(l.all))
	}
	d.Key("m") // retry
	d.Settle()
	if len(l.all) != 200 || l.pg.pageErr != nil {
		t.Fatalf("retry: %d rows, err %v", len(l.all), l.pg.pageErr)
	}
}

// A failing first page of a refresh leaves the older rows, as before.
func TestRefreshFirstPageErrorKeepsOldRows(t *testing.T) {
	b, l, d := t5RefreshSetup(t, 240)
	want := t42SelectedID(l)
	b.mu.Lock()
	b.failSkip[0] = 1
	b.mu.Unlock()
	d.Key("r")
	d.Settle()
	if l.rf != nil || l.refreshErr == nil || len(l.all) != 250 || t42SelectedID(l) != want {
		t.Fatalf("rf=%v err=%v rows=%d", l.rf != nil, l.refreshErr, len(l.all))
	}
}
