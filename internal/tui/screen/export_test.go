package screen

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/output"
)

func TestExportListToClipboard(t *testing.T) {
	var clipped string
	origClip := clipboardWriteFunc
	clipboardWriteFunc = func(s string) error { clipped = s; return nil }
	defer func() { clipboardWriteFunc = origClip }()

	rows := []json.RawMessage{
		json.RawMessage(`{"_id":"aaa111bbb222ccc333ddd444","username":"alice"}`),
		json.RawMessage(`{"_id":"eee555fff666aaa777bbb888","username":"bob"}`),
	}
	fields := []string{"_id", "username"}

	flash, err := exportListToClipboard(rows, fields)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(flash, "2 items") {
		t.Errorf("flash = %q, want to contain '2 items'", flash)
	}
	if !strings.Contains(clipped, "alice") {
		t.Errorf("clipboard should contain 'alice', got %q", clipped)
	}
	if !strings.Contains(clipped, "bob") {
		t.Errorf("clipboard should contain 'bob', got %q", clipped)
	}
}

func TestExportListToFile_JSON(t *testing.T) {
	dir := t.TempDir()

	rows := []json.RawMessage{
		json.RawMessage(`{"_id":"aaa111bbb222ccc333ddd444","username":"alice"}`),
	}
	fields := []string{"_id", "username"}

	path := filepath.Join(dir, "test-export.json")
	// Write directly using the helper's internals to test in a temp dir.
	flash, err := exportListToFileAt(rows, fields, output.FormatJSON, path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(flash, "1 item ") {
		t.Errorf("flash = %q, want to contain '1 item'", flash)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if !strings.Contains(string(data), "alice") {
		t.Errorf("file should contain 'alice', got %q", string(data))
	}
}

func TestExportListToFile_CSV(t *testing.T) {
	dir := t.TempDir()

	rows := []json.RawMessage{
		json.RawMessage(`{"_id":"aaa111bbb222ccc333ddd444","username":"alice"}`),
		json.RawMessage(`{"_id":"eee555fff666aaa777bbb888","username":"bob"}`),
	}
	fields := []string{"_id", "username"}

	path := filepath.Join(dir, "test-export.csv")
	flash, err := exportListToFileAt(rows, fields, output.FormatCSV, path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(flash, "2 items") {
		t.Errorf("flash = %q, want to contain '2 items'", flash)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "_id") {
		t.Errorf("CSV should contain header '_id', got %q", content)
	}
	if !strings.Contains(content, "alice") {
		t.Errorf("CSV should contain 'alice', got %q", content)
	}
}

func TestExportSingleToClipboard(t *testing.T) {
	var clipped string
	origClip := clipboardWriteFunc
	clipboardWriteFunc = func(s string) error { clipped = s; return nil }
	defer func() { clipboardWriteFunc = origClip }()

	data := json.RawMessage(`{"_id":"aaa111bbb222ccc333ddd444","username":"alice","email":"alice@example.com"}`)

	flash, err := exportSingleToClipboard(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(flash, "JSON") {
		t.Errorf("flash = %q, want to contain 'JSON'", flash)
	}
	if !strings.Contains(clipped, "alice") {
		t.Errorf("clipboard should contain 'alice', got %q", clipped)
	}
}

func TestExportSingleToFile(t *testing.T) {
	dir := t.TempDir()

	data := json.RawMessage(`{"_id":"aaa111bbb222ccc333ddd444","username":"alice"}`)

	path := filepath.Join(dir, "test-single.json")
	flash, err := exportSingleToFileAt(data, path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(flash, path) {
		t.Errorf("flash = %q, want to contain path %q", flash, path)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if !strings.Contains(string(content), "alice") {
		t.Errorf("file should contain 'alice', got %q", string(content))
	}
}

func setHome(t *testing.T, home string) {
	t.Helper()
	old := userHomeDir
	userHomeDir = func() (string, error) { return home, nil }
	t.Cleanup(func() { userHomeDir = old })
}

func TestExportFilePath(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	if err := os.Mkdir(filepath.Join(home, "Downloads"), 0o755); err != nil {
		t.Fatal(err)
	}
	path, err := exportFilePath("users", "json")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != filepath.Join(home, "Downloads") || !strings.Contains(path, "jc-users-") || !strings.HasSuffix(path, ".json") {
		t.Errorf("path = %q", path)
	}
}

func TestExportFilePathFallsBackToAbsoluteCwd(t *testing.T) {
	home, wd := t.TempDir(), t.TempDir()
	setHome(t, home) // no Downloads here, and none is created
	oldWd := getwd
	getwd = func() (string, error) { return wd, nil }
	t.Cleanup(func() { getwd = oldWd })
	path, err := exportFilePath("../we ird", "csv")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != wd || !filepath.IsAbs(path) || strings.ContainsAny(filepath.Base(path), " /") {
		t.Errorf("path = %q", path)
	}
	if _, err := os.Stat(filepath.Join(home, "Downloads")); err == nil {
		t.Error("Downloads must not be created")
	}
}

func TestExportFilePathCwdError(t *testing.T) {
	setHome(t, t.TempDir())
	oldWd := getwd
	getwd = func() (string, error) { return "", errors.New("gone") }
	t.Cleanup(func() { getwd = oldWd })
	if _, err := exportFilePath("users", "json"); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Errorf("err = %v", err)
	}
}

func TestExportWriteFileAtomicPrivateAndClean(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	if err := writeFileAtomic(path, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("stat %v mode %v", err, fi)
	}
	// A directory at the target makes rename fail: error reported, no temp left.
	bad := filepath.Join(dir, "d")
	if err := os.MkdirAll(filepath.Join(bad, "keep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(bad, []byte("x")); err == nil {
		t.Error("expected rename error")
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".jc-export-*"))
	if len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestExportListToFileReportsFullPath(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	if err := os.Mkdir(filepath.Join(home, "Downloads"), 0o755); err != nil {
		t.Fatal(err)
	}
	msg, err := exportListToFile([]json.RawMessage{json.RawMessage(`{"id":"1"}`)}, []string{"id"}, output.FormatJSON, "users", "json")
	if err != nil || !strings.Contains(msg, filepath.Join(home, "Downloads")) {
		t.Errorf("msg %q err %v", msg, err)
	}
}
