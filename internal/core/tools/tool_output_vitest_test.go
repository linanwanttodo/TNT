// 工具输出辅助测试：错误格式、落盘、清理保护窗口、外来文件保护、权限与内联上限。
// 来源：core/tools/toolOutput.vitest.ts
package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/indexing"
)

func TestFormatToolErrorNamesWhatWhyAndNextStep(t *testing.T) {
	got := FormatToolError(FormatToolErrorOptions{
		What:     "the thing failed",
		Why:      "because of this",
		NextStep: "do that instead",
	})
	want := "Error: the thing failed\nWhy: because of this\nNext step: do that instead"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFormatToolErrorOmitsMissingParts(t *testing.T) {
	if got := FormatToolError(FormatToolErrorOptions{What: "only this"}); got != "Error: only this" {
		t.Fatalf("got %q", got)
	}
}

func TestSpillToolOutputWritesUnderGlobalDirToolOutputFolder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", dir)
	t.Cleanup(func() { _ = indexing.SqliteDb.Close() })

	spillPath := SpillToolOutput("Bash", "full output here")
	if spillPath == nil {
		t.Fatal("spillPath = nil")
	}
	wantDir := filepath.Join(dir, "cache", "tool-output")
	if !strings.Contains(*spillPath, wantDir) {
		t.Fatalf("spillPath = %q, want under %q", *spillPath, wantDir)
	}
	got, err := os.ReadFile(*spillPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "full output here" {
		t.Fatalf("content = %q", got)
	}
}

func TestSpillToolOutputPrunesOldSpillsPastCapButNeverFreshlyReferenced(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", dir)
	spillDir := filepath.Join(dir, "cache", "tool-output")

	paths := make([]string, 0, 55)
	for i := 0; i < 55; i++ {
		path := SpillToolOutput("Bash", "output "+itoa(i))
		if path == nil {
			t.Fatalf("spill %d returned nil", i)
		}
		paths = append(paths, *path)
	}
	entries, err := os.ReadDir(spillDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 55 {
		t.Fatalf("spill count = %d, want 55", len(entries))
	}
	for _, file := range paths {
		if _, statErr := os.Stat(file); statErr != nil {
			t.Fatalf("missing spill %s: %v", file, statErr)
		}
	}

	old := time.Now().Add(-2 * time.Hour)
	entries, _ = os.ReadDir(spillDir)
	for _, entry := range entries {
		_ = os.Chtimes(filepath.Join(spillDir, entry.Name()), old, old)
	}
	fresh := SpillToolOutput("Bash", "fresh output")
	if fresh == nil {
		t.Fatal("fresh spill = nil")
	}
	if _, statErr := os.Stat(*fresh); statErr != nil {
		t.Fatalf("fresh spill missing: %v", statErr)
	}
	remaining, _ := os.ReadDir(spillDir)
	if len(remaining) > 50 {
		t.Fatalf("remaining = %d, want <= 50", len(remaining))
	}
}

func TestSpillToolOutputPruningNeverDeletesForeignFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", dir)
	spillDir := filepath.Join(dir, "cache", "tool-output")
	if err := os.MkdirAll(spillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := []string{
		filepath.Join(spillDir, "notes.txt"),
		filepath.Join(spillDir, "Bash-output.txt"),
		filepath.Join(spillDir, "keep-forever.log"),
	}
	for _, file := range foreign {
		if err := os.WriteFile(file, []byte("not a spill"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	subdir := filepath.Join(spillDir, "archive")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subdir, "old.txt"), []byte("nested"), 0o644); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 55; i++ {
		if path := SpillToolOutput("Bash", "output "+itoa(i)); path == nil {
			t.Fatalf("spill %d nil", i)
		}
	}
	old := time.Now().Add(-2 * time.Hour)
	entries, _ := os.ReadDir(spillDir)
	for _, entry := range entries {
		_ = os.Chtimes(filepath.Join(spillDir, entry.Name()), old, old)
	}
	fresh := SpillToolOutput("Bash", "fresh output")
	if fresh == nil {
		t.Fatal("fresh spill = nil")
	}

	for _, file := range foreign {
		got, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("foreign file %s missing: %v", file, err)
		}
		if string(got) != "not a spill" {
			t.Fatalf("foreign file %s = %q", file, got)
		}
	}
	nested, err := os.ReadFile(filepath.Join(subdir, "old.txt"))
	if err != nil || string(nested) != "nested" {
		t.Fatalf("nested file = %q, %v", nested, err)
	}
	if _, err := os.Stat(*fresh); err != nil {
		t.Fatalf("fresh missing: %v", err)
	}
	remaining, _ := os.ReadDir(spillDir)
	if len(remaining) != 50+len(foreign)+1 {
		t.Fatalf("remaining = %d, want %d", len(remaining), 50+len(foreign)+1)
	}
}

func TestSpillToolOutputWritesOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		return
	}
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", dir)
	spillPath := SpillToolOutput("Bash", "secret-ish output")
	if spillPath == nil {
		t.Fatal("spillPath = nil")
	}
	info, err := os.Stat(*spillPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o777 != 0o600 {
		t.Fatalf("file mode = %o, want 600", info.Mode().Perm())
	}
	dirInfo, err := os.Stat(filepath.Dir(*spillPath))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm()&0o777 != 0o700 {
		t.Fatalf("dir mode = %o, want 700", dirInfo.Mode().Perm())
	}
}

func TestSpillNoteNamesOmissionAndFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", dir)
	note := SpillNote(SpillNoteOptions{
		ToolName:           "Search",
		FullContent:        strings.Repeat("x", 100),
		OmittedDescription: "90 of 100 characters were omitted",
	})
	if !strings.Contains(note, "[Output truncated: 90 of 100") {
		t.Fatalf("note missing omission: %q", note)
	}
	if !strings.Contains(note, "saved to") {
		t.Fatalf("note missing saved to: %q", note)
	}
	if !strings.Contains(note, filepath.Join(dir, "cache", "tool-output")) {
		t.Fatalf("note missing path: %q", note)
	}
}

func TestInlineToolResultMaxCharsDefaults(t *testing.T) {
	t.Setenv("TNT_MAX_TOOL_RESULT_CHARS", "")
	if got := InlineToolResultMaxChars(); got != 25000 {
		t.Fatalf("got %d, want 25000", got)
	}
}

func TestInlineToolResultMaxCharsFollowsEnv(t *testing.T) {
	t.Setenv("TNT_MAX_TOOL_RESULT_CHARS", "4000")
	if got := InlineToolResultMaxChars(); got != 4000 {
		t.Fatalf("got %d, want 4000", got)
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var digits []byte
	for v > 0 {
		digits = append([]byte{byte('0' + v%10)}, digits...)
		v /= 10
	}
	return string(digits)
}
