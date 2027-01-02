package util

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFileForTest(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestAppendRotatingFileRotatesAtCap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := AppendRotatingFile(path, []byte("next\n"), 10, 3, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readFileForTest(t, path); got != "next\n" {
		t.Fatalf("active file = %q, want next line only", got)
	}
	if got := readFileForTest(t, path+".1"); got != "0123456789" {
		t.Fatalf("rotated file = %q, want previous contents", got)
	}
}

func TestAppendRotatingFileKeepsOnlyMaxFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	for _, name := range []string{path + ".2", path + ".1", path} {
		if err := os.WriteFile(name, []byte("old-"+filepath.Base(name)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := AppendRotatingFile(path, []byte(strings.Repeat("x", 64)+"\n"), 16, 3, 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("files kept = %d, want 3", len(entries))
	}
	if got := readFileForTest(t, path+".2"); got != "old-events.jsonl.1\n" {
		t.Fatalf(".2 = %q, want previous .1", got)
	}
	if got := readFileForTest(t, path+".1"); got != "old-events.jsonl\n" {
		t.Fatalf(".1 = %q, want previous active file", got)
	}
}

func TestCoreLoggerCountsExistingLogSize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "core.log")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(logFileMaxBytes - 5); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	_ = file.Close()

	logger := &CoreLogger{filePath: path}
	logger.writeFileLocked("a line that will not fit\n")

	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("existing near-cap log was not rotated: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 64 {
		t.Fatalf("active log size = %d, want only the new line", info.Size())
	}
}

func TestSessionLogRotatesAtCap(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	dir := filepath.Join(home, "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tnt.log")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(10 * 1024 * 1024); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	_ = file.Close()

	logger := NewSessionLogger()
	logger.Info("after the cap")

	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("tnt.log was not rotated at the size cap: %v", err)
	}
	content := readFileForTest(t, path)
	if !strings.Contains(content, "after the cap") {
		t.Fatalf("active log = %q, want the new line", content)
	}
}
