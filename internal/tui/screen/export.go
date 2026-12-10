package screen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/TheJumpCloud/jc-cli/internal/output"
	"github.com/TheJumpCloud/jc-cli/internal/text"
)

// exportListToClipboard renders rows as JSON and copies to clipboard.
func exportListToClipboard(rows []json.RawMessage, fields []string) (string, error) {
	var buf bytes.Buffer
	opts := output.Options{
		Format:        output.FormatJSON,
		DefaultFields: fields,
		All:           true,
		IsPiped:       true,
	}
	if err := output.WriteList(&buf, rows, opts); err != nil {
		return "", fmt.Errorf("format error: %w", err)
	}
	return clipboardFlash(buf.String(), fmt.Sprintf("Copied %s as JSON", text.Count(len(rows), "item")))
}

// clipboardFlash copies data and returns the honest flash text: copied only
// for a native success, the OSC52 notice for a terminal attempt, else an error.
func clipboardFlash(data, copied string) (string, error) {
	r := CopyToClipboard(data)
	if r.Outcome == ClipboardFailed {
		return "", errors.New(r.Flash("").Text)
	}
	return r.Flash(copied).Text, nil
}

// exportListToFile writes rows to a file in the given format.
func exportListToFile(rows []json.RawMessage, fields []string, format output.Format, resourceKey, ext string) (string, error) {
	path, err := exportFilePath(resourceKey, ext)
	if err != nil {
		return "", err
	}

	opts := output.Options{
		Format:        format,
		DefaultFields: fields,
		All:           true,
		IsPiped:       true,
	}

	var buf bytes.Buffer
	if err := output.WriteList(&buf, rows, opts); err != nil {
		return "", fmt.Errorf("format error: %w", err)
	}

	if err := writeFileAtomic(path, buf.Bytes()); err != nil {
		return "", err
	}

	return fmt.Sprintf("Exported %s to %s", text.Count(len(rows), "item"), path), nil
}

// exportListToFileAt is a testable variant that writes to a specific path.
func exportListToFileAt(rows []json.RawMessage, fields []string, format output.Format, path string) (string, error) {
	opts := output.Options{
		Format:        format,
		DefaultFields: fields,
		All:           true,
		IsPiped:       true,
	}

	var buf bytes.Buffer
	if err := output.WriteList(&buf, rows, opts); err != nil {
		return "", fmt.Errorf("format error: %w", err)
	}

	if err := writeFileAtomic(path, buf.Bytes()); err != nil {
		return "", err
	}

	return fmt.Sprintf("Exported %s to %s", text.Count(len(rows), "item"), path), nil
}

// exportSingleToClipboard renders a single object as JSON and copies to clipboard.
func exportSingleToClipboard(data json.RawMessage) (string, error) {
	var buf bytes.Buffer
	opts := output.Options{
		Format:  output.FormatJSON,
		All:     true,
		IsPiped: true,
	}
	if err := output.WriteSingle(&buf, data, opts); err != nil {
		return "", fmt.Errorf("format error: %w", err)
	}
	return clipboardFlash(buf.String(), "Copied resource as JSON")
}

// exportSingleToFile writes a single object as JSON to a file.
func exportSingleToFile(data json.RawMessage, resourceKey, ext string) (string, error) {
	path, err := exportFilePath(resourceKey, ext)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	opts := output.Options{
		Format:  output.FormatJSON,
		All:     true,
		IsPiped: true,
	}
	if err := output.WriteSingle(&buf, data, opts); err != nil {
		return "", fmt.Errorf("format error: %w", err)
	}

	if err := writeFileAtomic(path, buf.Bytes()); err != nil {
		return "", err
	}

	return fmt.Sprintf("Exported to %s", path), nil
}

// exportSingleToFileAt is a testable variant that writes to a specific path.
func exportSingleToFileAt(data json.RawMessage, path string) (string, error) {
	var buf bytes.Buffer
	opts := output.Options{
		Format:  output.FormatJSON,
		All:     true,
		IsPiped: true,
	}
	if err := output.WriteSingle(&buf, data, opts); err != nil {
		return "", fmt.Errorf("format error: %w", err)
	}

	if err := writeFileAtomic(path, buf.Bytes()); err != nil {
		return "", err
	}

	return fmt.Sprintf("Exported to %s", path), nil
}

// Seams for the export location; tests replace them.
var (
	userHomeDir = os.UserHomeDir
	getwd       = os.Getwd
)

// exportDir is an existing ~/Downloads, else the absolute working directory.
func exportDir() (string, error) {
	if home, err := userHomeDir(); err == nil {
		d := filepath.Join(home, "Downloads")
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			return d, nil
		}
	}
	wd, err := getwd()
	if err != nil {
		return "", fmt.Errorf("find export directory: %w", err)
	}
	return filepath.Abs(wd)
}

// exportFilePath builds an absolute path like {dir}/jc-{key}-{timestamp}.{ext}.
func exportFilePath(resourceKey, ext string) (string, error) {
	dir, err := exportDir()
	if err != nil {
		return "", err
	}
	key := strings.Map(func(r rune) rune {
		if r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_') {
			return r
		}
		return '_'
	}, resourceKey)
	ts := time.Now().Format("20060102-150405")
	return filepath.Join(dir, fmt.Sprintf("jc-%s-%s.%s", key, ts, ext)), nil
}

// writeFileAtomic writes data to path using a temp file + rename for safety.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".jc-export-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	tmpName := tmp.Name()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("close: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("rename: %w", err)
	}
	return nil
}
