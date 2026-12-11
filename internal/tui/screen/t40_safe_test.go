package screen

import (
	"strings"
	"testing"
)

func TestSafeStripsControls(t *testing.T) {
	got := safe("x\x1b]52;c;QUJD\x07y\u202e\x9b2J")
	if strings.ContainsAny(got, "\x1b\x07\u202e\u009b") {
		t.Fatalf("control survived: %q", got)
	}
	if !strings.Contains(got, "x") || !strings.Contains(got, "y") {
		t.Fatalf("text lost: %q", got)
	}
}
