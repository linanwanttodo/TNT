package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendLegacyJSONLRotatesAtCap(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	path := dataPath("telemetry.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(legacyJSONLMaxBytes); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	_ = file.Close()

	if err := appendLegacyJSONL("telemetry.jsonl", []byte("{\"ok\":true}\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "telemetry.jsonl.1")); err != nil {
		t.Fatalf("telemetry.jsonl was not rotated: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(raw)) != `{"ok":true}` {
		t.Fatalf("active file = %q, want only the new line", string(raw))
	}
}
