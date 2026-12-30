// `tnt storage` 命令测试：报表文本、JSON、确认流程、分类删除与超限提示。
//
// 来源：extensions/cli/src/commands/storage.test.ts
package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeStorageFixture(t *testing.T, root, rel string, bytes int) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte(strings.Repeat("x", bytes)), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return full
}

func boolPointer(value bool) *bool { return &value }

func TestStorageCommandPrintsCategoriesTotalsCapsAndConfigPaths(t *testing.T) {
	root := t.TempDir()
	writeStorageFixture(t, root, "sessions/a/session.jsonl", 100)
	writeStorageFixture(t, root, "cache/x.bin", 50)
	writeStorageFixture(t, root, "settings.json", 2)
	var output []string
	write := func(text string) { output = append(output, text) }
	if _, err := StorageCommand(StorageOptions{Root: root, Env: map[string]string{}, Write: write}); err != nil {
		t.Fatalf("StorageCommand: %v", err)
	}
	text := strings.Join(output, "\n")
	for _, want := range []string{
		"TNT storage:",
		"Sessions",
		"Cache",
		"Total:",
		"Config files:",
		filepath.Join(root, "settings.json"),
		"Caps: index",
		"indexMaxBytes",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
}

func TestStorageCommandEmitsJSON(t *testing.T) {
	root := t.TempDir()
	writeStorageFixture(t, root, "logs/core.log", 10)
	var output []string
	write := func(text string) { output = append(output, text) }
	if _, err := StorageCommand(StorageOptions{Root: root, Env: map[string]string{}, Write: write, JSON: true}); err != nil {
		t.Fatalf("StorageCommand: %v", err)
	}
	var parsed struct {
		Root       string `json:"root"`
		Categories []struct {
			ID        string `json:"id"`
			SizeBytes int64  `json:"sizeBytes"`
		} `json:"categories"`
	}
	if err := json.Unmarshal([]byte(strings.Join(output, "\n")), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if parsed.Root != root {
		t.Fatalf("root = %q, want %q", parsed.Root, root)
	}
	found := false
	for _, category := range parsed.Categories {
		if category.ID == "logs" {
			found = true
			if category.SizeBytes != 10 {
				t.Fatalf("logs size = %d, want 10", category.SizeBytes)
			}
		}
	}
	if !found {
		t.Fatal("logs category missing")
	}
}

func TestStorageCommandRefusesCleanWithoutConfirmationWhenNotTTY(t *testing.T) {
	root := t.TempDir()
	file := writeStorageFixture(t, root, "cache/x.bin", 50)
	var output []string
	outcome, err := StorageCommand(StorageOptions{
		Root:  root,
		Env:   map[string]string{},
		Write: func(text string) { output = append(output, text) },
		Clean: "cache",
		IsTTY: boolPointer(false),
	})
	if err != nil {
		t.Fatalf("StorageCommand: %v", err)
	}
	if !outcome.NeedsConfirmation || outcome.Cleaned {
		t.Fatalf("outcome = %+v", outcome)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("file should still exist: %v", err)
	}
}

func TestStorageCommandDeletesSelectedCategoriesAfterConfirmation(t *testing.T) {
	root := t.TempDir()
	writeStorageFixture(t, root, "cache/x.bin", 50)
	writeStorageFixture(t, root, "logs/core.log", 10)
	session := writeStorageFixture(t, root, "sessions/a.jsonl", 30)
	var output []string
	outcome, err := StorageCommand(StorageOptions{
		Root:    root,
		Env:     map[string]string{},
		Write:   func(text string) { output = append(output, text) },
		Clean:   "cache,logs",
		IsTTY:   boolPointer(true),
		Confirm: func(string) (string, error) { return "y", nil },
	})
	if err != nil {
		t.Fatalf("StorageCommand: %v", err)
	}
	if !outcome.Cleaned {
		t.Fatal("expected cleaned outcome")
	}
	if _, err := os.Stat(filepath.Join(root, "cache")); !os.IsNotExist(err) {
		t.Fatalf("cache should be removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "logs")); !os.IsNotExist(err) {
		t.Fatalf("logs should be removed: %v", err)
	}
	if _, err := os.Stat(session); err != nil {
		t.Fatalf("session should remain: %v", err)
	}
}

func TestStorageCommandAbortsWhenConfirmationDeclined(t *testing.T) {
	root := t.TempDir()
	file := writeStorageFixture(t, root, "cache/x.bin", 50)
	var output []string
	outcome, err := StorageCommand(StorageOptions{
		Root:    root,
		Env:     map[string]string{},
		Write:   func(text string) { output = append(output, text) },
		Clean:   "cache",
		IsTTY:   boolPointer(true),
		Confirm: func(string) (string, error) { return "n", nil },
	})
	if err != nil {
		t.Fatalf("StorageCommand: %v", err)
	}
	if outcome.Cleaned {
		t.Fatal("should not clean")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("file should remain: %v", err)
	}
}

func TestStorageCommandAcceptsCleanAllAndRejectsUnknownOrProtected(t *testing.T) {
	root := t.TempDir()
	writeStorageFixture(t, root, "sessions/a.jsonl", 10)
	writeStorageFixture(t, root, "settings.json", 1)
	writeStorageFixture(t, root, "mystery.bin", 5)
	var output []string
	write := func(text string) { output = append(output, text) }
	_, _ = StorageCommand(StorageOptions{
		Root:  root,
		Env:   map[string]string{},
		Write: write,
		Clean: "all",
		Yes:   true,
	})
	if _, err := os.Stat(filepath.Join(root, "sessions")); !os.IsNotExist(err) {
		t.Fatalf("sessions should be removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("settings.json should be removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "mystery.bin")); err != nil {
		t.Fatalf("mystery.bin should remain: %v", err)
	}

	output = nil
	_, _ = StorageCommand(StorageOptions{
		Root:  root,
		Env:   map[string]string{},
		Write: write,
		Clean: "nonsense",
		Yes:   true,
	})
	if !strings.Contains(strings.Join(output, "\n"), "unknown storage category") {
		t.Fatalf("output = %v", output)
	}

	output = nil
	_, _ = StorageCommand(StorageOptions{
		Root:  root,
		Env:   map[string]string{},
		Write: write,
		Clean: "install",
		Yes:   true,
	})
	if !strings.Contains(strings.Join(output, "\n"), "cannot be deleted") {
		t.Fatalf("output = %v", output)
	}
}

func TestStorageCommandFormatsOverCapWarnings(t *testing.T) {
	root := t.TempDir()
	writeStorageFixture(t, root, "index/index.sqlite", 1000)
	var output []string
	_, err := StorageCommand(StorageOptions{
		Root:  root,
		Env:   map[string]string{"TNT_INDEX_MAX_BYTES": "100"},
		Write: func(text string) { output = append(output, text) },
	})
	if err != nil {
		t.Fatalf("StorageCommand: %v", err)
	}
	text := strings.Join(output, "\n")
	if !strings.Contains(text, "OVER CAP") || !strings.Contains(text, "Warnings:") {
		t.Fatalf("output = %s", text)
	}
}
