// 超大工具结果落盘测试：内联预算、类别预算、摘录保留关键行、落盘失败退路与保留上限。
//
// 来源：extensions/cli/src/stream/toolResultStorage.test.ts
package stream_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func storageTestEnv(t *testing.T) string {
	t.Helper()
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("TNT_MAX_TOOL_RESULT_CHARS", "100")
	previous := corestream.CurrentSessionIDHook
	corestream.CurrentSessionIDHook = func() string { return "test-session" }
	t.Cleanup(func() { corestream.CurrentSessionIDHook = previous })
	return globalDir
}

func storageResultsDir(globalDir string) string {
	return filepath.Join(globalDir, "sessions", "test-session", "tool-results")
}

func storageIntPtr(value int) *int { return &value }

func TestSpillOversizedToolResult(t *testing.T) {
	t.Run("scales the inline cap with the context window", func(t *testing.T) {
		storageTestEnv(t)
		t.Setenv("TNT_MAX_TOOL_RESULT_CHARS", "")
		if got := corestream.MaxInlineToolResultChars(storageIntPtr(200_000)); got != 25_000 {
			t.Fatalf("maxInline(200k) = %d, want 25000", got)
		}
		if got := corestream.MaxInlineToolResultChars(storageIntPtr(8_192)); got != 2_000 {
			t.Fatalf("maxInline(8192) = %d, want 2000", got)
		}
		if got := corestream.MaxInlineToolResultChars(storageIntPtr(1_000_000)); got != 100_000 {
			t.Fatalf("maxInline(1M) = %d, want 100000", got)
		}
		if got := corestream.MaxInlineToolResultChars(nil); got != 25_000 {
			t.Fatalf("maxInline(nil) = %d, want 25000", got)
		}

		content := strings.Repeat("a", 10_000)
		fits := corestream.SpillOversizedToolResult(corestream.SpillOversizedToolResultOptions{
			ToolName: "Read", CallID: "call_window_fit", Content: content, ContextWindow: storageIntPtr(200_000),
		})
		if fits != content {
			t.Fatalf("fit spill returned shortened output")
		}
		spilled := corestream.SpillOversizedToolResult(corestream.SpillOversizedToolResultOptions{
			ToolName: "Read", CallID: "call_window_spill", Content: content, ContextWindow: storageIntPtr(8_192),
		})
		if len(spilled) >= len(content) {
			t.Fatalf("spilled length = %d, want < %d", len(spilled), len(content))
		}
		if !strings.Contains(spilled, "saved to") {
			t.Fatalf("spilled = %q, want saved-to hint", spilled)
		}

		t.Setenv("TNT_MAX_TOOL_RESULT_CHARS", "30000")
		if got := corestream.MaxInlineToolResultChars(storageIntPtr(8_192)); got != 30_000 {
			t.Fatalf("maxInline(8192) with override = %d, want 30000", got)
		}
	})

	t.Run("bounds a result by its class share of the window", func(t *testing.T) {
		storageTestEnv(t)
		t.Setenv("TNT_MAX_TOOL_RESULT_CHARS", "")
		t.Setenv("RESULT_BUDGET_SEARCH", "0.02")
		if got := corestream.InlineLimitForTool("Search", storageIntPtr(100_000)); got > 2_000 {
			t.Fatalf("inlineLimit(Search) = %d, want <= 2000", got)
		}
		if got := corestream.InlineLimitForTool("Read", storageIntPtr(100_000)); got != 12_500 {
			t.Fatalf("inlineLimit(Read) = %d, want 12500", got)
		}
		content := strings.Repeat("a", 5_000)
		spilled := corestream.SpillOversizedToolResult(corestream.SpillOversizedToolResultOptions{
			ToolName: "Search", CallID: "call_budget", Content: content, ContextWindow: storageIntPtr(100_000),
		})
		if len(spilled) >= len(content) {
			t.Fatalf("spilled length = %d, want < %d", len(spilled), len(content))
		}
	})

	t.Run("keeps an explicit small cap tighter than the class budget", func(t *testing.T) {
		storageTestEnv(t)
		t.Setenv("TNT_MAX_TOOL_RESULT_CHARS", "1000")
		if got := corestream.InlineLimitForTool("Read", storageIntPtr(100_000)); got != 1_000 {
			t.Fatalf("inlineLimit(Read) = %d, want 1000", got)
		}
	})

	t.Run("hands a result within the limit straight through", func(t *testing.T) {
		globalDir := storageTestEnv(t)
		content := strings.Repeat("a", 50)
		result := corestream.SpillOversizedToolResult(corestream.SpillOversizedToolResultOptions{
			ToolName: "Read", CallID: "call_small", Content: content,
		})
		if result != content {
			t.Fatalf("result = %q, want %q", result, content)
		}
		if _, err := os.Stat(storageResultsDir(globalDir)); err == nil {
			t.Fatal("results dir exists after an inline result")
		}
	})

	t.Run("stores the whole result and hands back the head plus its path", func(t *testing.T) {
		globalDir := storageTestEnv(t)
		content := "head marker\n" + strings.Repeat("x", 5_000)
		result := corestream.SpillOversizedToolResult(corestream.SpillOversizedToolResultOptions{
			ToolName: "Bash", CallID: "call_big", Content: content,
		})
		stored := filepath.Join(storageResultsDir(globalDir), "result-call_big.txt")
		if len(result) >= len(content) {
			t.Fatalf("result length = %d, want < %d", len(result), len(content))
		}
		if !strings.Contains(result, "head marker") || !strings.Contains(result, stored) {
			t.Fatalf("result = %q, want head and path %q", result, stored)
		}
		raw, err := os.ReadFile(stored)
		if err != nil {
			t.Fatalf("read stored: %v", err)
		}
		if string(raw) != content {
			t.Fatalf("stored content differs")
		}
	})

	t.Run("keeps key error lines from the middle in the inline excerpt", func(t *testing.T) {
		storageTestEnv(t)
		t.Setenv("TNT_MAX_TOOL_RESULT_CHARS", "1000")
		filler := strings.Repeat("ok case with padding text\n", 300)
		content := "$ run tests\n" + filler + "Error: expected 401 but received 500\n" + filler + "Tests: 1 failed"
		result := corestream.SpillOversizedToolResult(corestream.SpillOversizedToolResultOptions{
			ToolName: "Bash", CallID: "call_error", Content: content,
		})
		for _, want := range []string{"Error: expected 401 but received 500", "Tests: 1 failed", "call_error.txt"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result = %q, want %q", result, want)
			}
		}
		if !regexp.MustCompile(`omitted \d+ chars`).MatchString(result) {
			t.Fatalf("result = %q, want omitted count", result)
		}
	})

	t.Run("keeps a path-shaped call id inside the session directory", func(t *testing.T) {
		globalDir := storageTestEnv(t)
		content := strings.Repeat("y", 500)
		corestream.SpillOversizedToolResult(corestream.SpillOversizedToolResultOptions{
			ToolName: "Bash", CallID: "../../../../escape", Content: content,
		})
		files, err := os.ReadDir(storageResultsDir(globalDir))
		if err != nil {
			t.Fatalf("read results dir: %v", err)
		}
		if len(files) != 1 {
			t.Fatalf("files = %d, want 1", len(files))
		}
		if _, err := os.Stat(filepath.Join(globalDir, "escape.txt")); err == nil {
			t.Fatal("escape.txt exists outside the session directory")
		}
	})

	t.Run("still shortens the result when it cannot be stored", func(t *testing.T) {
		globalDir := storageTestEnv(t)
		blocker := filepath.Join(globalDir, "blocker")
		if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(blocker, "sub"))
		content := strings.Repeat("z", 500)
		result := corestream.SpillOversizedToolResult(corestream.SpillOversizedToolResultOptions{
			ToolName: "Bash", CallID: "call_unstored", Content: content,
		})
		if len(result) >= len(content) {
			t.Fatalf("result length = %d, want < %d", len(result), len(content))
		}
		if !strings.Contains(result, "could not be saved") {
			t.Fatalf("result = %q, want could-not-be-saved hint", result)
		}
	})

	t.Run("prunes to the newest stored results", func(t *testing.T) {
		globalDir := storageTestEnv(t)
		dir := storageResultsDir(globalDir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		base := time.Unix(1_700_000_000, 0)
		for i := 0; i < 55; i++ {
			file := filepath.Join(dir, "result-old_"+storageItoa(i)+".txt")
			if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			when := base.Add(time.Duration(i) * time.Second)
			if err := os.Chtimes(file, when, when); err != nil {
				t.Fatal(err)
			}
		}
		corestream.SpillOversizedToolResult(corestream.SpillOversizedToolResultOptions{
			ToolName: "Bash", CallID: "call_newest", Content: strings.Repeat("w", 500),
		})
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, entry := range entries {
			names[entry.Name()] = true
		}
		if !names["result-call_newest.txt"] {
			t.Fatalf("newest result was pruned: %v", names)
		}
		if len(entries) != 50 {
			t.Fatalf("remaining files = %d, want 50", len(entries))
		}
		if names["result-old_0.txt"] {
			t.Fatal("oldest result was not pruned")
		}
		if !names["result-old_49.txt"] {
			t.Fatal("result-old_49.txt was pruned")
		}
	})

	t.Run("pruning never deletes files it did not store, however old", func(t *testing.T) {
		globalDir := storageTestEnv(t)
		dir := storageResultsDir(globalDir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		foreign := []string{"image.png", "notes.txt", "legacy_call.txt"}
		old := time.Unix(1_600_000_000, 0)
		for _, name := range foreign {
			file := filepath.Join(dir, name)
			if err := os.WriteFile(file, []byte("keep me"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(file, old, old); err != nil {
				t.Fatal(err)
			}
		}
		base := time.Unix(1_700_000_000, 0)
		for i := 0; i < 55; i++ {
			file := filepath.Join(dir, "result-old_"+storageItoa(i)+".txt")
			if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			when := base.Add(time.Duration(i) * time.Second)
			if err := os.Chtimes(file, when, when); err != nil {
				t.Fatal(err)
			}
		}
		corestream.SpillOversizedToolResult(corestream.SpillOversizedToolResultOptions{
			ToolName: "Bash", CallID: "call_newest", Content: strings.Repeat("w", 500),
		})
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, entry := range entries {
			names[entry.Name()] = true
		}
		for _, name := range foreign {
			if !names[name] {
				t.Fatalf("foreign file %q was deleted", name)
			}
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil || string(data) != "keep me" {
				t.Fatalf("foreign file %q changed: %v %q", name, err, data)
			}
		}
		if len(entries) != 50+len(foreign) {
			t.Fatalf("remaining files = %d, want %d", len(entries), 50+len(foreign))
		}
	})
}

func storageItoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}
