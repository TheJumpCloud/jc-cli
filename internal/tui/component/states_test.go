package component

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/lipgloss"
)

func bind(k, desc string) key.Binding {
	return key.NewBinding(key.WithKeys(k), key.WithHelp(k, desc))
}

// assertBounded fails if out is wider or taller than w x h. exact additionally
// requires the styled layout to fill the box.
func assertBounded(t *testing.T, out string, w, h int, exact bool) {
	t.Helper()
	if lipgloss.Width(out) > w {
		t.Errorf("width %d > %d:\n%s", lipgloss.Width(out), w, out)
	}
	if lipgloss.Height(out) > h {
		t.Errorf("height %d > %d:\n%s", lipgloss.Height(out), h, out)
	}
	if exact && lipgloss.Height(out) != h {
		t.Errorf("height %d != %d", lipgloss.Height(out), h)
	}
}

var sizes = [][2]int{{20, 6}, {40, 10}, {80, 24}, {5, 1}, {20, 1}, {1, 1}}

func TestEmptyBoundedAndHonest(t *testing.T) {
	long := strings.Repeat("department:eq:Engineering ", 8)
	for _, s := range sizes {
		for _, plain := range []bool{false, true} {
			name := fmt.Sprintf("%dx%d/plain=%v", s[0], s[1], plain)
			t.Run(name, func(t *testing.T) {
				out := Empty{Width: s[0], Height: s[1], Noun: "users", Filter: long, Plain: plain,
					Actions: []key.Binding{bind("esc", "clear filter"), bind("ctrl+n", "create")}}.View()
				assertBounded(t, out, s[0], s[1], !plain)
			})
		}
	}
}

