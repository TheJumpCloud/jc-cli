package component

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/TheJumpCloud/jc-cli/internal/tui/session"
	"github.com/TheJumpCloud/jc-cli/internal/tui/style"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// attacks maps each attack class to a payload wrapped in visible text.
var attacks = map[string]string{
	"osc52-bel":        "a\x1b]52;c;QUJD\x07b",
	"osc52-st":         "a\x1b]52;c;QUJD\x1b\\b",
	"osc52-c1-st":      "a\x1b]52;c;QUJD\u009cb",
	"clear-screen":     "a\x1b[2Jb",
	"csi-8bit":         "a\u009b2Jb",
	"dcs":              "a\x1bP1$r0m\x1b\\b",
	"dcs-8bit":         "a\u0090q\u009cb",
	"apc":              "a\x1b_payload\x1b\\b",
	"pm":               "a\x1b^payload\x1b\\b",
	"sos":              "a\x1bXpayload\x1b\\b",
	"osc-unterminated": "visible\x1b]0;title with no end",
	"cr":               "a\rb",
	"crlf":             "a\r\nb",
	"lf":               "a\nb",
	"u2028":            "a\u2028b",
	"u2029":            "a\u2029b",
	"rlo":              "a\u202eb",
	"lri":              "a\u2066b\u2069",
	"lrm":              "a\u200eb",
	"zwsp":             "a\u200bb",
	"bom":              "a\ufeffb",
	"word-joiner":      "a\u2060b",
	"invisible-ops":    "a\u2061\u2062\u2063\u2064b",
	"mongolian-vs":     "a\u180eb",
	"alm":              "a\u061cb",
	"del":              "a\x7fb",
	"bel":              "a\x07b",
	"nul":              "a\x00b",
	"tab":              "a\tb",
	"sgr":              "\x1b[31mred\x1b[0m",
	"two-byte-esc":     "a\x1bcb",
	"lone-esc":         "a\x1b",
	"invalid-utf8":     "a\xff\xfe\xc3b\xed\xa0\x80",
	"c1-nel":           "a\u0085b",
}

// keeps must come out unchanged.
var keeps = map[string]string{
	"zwnj-script": "می\u200cخواهم",
	"zwj-family":  "👨‍👩‍👧‍👦",
	"flags":       "🇯🇵🇺🇸🇩🇪",
	"variation":   "❤\ufe0f ☺\ufe0e 1\ufe0f\u20e3",
	"cjk":         "李小龍 こんにちは 한국어",
	"combining":   "e\u0301 a\u0308 n\u0303",
	"plain":       "hello world",
	"empty":       "",
}

func unsafeRune(r rune) bool {
	return r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f ||
		r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 ||
		r == 0x200e || r == 0x200f || r == 0x061c || r == 0x2028 || r == 0x2029 ||
		r == 0x200b || r >= 0x2060 && r <= 0x2064 || r == 0x180e || r == 0xfeff
}

func assertNoControls(t *testing.T, label, s string) {
	t.Helper()
	if !utf8.ValidString(s) {
		t.Errorf("%s: invalid UTF-8 in %q", label, s)
	}
	for _, r := range s {
		if unsafeRune(r) {
			t.Errorf("%s: control %U survives in %q", label, r, s)
			return
		}
	}
}

func TestSanitizeTerminalText_Attacks(t *testing.T) {
	for name, in := range attacks {
		t.Run(name, func(t *testing.T) {
			out := SanitizeTerminalText(in)
			assertNoControls(t, name, out)
			if again := SanitizeTerminalText(out); again != out {
				t.Errorf("not idempotent: %q -> %q", out, again)
			}
			// the escape body must not leak as text
			for _, leak := range []string{"52;c", "QUJD", "[2J", "payload", "title with no end"} {
				if strings.Contains(out, leak) {
					t.Errorf("sequence body %q leaked: %q", leak, out)
				}
			}
		})
	}
}

