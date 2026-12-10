package screen

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/atotto/clipboard"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

// ClipboardOutcome is how a copy ended. The zero value is a failure, so an
// unset or unknown outcome can never read as success.
type ClipboardOutcome uint8

const (
	ClipboardFailed   ClipboardOutcome = iota // nothing reached a clipboard
	ClipboardCopied                           // native clipboard accepted the text
	ClipboardTerminal                         // OSC52 written to the terminal; delivery unverifiable
)

// ClipboardResult is the typed feedback of CopyToClipboard.
type ClipboardResult struct {
	Outcome ClipboardOutcome
	Err     error // set when Outcome is ClipboardFailed
}

// maxOSC52Bytes keeps the base64 payload under the ~100 KB many terminals accept.
const maxOSC52Bytes = 74994

var (
	// clipboardWriteFunc is the native clipboard. Tests replace it.
	clipboardWriteFunc = clipboard.WriteAll
	// terminalOutput opens the controlling terminal for OSC52. It is never
	// stdout (which may be redirected) and never View output. Tests replace it.
	terminalOutput = openTerminal
)

var errNoTerminal = errors.New("no terminal for OSC52")

// openTerminal opens /dev/tty and refuses anything that is not a terminal.
// shortcut: /dev/tty only, so Windows has no OSC52 fallback; add CONOUT$ if needed.
func openTerminal() (io.WriteCloser, error) {
	if os.Getenv("TERM") == "dumb" {
		return nil, errNoTerminal
	}
	f, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return nil, errNoTerminal
	}
	if !term.IsTerminal(int(f.Fd())) {
		f.Close()
		return nil, errNoTerminal
	}
	return f, nil
}

// CopyToClipboard tries the native clipboard, then OSC52 on the terminal.
// OSC52 cannot confirm delivery, so it reports ClipboardTerminal, not Copied.
// The OSC52 payload is base64 built here from text; no data is written raw.
func CopyToClipboard(text string) ClipboardResult {
	if text == "" {
		return ClipboardResult{Err: errors.New("nothing to copy")}
	}
	nativeErr := clipboardWriteFunc(text)
	if nativeErr == nil {
		return ClipboardResult{Outcome: ClipboardCopied}
	}
	if len(text) > maxOSC52Bytes {
		return ClipboardResult{Err: fmt.Errorf("%w; too large for terminal clipboard", nativeErr)}
	}
	w, err := terminalOutput()
	if err != nil {
		return ClipboardResult{Err: nativeErr}
	}
	defer w.Close()
	if _, err := io.WriteString(w, ansi.SetSystemClipboard(text)); err != nil {
		return ClipboardResult{Err: fmt.Errorf("%w; terminal: %v", nativeErr, err)}
	}
	return ClipboardResult{Outcome: ClipboardTerminal}
}

// Flash renders the result for the status bar. copied is the success text
// ("Copied: abc"); it is only used for a native success.
func (r ClipboardResult) Flash(copied string) tui.FlashMsg {
	switch r.Outcome {
	case ClipboardCopied:
		return tui.FlashMsg{Text: cleanText(copied), Severity: component.Success}
	case ClipboardTerminal:
		return tui.FlashMsg{Text: "Sent to terminal clipboard (may be unsupported)", Severity: component.Warn}
	}
	msg := "Clipboard unavailable"
	if r.Err != nil {
		msg += ": " + cleanText(r.Err.Error())
	}
	return tui.FlashMsg{Text: msg, Severity: component.Error}
}

// cleanText drops terminal control sequences and control characters so data
// shown in a flash can never drive the terminal.
func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(s))
}