func TestEmptyActions(t *testing.T) {
	out := Empty{Width: 80, Height: 10, Noun: "users", Filter: "department:eq:Sales",
		Actions: []key.Binding{bind("esc", "clear filter")}}.View()
	for _, want := range []string{"No users match `department:eq:Sales`.", "esc clear filter"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	// read_only / no actions: no key hints at all, in particular no invented n or r.
	ro := Empty{Width: 80, Height: 10, Noun: "users"}.View()
	if !strings.Contains(ro, "No users found.") {
		t.Errorf("got\n%s", ro)
	}
	for _, bad := range []string{"esc", " n ", " r ", "create", "retry"} {
		if strings.Contains(ro, bad) {
			t.Errorf("read-only empty advertises %q:\n%s", bad, ro)
		}
	}
	// A disabled binding is not advertised.
	dis := bind("n", "create")
	dis.SetEnabled(false)
	out = Empty{Width: 80, Height: 5, Noun: "users", Actions: []key.Binding{dis}}.View()
	if strings.Contains(out, "create") {
		t.Errorf("disabled binding advertised:\n%s", out)
	}
}

func TestEmptyPlainText(t *testing.T) {
	out := Empty{Width: 40, Height: 5, Plain: true, PlainText: "(no users)"}.View()
	if out != "(no users)" {
		t.Errorf("got %q", out)
	}
	zero := Empty{Width: 0, Height: 5}
	if zero.View() != "" {
		t.Error("zero width should render nothing")
	}
}

func TestLoadingElapsedFromInjectedClock(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start.Add(3200 * time.Millisecond)
	l := Loading{Width: 60, Height: 12, Noun: "users", Started: start, Now: func() time.Time { return now },
		SkeletonWidths: []int{10, 20, 8}, Actions: []key.Binding{bind("esc", "cancel")}}
	out := l.View()
	e := style.Glyphs().Empty
	for _, want := range []string{"Loading users…", "3.2s", "esc cancel", strings.Repeat(e, 10) + "  " + strings.Repeat(e, 20) + "  " + strings.Repeat(e, 8)} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	assertBounded(t, out, 60, 12, true)
	now = start.Add(75 * time.Second)
	if !strings.Contains(l.View(), "1m15s") {
		t.Error("clock advance not reflected")
	}
	// No clock: no timer.
	l.Now = nil
	if strings.Contains(l.View(), "0.0s") {
		t.Error("timer shown without clock")
	}
	// Frame advances the spinner without any timer in the component.
	a, b := Loading{Width: 30, Height: 3, Frame: 0}.View(), Loading{Width: 30, Height: 3, Frame: 1}.View()
	if a == b {
		t.Error("frame did not change spinner")
	}
}

func TestLoadingBounded(t *testing.T) {
	for _, s := range sizes {
		out := Loading{Width: s[0], Height: s[1], Noun: strings.Repeat("verylongnoun", 6),
			SkeletonWidths: []int{30, 30, 30}, Actions: []key.Binding{bind("esc", "cancel request now")}}.View()
		assertBounded(t, out, s[0], s[1], true)
	}
}

func TestLoadingPlain(t *testing.T) {
	l := Loading{Width: 30, Height: 4, Noun: "users", Plain: true, Frame: 3, SkeletonWidths: []int{5},
		Started: time.Unix(0, 0), Now: time.Now}
	out := l.View()
	if out != "Loading users…" {
		t.Errorf("got %q", out)
	}
	l.PlainText = "fetching users, please wait"
	if got := l.View(); !strings.Contains(got, "fetching users") || strings.ContainsAny(got, "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏░") {
		t.Errorf("plain output animated or ignored caller text: %q", got)
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestErrorPanelMapping(t *testing.T) {
	apiErr := func(code int) error {
		return fmt.Errorf("list users: %w", api.NewAPIError(code, "/api/systemusers", nil))
	}
	tests := []struct {
		name    string
		p       ErrorPanel
		want    []string
		notWant []string
	}{
		{"401", ErrorPanel{Err: apiErr(401)}, []string{"API key rejected", "401", "jc auth login", "jc doctor"}, nil},
		{"403", ErrorPanel{Err: apiErr(403)}, []string{"Permission denied", "403"}, nil},
		{"429 unknown delay", ErrorPanel{Err: apiErr(429)}, []string{"Rate limited", "Wait a moment"}, []string{"Retrying in"}},
		{"429 scheduled", ErrorPanel{Err: apiErr(429), RetryIn: 4200 * time.Millisecond}, []string{"Retrying in 5s"}, nil},
		{"404 integration", ErrorPanel{Err: apiErr(404), Integration: "Workday"}, []string{"Workday is not configured", "HTTP 404"}, []string{"jc doctor"}},
		{"404 unknown", ErrorPanel{Err: apiErr(404)}, []string{"Not found (HTTP 404)", "not an empty result"}, []string{"0 records", "No results"}},
		{"500", ErrorPanel{Err: apiErr(503)}, []string{"server error (HTTP 503)"}, nil},
		{"cancelled", ErrorPanel{Err: fmt.Errorf("fetch: %w", context.Canceled)}, []string{"Cancelled"}, []string{"Can't reach", "Timed out"}},
		{"deadline", ErrorPanel{Err: context.DeadlineExceeded, Host: "https://console.jumpcloud.eu/api?x-api-key=SECRET", Region: "eu"},
			[]string{"Timed out reaching console.jumpcloud.eu (region: eu)"}, []string{"SECRET", "x-api-key"}},
		{"net timeout", ErrorPanel{Err: timeoutErr{}, Host: "api.jumpcloud.com"}, []string{"Timed out reaching api.jumpcloud.com"}, nil},
		{"network url error", ErrorPanel{Err: &url.Error{Op: "Get", URL: "https://user:pw@console.jumpcloud.com/x?key=SECRET", Err: errors.New("no such host")}},
			[]string{"Can't reach console.jumpcloud.com"}, []string{"SECRET", "user:pw", "pw@"}},
		{"generic", ErrorPanel{Err: errors.New("boom")}, []string{"Request failed", "boom"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.p.Width, tc.p.Height = 100, 14
			out := tc.p.View()
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("missing %q in\n%s", w, out)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(out, w) {
					t.Errorf("unexpected %q in\n%s", w, out)
				}
			}
		})
	}
}

func TestErrorPanelBounded(t *testing.T) {
	long := errors.New(strings.Repeat("connection reset by peer while reading response body ", 12) + strings.Repeat("x", 90))
	errs := []error{long, api.NewAPIError(404, "/api/"+strings.Repeat("seg/", 30), []byte(strings.Repeat("not found ", 50))), context.Canceled, &url.Error{Op: "Get", URL: "https://h/", Err: long}}
	for _, err := range errs {
		for _, s := range sizes {
			for _, plain := range []bool{false, true} {
				out := ErrorPanel{Width: s[0], Height: s[1], Err: err, Plain: plain, Host: "console.jumpcloud.com", Region: "eu",
					Actions: []key.Binding{bind("esc", "back"), bind("ctrl+r", "retry")}}.View()
				assertBounded(t, out, s[0], s[1], !plain)
			}
		}
	}
}

func TestErrorPanelNilAndActions(t *testing.T) {
	nilPanel := ErrorPanel{Width: 40, Height: 10}
	if got := nilPanel.View(); got != "" {
		t.Errorf("nil error rendered %q", got)
	}
	// No retry capability: no retry hint or invented key anywhere.
	out := ErrorPanel{Width: 80, Height: 12, Err: api.NewAPIError(500, "/x", nil)}.View()
	for _, bad := range []string{"retry", "Retry", " r ", "esc"} {
		if strings.Contains(out, bad) {
			t.Errorf("advertised %q without capability:\n%s", bad, out)
		}
	}
	out = ErrorPanel{Width: 80, Height: 12, Err: api.NewAPIError(500, "/x", nil), Actions: []key.Binding{bind("ctrl+r", "retry")}}.View()
	if !strings.Contains(out, "ctrl+r retry") {
		t.Errorf("injected action missing:\n%s", out)
	}
}

func TestErrorPanelPlain(t *testing.T) {
	out := ErrorPanel{Width: 60, Height: 5, Err: errors.New("boom"), Plain: true, PlainText: "Error: users failed (password=hunter2)"}.View()
	if strings.Contains(out, "hunter2") || !strings.Contains(out, "Error: users failed") {
		t.Errorf("got %q", out)
	}
	gen := ErrorPanel{Width: 60, Height: 8, Err: api.NewAPIError(401, "/x", nil), Plain: true}.View()
	if strings.Contains(gen, "\x1b") || !strings.Contains(gen, "jc auth login") {
		t.Errorf("got %q", gen)
	}
}

func TestErrorPanelRedactsCredentials(t *testing.T) {
	secrets := []string{
		"jca_0123456789abcdef0123456789abcdef01234567",
		"0123456789abcdef0123456789abcdef0123456789abcdef",
		"hunter2",
		"s3cr3tTokenValue",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2ln",
		"abc123key",
	}
	msgs := []string{
		`Get "https://console.jumpcloud.com/api/x?x-api-key=abc123key&limit=1": dial tcp: lookup failed`,
		`request failed: x-api-key: jca_0123456789abcdef0123456789abcdef01234567`,
		`Authorization: Bearer s3cr3tTokenValue`,
		`unexpected {"password":"hunter2","user":"alice"}`,
		`login password=hunter2 rejected`,
		`token eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2ln expired`,
		`key 0123456789abcdef0123456789abcdef0123456789abcdef bad`,
		`Get "https://alice:hunter2@host/x": refused`,
	}
	for _, m := range msgs {
		for _, err := range []error{errors.New(m), api.NewAPIError(400, "/x?x-api-key=abc123key", []byte(m))} {
			out := ErrorPanel{Width: 400, Height: 20, Err: err}.View()
			for _, s := range secrets {
				if strings.Contains(out, s) {
					t.Errorf("leaked %q from %q:\n%s", s, m, out)
				}
			}
		}
	}
	// The useful cause survives.
	out := ErrorPanel{Width: 120, Height: 10, Err: errors.New(`dial tcp 10.0.0.1:443: connection refused (password=hunter2)`)}.View()
	if !strings.Contains(out, "dial tcp 10.0.0.1:443: connection refused") || strings.Contains(out, "hunter2") {
		t.Errorf("cause not preserved/redacted:\n%s", out)
	}
}
