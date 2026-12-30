// 会话记忆整合的单元测试（翻译自 extensions/cli/src/memory/sessionConsolidation.test.ts）。
package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	corememory "github.com/linanwanttodo/TNT/internal/core/memory"
)

func setupConsolidationDirs(t *testing.T) (root, home, cwd string) {
	t.Helper()
	root = t.TempDir()
	home = filepath.Join(root, "home")
	cwd = filepath.Join(root, "project")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	return root, home, cwd
}

func historyItem(role string, content any, userText string, hidden bool) core.ChatHistoryItem {
	item := core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: role, Content: content},
		ContextItems: []core.ContextItemWithID{},
	}
	item.UserText = userText
	item.Hidden = hidden
	return item
}

func TestSessionMessagesForConsolidation(t *testing.T) {
	t.Run("keeps visible conversation and what user typed", func(t *testing.T) {
		messages := SessionMessagesFromHistory([]core.ChatHistoryItem{
			historyItem("user", "hook notes\nremember that CI uses forks", "remember that CI uses forks", false),
			historyItem("user", "hidden", "", true),
			historyItem("assistant", "Sure, I will remember that.", "", false),
			historyItem("assistant", []any{
				map[string]any{"type": "text", "text": "part one"},
				map[string]any{"type": "text", "text": "part two"},
			}, "", false),
		})
		expected := []corememory.SessionMessage{
			{Role: "user", Text: "remember that CI uses forks"},
			{Role: "assistant", Text: "Sure, I will remember that."},
			{Role: "assistant", Text: "part one\npart two"},
		}
		if len(messages) != len(expected) {
			t.Fatalf("expected %d messages, got %d: %+v", len(expected), len(messages), messages)
		}
		for index := range expected {
			if messages[index] != expected[index] {
				t.Fatalf("message %d mismatch: %+v != %+v", index, messages[index], expected[index])
			}
		}
	})
}

func TestConsolidatingSession(t *testing.T) {
	t.Run("writes explicitly remembered fact with source session", func(t *testing.T) {
		_, home, cwd := setupConsolidationDirs(t)
		now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
		summary, err := ConsolidateSession(ConsolidationDeps{
			Cwd:       cwd,
			Home:      home,
			SessionID: "s-1",
			Trigger:   "background",
			Now:       now,
			Messages: []corememory.SessionMessage{
				{Role: "user", Text: "Please remember that integration tests need the forks pool."},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if summary.Added != 1 || summary.ModelUsed {
			t.Fatalf("unexpected summary: %+v", summary)
		}
		scanned := corememory.ScanMemoryDirs(
			[]corememory.MemoryLocation{{Dir: corememory.ProjectMemoryDir(cwd), Scope: corememory.MemoryScopeProject}},
			corememory.ScanOptions{Today: "2026-12-24"},
		)
		if len(scanned.Headers) != 1 {
			t.Fatalf("expected one header, got %d", len(scanned.Headers))
		}
		if scanned.Headers[0].Source != "session:s-1" {
			t.Fatalf("unexpected source: %q", scanned.Headers[0].Source)
		}

		second, err := ConsolidateSession(ConsolidationDeps{
			Cwd:       cwd,
			Home:      home,
			SessionID: "s-1",
			Trigger:   "background",
			Now:       now.Add(time.Minute),
			Messages: []corememory.SessionMessage{
				{Role: "user", Text: "Please remember that integration tests need the forks pool."},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if second.Added != 0 || second.Skipped != 1 {
			t.Fatalf("expected duplicate skipped, got %+v", second)
		}
	})

	t.Run("routes personal preference to global store", func(t *testing.T) {
		_, home, cwd := setupConsolidationDirs(t)
		if _, err := ConsolidateSession(ConsolidationDeps{
			Cwd:     cwd,
			Home:    home,
			Trigger: "manual",
			Messages: []corememory.SessionMessage{
				{Role: "user", Text: "Remember that I prefer tabs over spaces."},
			},
		}); err != nil {
			t.Fatal(err)
		}
		global := corememory.ScanMemoryDirs(
			[]corememory.MemoryLocation{{Dir: corememory.GlobalMemoryDir(home), Scope: corememory.MemoryScopeGlobal}},
			corememory.ScanOptions{Today: "2026-12-24"},
		)
		project := corememory.ScanMemoryDirs(
			[]corememory.MemoryLocation{{Dir: corememory.ProjectMemoryDir(cwd), Scope: corememory.MemoryScopeProject}},
			corememory.ScanOptions{Today: "2026-12-24"},
		)
		if len(global.Headers) != 1 {
			t.Fatalf("expected one global header, got %d", len(global.Headers))
		}
		if len(project.Headers) != 0 {
			t.Fatalf("expected no project headers, got %d", len(project.Headers))
		}
	})

	t.Run("uses small-model pass when port given and records call", func(t *testing.T) {
		_, home, cwd := setupConsolidationDirs(t)
		seen := []string{}
		now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
		summary, err := ConsolidateSession(ConsolidationDeps{
			Cwd:       cwd,
			Home:      home,
			SessionID: "s-2",
			Trigger:   "manual",
			Now:       now,
			Messages: []corememory.SessionMessage{
				{Role: "user", Text: "The CI runner keeps running out of memory with the default pool."},
			},
			Distill: func(request DistillRequest) (string, error) {
				seen = append(seen, request.User)
				return `[{"description":"CI runs out of memory with the default pool","body":"Use --pool=forks on CI.","type":"project","tags":["ci"]}]`, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !summary.ModelUsed || summary.Added != 1 {
			t.Fatalf("unexpected summary: %+v", summary)
		}
		if len(seen) == 0 || !strings.Contains(seen[0], "The CI runner keeps running out of memory") {
			t.Fatalf("distill prompt missing transcript: %v", seen)
		}
		if calls := corememory.ModelCallsOn(corememory.ConsolidationStateFile(home), "2026-12-24"); calls != 1 {
			t.Fatalf("expected one model call, got %d", calls)
		}
		state := corememory.ReadConsolidationState(corememory.ConsolidationStateFile(home))
		if len(state.Runs) == 0 || state.Runs[0].Source != "model" {
			t.Fatalf("expected model run recorded, got %+v", state.Runs)
		}
	})

	t.Run("keeps rule pass when model call fails", func(t *testing.T) {
		_, home, cwd := setupConsolidationDirs(t)
		summary, err := ConsolidateSession(ConsolidationDeps{
			Cwd:     cwd,
			Home:    home,
			Trigger: "background",
			Messages: []corememory.SessionMessage{
				{Role: "user", Text: "Always use pnpm in this repository."},
			},
			Distill: func(request DistillRequest) (string, error) {
				return "", &testDistillError{"model unavailable"}
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if summary.ModelUsed || summary.Added != 1 {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})
}

type testDistillError struct{ message string }

func (e *testDistillError) Error() string { return e.message }
