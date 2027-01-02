package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/codemode"
)

func TestCodeModeMetricsRotateAtCap(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	dir := filepath.Join(home, "code-mode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "metrics.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(codeModeMetricsMaxBytes); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	_ = file.Close()

	recordCodeModeMetrics(codemode.CodeModeResult{Metrics: codemode.CodeModeMetrics{Calls: 3, Success: true}})

	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("metrics.jsonl was not rotated: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("active metrics file has %d lines, want 1", len(lines))
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
		t.Fatalf("metrics line is not JSON: %v", err)
	}
	if record["calls"] != float64(3) {
		t.Fatalf("calls = %v, want 3", record["calls"])
	}
}
