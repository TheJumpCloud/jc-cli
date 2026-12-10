package style

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// The inventory itself is the allowlist, so each newly introduced rune must
// be documented before this test passes.
func TestGlyphInventory(t *testing.T) {
	f, err := os.Open("GLYPHS.md")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	allowed := map[rune]bool{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		cols := strings.Split(s.Text(), "|")
		if len(cols) < 5 {
			continue
		}
		glyph, code := strings.TrimSpace(cols[1]), strings.TrimSpace(cols[2])
		if utf8.RuneCountInString(glyph) != 1 {
			continue
		}
		r, _ := utf8.DecodeRuneInString(glyph)
		if code != fmt.Sprintf("U+%04X", r) {
			continue
		}
		allowed[r] = true
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, r := range string(data) {
			if r > 127 && !allowed[r] {
				t.Errorf("%s: undocumented rune %q (U+%04X)", path, r, r)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
