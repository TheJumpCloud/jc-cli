package screen

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
)

// Tests never reach a real terminal: the default seam is a non-TTY.
func init() {
	// Nor does any test export into the real Downloads or the package directory.
	exportRoot, err := os.MkdirTemp("", "jc-screen-test-")
	if err != nil {
		panic(err)
	}
	userHomeDir = func() (string, error) { return exportRoot, nil }
	getwd = func() (string, error) { return exportRoot, nil }
	terminalOutput = func() (io.WriteCloser, error) { return nil, errNoTerminal }
}

type termBuf struct{ bytes.Buffer }

func (*termBuf) Close() error { return nil }

func stubClipboard(t *testing.T, native func(string) error, tty io.WriteCloser) {
	t.Helper()
	oc, ot := clipboardWriteFunc, terminalOutput
	clipboardWriteFunc = native
	terminalOutput = func() (io.WriteCloser, error) {
		if tty == nil {
			return nil, errNoTerminal
		}
		return tty, nil
	}
	t.Cleanup(func() { clipboardWriteFunc, terminalOutput = oc, ot })
}

func TestClipboardNativeSuccessSaysCopied(t *testing.T) {
	tty := &termBuf{}
	var got string
	stubClipboard(t, func(s string) error { got = s; return nil }, tty)
	r := CopyToClipboard("abc")
	f := r.Flash("Copied: abc")
	if r.Outcome != ClipboardCopied || got != "abc" || f.Text != "Copied: abc" || f.Severity != component.Success {
		t.Fatalf("result %+v flash %+v got %q", r, f, got)
	}
	if tty.Len() != 0 {
		t.Error("OSC52 written despite native success")
	}
}

func TestClipboardNativeFailureNonTTYNeverClaimsCopied(t *testing.T) {
	stubClipboard(t, func(string) error { return errors.New("no xclip") }, nil)
	r := CopyToClipboard("abc")
	f := r.Flash("Copied: abc")
	if r.Outcome != ClipboardFailed || r.Err == nil || strings.Contains(f.Text, "Copied") ||
		!strings.Contains(f.Text, "no xclip") || f.Severity != component.Error {
		t.Fatalf("result %+v flash %+v", r, f)
	}
}

func TestClipboardNativeFailureTTYFallsBackToOSC52(t *testing.T) {
	tty := &termBuf{}
	stubClipboard(t, func(string) error { return errors.New("no xclip") }, tty)
	r := CopyToClipboard("hello")
	f := r.Flash("Copied: hello")
	if r.Outcome != ClipboardTerminal || f.Text != "Sent to terminal clipboard (may be unsupported)" || f.Severity != component.Warn {
		t.Fatalf("result %+v flash %+v", r, f)
	}
	if tty.String() != "\x1b]52;c;aGVsbG8=\a" { // base64("hello")
		t.Errorf("tty got %q", tty.String())
	}
	if strings.ContainsAny(f.Text, "\x1b\a") || strings.Contains(f.Text, "aGVsbG8") {
		t.Errorf("flash leaks the OSC payload: %q", f.Text)
	}
}

type failWriter struct{}

func (*failWriter) Close() error { return nil }

func (*failWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestClipboardTerminalWriteErrorIsFailure(t *testing.T) {
	stubClipboard(t, func(string) error { return errors.New("native") }, &failWriter{})
	r := CopyToClipboard("x")
	if r.Outcome != ClipboardFailed || !strings.Contains(r.Err.Error(), "broken pipe") {
		t.Fatalf("result %+v", r)
	}
}

func TestClipboardDataNeverReachesTerminalRaw(t *testing.T) {
	tty := &termBuf{}
	stubClipboard(t, func(string) error { return errors.New("native") }, tty)
	evil := "x\x1b]0;pwned\a\x1b[2J"
	CopyToClipboard(evil)
	if strings.Contains(tty.String(), "pwned") || strings.Count(tty.String(), "\x1b") != 1 || strings.Count(tty.String(), "\a") != 1 {
		t.Errorf("raw data in terminal stream: %q", tty.String())
	}
	stubClipboard(t, func(string) error { return nil }, nil)
	f := CopyToClipboard(evil).Flash("Copied: " + evil)
	if strings.ContainsAny(f.Text, "\x1b\a") || strings.Contains(f.Text, "[2J") {
		t.Errorf("control sequence in flash: %q", f.Text)
	}
}

func TestClipboardEmptyAndOversizeFail(t *testing.T) {
	tty := &termBuf{}
	stubClipboard(t, func(string) error { return errors.New("native") }, tty)
	if r := CopyToClipboard(""); r.Outcome != ClipboardFailed {
		t.Errorf("empty: %+v", r)
	}
	if r := CopyToClipboard(strings.Repeat("a", maxOSC52Bytes+1)); r.Outcome != ClipboardFailed || tty.Len() != 0 {
		t.Errorf("oversize: %+v tty=%d", r, tty.Len())
	}
}

func TestClipboardZeroResultIsFailure(t *testing.T) {
	if f := (ClipboardResult{}).Flash("Copied: x"); strings.Contains(f.Text, "Copied") {
		t.Errorf("zero result claims success: %q", f.Text)
	}
}

func TestClipboardExportReportsHonestly(t *testing.T) {
	stubClipboard(t, func(string) error { return errors.New("native") }, nil)
	if _, err := exportSingleToClipboard([]byte(`{"a":1}`)); err == nil || strings.Contains(err.Error(), "Copied") {
		t.Errorf("failure must be an error, got %v", err)
	}
	stubClipboard(t, func(string) error { return errors.New("native") }, &termBuf{})
	msg, err := exportSingleToClipboard([]byte(`{"a":1}`))
	if err != nil || msg != "Sent to terminal clipboard (may be unsupported)" {
		t.Errorf("got %q, %v", msg, err)
	}
}