func TestSanitizeTerminalText_Exact(t *testing.T) {
	glyph := lineBreakGlyph()
	for in, want := range map[string]string{
		"a\x1b]52;c;QUJD\x07b":                 "ab",
		"a\x1b]52;c;QUJD\x1b\\b":               "ab",
		"a\x1b[2Jb":                            "ab",
		"a\u009b2Jb":                           "ab",
		"visible\x1b]0;no end":                 "visible",
		"a\r\nb":                               "a" + glyph + "b",
		"a\rb":                                 "a" + glyph + "b",
		"a\u2028b":                             "a" + glyph + "b",
		"a\u202eb\u200e\u061c":                 "ab",
		"a\u200bb\ufeffc\u2060d\u2064e\u180ef": "abcdef",
		"a\x7fb":                               "ab",
		"a\tb":                                 "a    b",
		"a\xffb":                               "a\ufffdb",
	} {
		if got := SanitizeTerminalText(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestSanitizeTerminalText_Keeps(t *testing.T) {
	for name, in := range keeps {
		t.Run(name, func(t *testing.T) {
			if got := SanitizeTerminalText(in); got != in {
				t.Errorf("changed %q -> %q", in, got)
			}
		})
	}
}

func TestSanitizeTerminalText_ASCIIGlyph(t *testing.T) {
	t.Setenv("JC_TUI_ASCII", "1")
	style.SetASCII(true)
	t.Cleanup(func() { style.SetASCII(false) })
	if got := SanitizeTerminalText("a\nb"); got != "a|b" {
		t.Errorf("got %q", got)
	}
}

func FuzzSanitizeTerminalText(f *testing.F) {
	for _, m := range []map[string]string{attacks, keeps} {
		for _, s := range m {
			f.Add(s)
		}
	}
	f.Add("\x1b[")
	f.Add("\x1b]")
	f.Add("\xc2")
	f.Add("\u200b\ufeff\u2060\u180e")
	f.Add("\xc2\x9b")
	f.Add("\x1b\x1b\x1b]52;;\x07\x1b")
	f.Fuzz(func(t *testing.T, s string) {
		out := SanitizeTerminalText(s)
		assertNoControls(t, "fuzz", out)
		if again := SanitizeTerminalText(out); again != out {
			t.Fatalf("not idempotent: %q -> %q -> %q", s, out, again)
		}
	})
}

// sgr matches the only escape sequence the table's own styling may emit.
var sgr = regexp.MustCompile("\x1b\\[[0-9;:]*m")

func attackRows(t *testing.T, v string) []json.RawMessage {
	t.Helper()
	var rows []json.RawMessage
	for _, a := range []string{v, "plain"} {
		b, err := json.Marshal(map[string]string{"a": a, "b": "END"})
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, b)
	}
	return rows
}

func attackTable(t *testing.T, v string, width int) *Table {
	return &Table{
		Specs: []Column{
			{Key: "a", Title: v, Sort: SortText},
			{Key: "b", Title: "B" + v},
		},
		Rows: attackRows(t, v), Width: width, Height: 5, Cursor: 1,
	}
}

// checkLayout asserts every line fits and column "b" starts at the same cell.
func checkLayout(t *testing.T, name string, out string, width int) {
	t.Helper()
	col := -1
	for i, ln := range strings.Split(out, "\n") {
		if w := ansi.StringWidth(ln); w > width {
			t.Errorf("%s line %d width %d > %d: %q", name, i, w, width, ln)
		}
		if k := strings.Index(ansi.Strip(ln), "END"); k >= 0 {
			c := ansi.StringWidth(ansi.Strip(ln)[:k])
			if col >= 0 && c != col {
				t.Errorf("%s: misaligned column %d vs %d in %q", name, c, col, out)
			}
			col = c
		}
	}
}

func TestTable_AttackStringsASCIIProfile(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	for name, v := range attacks {
		for _, width := range []int{12, 40, 100} {
			out := attackTable(t, v, width).View()
			if strings.ContainsRune(out, 0x1b) {
				t.Errorf("%s w=%d: ESC in ascii-profile output %q", name, width, out)
			}
			assertNoControlsExceptNL(t, name, out)
			checkLayout(t, name, out, width)
		}
	}
}

func TestTable_AttackStringsColourOnlySGR(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	for name, v := range attacks {
		out := attackTable(t, v, 60).View()
		if !strings.Contains(out, "\x1b[") {
			t.Fatalf("%s: expected styled output", name)
		}
		rest := sgr.ReplaceAllString(out, "")
		if strings.ContainsRune(rest, 0x1b) {
			t.Errorf("%s: non-SGR escape survives: %q", name, out)
		}
		assertNoControlsExceptNL(t, name, rest)
		checkLayout(t, name, out, 60)
	}
}

// TestTable_RendererOutputSanitized covers a Renderer returning hostile text.
func TestTable_RendererOutputSanitized(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	for name, v := range attacks {
		tb := &Table{
			Specs: []Column{{Key: "a", Title: "A", Renderer: func(json.RawMessage) string { return v }}},
			Rows:  attackRows(t, v), Width: 40, Height: 3,
		}
		out := tb.View()
		if strings.ContainsRune(out, 0x1b) {
			t.Errorf("%s: ESC from renderer: %q", name, out)
		}
		assertNoControlsExceptNL(t, name, out)
	}
}

// TestTable_WidthBoundedWithOddText ports R3's width probe: cells of wide,
// combining and hostile text never overflow Width, in legacy and spec mode.
func TestTable_WidthBoundedWithOddText(t *testing.T) {
	cases := map[string]string{
		"cjk": "李小龍小龍李小龍", "combining": "e\u0301e\u0301e\u0301e\u0301", "zwj": "👨‍👩‍👧👨‍👩‍👧👨‍👩‍👧",
		"flags": "🇯🇵🇺🇸🇩🇪🇫🇷🇯🇵", "tab": "a\tb\tc\td", "ansi": "\x1b[31mred\x1b[0mred\x1b[1mbold",
		"osc52": "x\x1b]52;c;QUJD\x07y", "nl": "a\nb", "c1": "a\u009bb", "long": strings.Repeat("abcdefghij", 20), "empty": "",
	}
	for name, v := range cases {
		rows := func() []json.RawMessage {
			var out []json.RawMessage
			for _, c := range []string{v, "plain", v} {
				b, _ := json.Marshal(map[string]string{"a": c, "b": c + "x", "c": "z"})
				out = append(out, b)
			}
			return out
		}
		for w := 1; w <= 40; w++ {
			for _, specs := range []bool{false, true} {
				tb := Table{Columns: []string{"a", "b", "c"}, Rows: rows(), Width: w, Height: 5, Cursor: 1}
				if specs {
					tb.Specs = []Column{{Key: "a", Title: "A", Sort: SortText}, {Key: "b", Title: "B"}, {Key: "c", Title: "C", Align: AlignRight}}
				}
				out := tb.View()
				for i, ln := range strings.Split(out, "\n") {
					if got := lipgloss.Width(ln); got > w {
						t.Fatalf("%s w=%d specs=%v line %d width %d: %q", name, w, specs, i, got, ln)
					}
				}
				if (w == 40 || w == 20) && strings.Count(out, "\n") > 5 {
					t.Errorf("%s w=%d: line break leaked into layout", name, w)
				}
			}
		}
	}
}

func assertNoControlsExceptNL(t *testing.T, name, s string) {
	t.Helper()
	assertNoControls(t, name, strings.ReplaceAll(s, "\n", ""))
}

// TestComponents_SanitizeCallerText feeds every attack string through each
// text-bearing component and expects no escape or control to reach the output.
func TestComponents_SanitizeCallerText(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	for name, v := range attacks {
		bind := key.NewBinding(key.WithKeys("x"), key.WithHelp(v+"k", v+"d"))
		outs := map[string]string{
			"header": Header{Profile: v, OrgName: v, OrgID: v, Region: v, Role: v, Breadcrumbs: []string{v, v}, Activity: v, Width: 80}.View(),
			"statusbar": StatusBar{Help: v + "  " + v, HelpKey: v, Flash: v, Breadcrumbs: []string{v}, Width: 80}.View() +
				StatusBar{Help: v, HelpKey: v, Width: 80}.View(),
			"helpmodal": func() string {
				h := &HelpModal{Width: 60, Height: 12, Groups: []HelpGroup{{Title: v, Bindings: []key.Binding{bind}}}}
				return h.View()
			}(),
			"statcard": StatCard{Label: v, Value: v, Width: 30, Selected: true}.View(),
			"errorpanel": ErrorPanel{Width: 60, Height: 12, Err: errors.New(v), Integration: v, Host: v, Region: v, Actions: []key.Binding{bind}}.View() +
				ErrorPanel{Width: 60, Height: 12, Err: errors.New(v), Plain: true, PlainText: v}.View(),
			"empty": Empty{Width: 60, Height: 8, Noun: v, Filter: v, Actions: []key.Binding{bind}}.View() +
				Empty{Width: 60, Height: 8, Plain: true, PlainText: v}.View(),
			"loading": Loading{Width: 60, Height: 8, Noun: v, Actions: []key.Binding{bind}}.View() +
				Loading{Width: 60, Height: 8, Plain: true, PlainText: v}.View(),
			"planview":  PlanView{Width: 60, Height: 12, Details: session.Details{Verb: v, Class: v, Org: v, Command: v, Targets: []string{v}, Diff: []string{v}}, Decision: v}.View(),
			"sparkline": Sparkline{Title: v, Data: []int{1, 2, 3}, Labels: []string{v, v, v}, Width: 30}.View(),
			"barchart":  BarChart{Title: v, Items: []BarItem{{Label: v, Value: 3}}, Width: 40}.View(),
			"progress":  ProgressRing{Title: v, Current: 1, Total: 2, Width: 40}.View(),
		}
		for comp, out := range outs {
			rest := sgr.ReplaceAllString(out, "")
			if strings.ContainsRune(rest, 0x1b) {
				t.Errorf("%s/%s: non-SGR escape survives: %q", comp, name, out)
			}
			assertNoControlsExceptNL(t, comp+"/"+name, rest)
		}
	}
}

func TestSortRows_Order(t *testing.T) {
	mk := func(vals ...string) []json.RawMessage {
		var rows []json.RawMessage
		for i, v := range vals {
			body := fmt.Sprintf(`{"id":"%d"`, i)
			if v != "" {
				body += `,"v":` + v
			}
			rows = append(rows, json.RawMessage(body+"}"))
		}
		return rows
	}
	ids := func(tb *Table) string {
		var sb strings.Builder
		for _, r := range tb.Rows {
			var m struct{ ID string }
			_ = json.Unmarshal(r, &m)
			sb.WriteString(m.ID)
		}
		return sb.String()
	}
	// 2 before 10; missing and null last in both directions; ties keep input order.
	tb := &Table{Specs: []Column{{Key: "v", Sort: SortNumber}}, Rows: mk("10", "", "2", "null", "2", "1")}
	tb.SortRows("v", false)
	if got := ids(tb); got != "524013" {
		t.Errorf("asc: got %s want 524013", got)
	}
	tb.SortRows("v", true)
	if got := ids(tb); got != "024513" {
		t.Errorf("desc: got %s want 024513", got)
	}
	tt := &Table{Specs: []Column{{Key: "v", Sort: SortText}}, Rows: mk(`"b"`, `"a"`, `"b"`, `"a"`)}
	tt.SortRows("v", false)
	if got := ids(tt); got != "1302" {
		t.Errorf("text: got %s want 1302", got)
	}
}
