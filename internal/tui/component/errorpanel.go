package component

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
)

// ErrorPanel renders a centered, actionable error: a title, a next step and
// the redacted cause. It never turns an error into an empty result.
type ErrorPanel struct {
	Width, Height int
	Err           error
	// Integration names the resource's integration (e.g. "Workday") when the
	// caller knows an unconfigured integration answers 404. Empty means a
	// 404 is unexplained and is shown as an error.
	Integration string
	// Host is the API host or base URL and Region the active region; both are
	// sanitized (host only, no credentials or query) before display.
	Host, Region string
	// RetryIn is the delay of an actually scheduled retry; zero means none is
	// scheduled and no delay is shown.
	RetryIn time.Duration
	// Actions are installed bindings to advertise (retry, back, ...).
	Actions []key.Binding
	// Plain drops styling; PlainText, when set, replaces the generated text.
	Plain     bool
	PlainText string
}

var redactions = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`(\w+://)[^/\s@"']+@`), "${1}"},
	{regexp.MustCompile(`\?[^\s"'?]+`), ""},
	{regexp.MustCompile(`(?i)(["']?(?:x-api-key|api[_-]?key|access[_-]?token|refresh[_-]?token|id[_-]?token|client[_-]?secret|token|password|passwd|pwd|secret|authorization|auth)["']?\s*[:=]\s*)(?:(?:bearer|basic)\s+)?(?:"[^"]*"|'[^']*'|[^\s,;&"']+)`), "${1}[redacted]"},
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{6,}`), "${1} [redacted]"},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`), "[redacted]"},
	{regexp.MustCompile(`\bjca_[A-Za-z0-9]+`), "[redacted]"},
	{regexp.MustCompile(`\b[A-Za-z0-9_-]{40,}\b`), "[redacted]"},
}

// redact removes credentials and query strings from error text.
func redact(s string) string {
	s = clean(s)
	for _, r := range redactions {
		s = r.re.ReplaceAllString(s, r.repl)
	}
	return s
}

// hostOnly reduces a host or URL to its bare hostname.
func hostOnly(s string) string {
	s = clean(s)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "//" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

var regionRe = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// View renders the error panel. A nil Err renders nothing.
func (p ErrorPanel) View() string {
	if p.Err == nil {
		return ""
	}
	title, hint := p.describe()
	body := []line{{text: title, st: style.Error}}
	if hint != "" {
		body = append(body, line{text: hint, st: style.NormalRow})
	}
	if cause := redact(p.Err.Error()); cause != "" {
		body = append(body, line{}, line{text: cause, st: style.DimRow})
	}
	var footer []line
	if !p.Plain {
		if a := actionLines(p.Width, p.Actions); len(a) > 0 {
			footer = append([]line{{}}, a...)
		}
	}
	return render(p.Width, p.Height, p.Plain, redact(p.PlainText), body, footer)
}

// describe maps the error to a title and a next step.
func (p ErrorPanel) describe() (title, hint string) {
	err := p.Err
	if errors.Is(err, context.Canceled) {
		return "Cancelled", "The request was cancelled before it finished. Nothing was loaded."
	}
	var apiErr *api.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusUnauthorized:
			return "API key rejected (HTTP 401)", "Run `jc auth login`, or check `jc doctor`."
		case http.StatusForbidden:
			return "Permission denied (HTTP 403)", "Your admin role cannot access this. Ask an administrator for access."
		case http.StatusTooManyRequests:
			if p.RetryIn > 0 {
				return "Rate limited (HTTP 429)", fmt.Sprintf("Retrying in %s.", formatDelay(p.RetryIn))
			}
			return "Rate limited (HTTP 429)", "Too many requests. Wait a moment before trying again."
		case http.StatusNotFound:
			if n := clean(p.Integration); n != "" {
				return n + " is not configured (HTTP 404)", "This organization has no " + n + " integration set up, so there is nothing to list."
			}
			return "Not found (HTTP 404)", "This is an error, not an empty result. The endpoint may be wrong or the region mismatched; check `jc doctor`."
		}
		if apiErr.StatusCode >= 500 {
			return fmt.Sprintf("JumpCloud server error (HTTP %d)", apiErr.StatusCode), "The service failed to answer. Try again shortly."
		}
		return fmt.Sprintf("Request failed (HTTP %d)", apiErr.StatusCode), ""
	}
	var ue *url.Error
	var ne net.Error
	timeout := errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
	if timeout || errors.As(err, &ne) || errors.As(err, &ue) {
		host := hostOnly(p.Host)
		if host == "" && errors.As(err, &ue) {
			host = hostOnly(ue.URL)
		}
		if host == "" {
			host = "JumpCloud"
		}
		where := host
		if r := regionRe.ReplaceAllString(clean(p.Region), ""); r != "" && len(r) <= 16 {
			where += " (region: " + r + ")"
		}
		if timeout {
			return "Timed out reaching " + where, "Check your network connection, or try again."
		}
		return "Can't reach " + where, "Check your network connection and region with `jc doctor`."
	}
	return "Request failed", ""
}

func formatDelay(d time.Duration) string {
	if d < time.Minute {
		s := int((d + time.Second - 1) / time.Second)
		return fmt.Sprintf("%ds", s)
	}
	return d.Round(time.Second).String()
}
