package style

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestAdaptiveProfiles(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dark    bool
		profile termenv.Profile
	}{
		{"light", false, termenv.TrueColor}, {"dark", true, termenv.TrueColor},
		{"16", true, termenv.ANSI}, {"mono", true, termenv.Ascii},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			r := lipgloss.NewRenderer(&out)
			r.SetHasDarkBackground(tc.dark)
			r.SetColorProfile(tc.profile)
			s := r.NewStyle().Foreground(ColorText).Render("text")
			if tc.profile == termenv.Ascii && strings.Contains(s, "\x1b") {
				t.Fatal(s)
			}
			if tc.profile != termenv.Ascii && !strings.Contains(s, "\x1b") {
				t.Fatal(s)
			}
		})
	}
}

func TestNoHexOutsideStyle(t *testing.T) {
	hex := regexp.MustCompile(`(?i)#[0-9a-f]{3}([0-9a-f]{3})?\b`)
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if filepath.Base(path) == "style" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if hex.Match(data) {
			t.Errorf("raw hex in %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
