// 压缩后上下文恢复自检：文件按最近访问排序与去重、token 预算截断、plan/skill/后台任务注入、
// 空状态提示，以及压缩消息确实带上恢复项。
package compaction

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/plans"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func toolStateHistoryItem(toolName, argsJSON string, output string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "assistant"},
		ToolCallStates: []core.ToolCallState{{
			ToolCallID: "call-" + toolName,
			ToolCall: core.ToolCall{
				ID:       "call-" + toolName,
				Function: core.ToolCallFunction{Name: toolName, Arguments: argsJSON},
			},
			Output: []core.ContextItem{{Content: output}},
		}},
	}
}

func readState(path, output string) core.ChatHistoryItem {
	return toolStateHistoryItem("Read", fmt.Sprintf(`{"filepath":%q}`, path), output)
}

func TestRestoreOrdersRecentFilesAndDedupes(t *testing.T) {
	history := []core.ChatHistoryItem{
		readState("src/a.ts", "a-first lines"),
		readState("src/b.ts", "b-first lines"),
		readState("src/a.ts", "a-second lines"),
	}
	item := BuildRestoreContextItem(history, utils.ModelConfig{}, RestoreOptions{Root: t.TempDir()})
	if item == nil || item.Name != "post-compact-restore" {
		t.Fatalf("item = %#v", item)
	}
	content := item.Content
	if strings.Count(content, "- src/a.ts") != 1 {
		t.Fatalf("duplicate a.ts entries:\n%s", content)
	}
	if strings.Index(content, "- src/a.ts") > strings.Index(content, "- src/b.ts") {
		t.Fatalf("most recently read file must come first:\n%s", content)
	}
	if !strings.Contains(content, "a-second lines") || strings.Contains(content, "a-first lines") {
		t.Fatalf("latest snippet for a.ts not kept:\n%s", content)
	}
	if !strings.Contains(content, "b-first lines") {
		t.Fatalf("b.ts snippet missing:\n%s", content)
	}
}

func TestRestoreTruncatesToTokenBudget(t *testing.T) {
	history := []core.ChatHistoryItem{}
	for i := 0; i < 6; i++ {
		history = append(history, readState(fmt.Sprintf("src/file-%d.ts", i), strings.Repeat("x", 4000)))
	}
	budget := 260
	item := BuildRestoreContextItem(history, utils.ModelConfig{}, RestoreOptions{Root: t.TempDir(), BudgetTokens: budget})
	if item == nil {
		t.Fatal("restore item missing")
	}
	if used := restoreTextTokens(item.Content, utils.ModelConfig{}); used > budget {
		t.Fatalf("restore content uses %d tokens, budget %d:\n%s", used, budget, item.Content)
	}
	if !strings.Contains(item.Content, "src/file-5.ts") {
		t.Fatalf("newest file must survive truncation:\n%s", item.Content)
	}
	if strings.Contains(item.Content, "src/file-0.ts") {
		t.Fatalf("oldest file should be omitted under this budget:\n%s", item.Content)
	}
	if !strings.Contains(item.Content, "omitted to fit the restore budget") {
		t.Fatalf("omitted files must be noted:\n%s", item.Content)
	}
}

func TestRestoreIncludesPlanSkillsAndBackground(t *testing.T) {
	root := t.TempDir()
	sessionID := "session-restore"
	if _, err := plans.WritePlanContent("# Plan\n\n- [x] shipped\n- [ ] verify restore\n", plans.PlanFileOptions{Root: root, SessionID: sessionID}); err != nil {
		t.Fatalf("WritePlanContent: %v", err)
	}
	history := []core.ChatHistoryItem{
		toolStateHistoryItem("Skills", `{"skill_name":"alpha"}`,
			"<skill_name>alpha</skill_name>\n<skill_description>d</skill_description>\n<skill_content>do alpha v1</skill_content>"),
		toolStateHistoryItem("Skills", `{"skill_name":"alpha"}`,
			"<skill_name>alpha</skill_name>\n<skill_description>d</skill_description>\n<skill_content>do alpha v2</skill_content>"),
		toolStateHistoryItem("Skills", `{"skill_name":"beta"}`,
			"<skill_name>beta</skill_name>\n<skill_content>do beta</skill_content>"),
		// 历史里最近一次 CheckBackgroundJob 观察到的运行中任务。
		toolStateHistoryItem("CheckBackgroundJob", `{}`,
			`{"job_id":"bg-2","status":"running","command":"npm test","started_at":"2026-12-30T18:00:00Z"}`),
	}
	longest := int64(42000)
	item := BuildRestoreContextItem(history, utils.ModelConfig{}, RestoreOptions{
		Root:      root,
		SessionID: sessionID,
		LiveSubagents: &RestoreAgentRuns{
			Count:     2,
			ByType:    map[string]int{"Explore": 1, "Plan": 1},
			LongestMs: &longest,
		},
		BackgroundJobs: []RestoreBackgroundJob{{
			ID:        "bg-1",
			Status:    "running",
			Command:   "npm run dev",
			StartedAt: time.Date(2026, 12, 30, 18, 10, 0, 0, time.UTC),
		}},
	})
	content := item.Content
	for _, want := range []string{
		".tnt/plans/session-restore.md",
		"1/2 steps done",
		"verify restore",
		"do alpha v2",
		"do beta",
		"2 subagent run(s) in progress: Explore x1, Plan x1",
		"bg-1",
		"npm run dev",
		"bg-2",
		"npm test",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("restore content missing %q:\n%s", want, content)
		}
	}
	if strings.Count(content, "### alpha") != 1 || strings.Contains(content, "do alpha v1") {
		t.Fatalf("latest skill load not deduplicated:\n%s", content)
	}
}

func TestRestoreEmptyStateGivesNextSteps(t *testing.T) {
	item := BuildRestoreContextItem(nil, utils.ModelConfig{}, RestoreOptions{Root: t.TempDir(), SessionID: "no-plan"})
	if item == nil {
		t.Fatal("empty state should still return a restore item")
	}
	for _, want := range []string{
		"Nothing was available to restore",
		"Read({ filepath:",
		"Skills({ skill_name:",
		"CheckBackgroundJob",
	} {
		if !strings.Contains(item.Content, want) {
			t.Fatalf("empty restore missing %q:\n%s", want, item.Content)
		}
	}
}

func TestCompactChatHistoryAttachesRestoreItem(t *testing.T) {
	messages := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: "start"}},
		readState("src/main.go", "package main"),
	}
	for i := 0; i < 40; i++ {
		messages = append(messages,
			core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: fmt.Sprintf("question %d %s", i, strings.Repeat("word ", 60))}},
			core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: fmt.Sprintf("answer %d %s", i, strings.Repeat("word ", 60))}},
		)
	}
	model := utils.ModelConfig{
		Name: "test-model", Provider: "test", Model: "test-model",
		DefaultCompletionOptions: &utils.ModelCompletionOptions{ContextLength: float64Ptr(10000), MaxTokens: float64Ptr(1000)},
	}
	summarize := func(ctx context.Context, request SummaryRequest) (string, error) {
		return validTestSummary, nil
	}
	result, err := CompactChatHistory(messages, model, nil, &CompactionOptions{
		Summarize: summarize,
		Restore:   &RestoreOptions{Root: t.TempDir()},
	})
	if err != nil {
		t.Fatalf("CompactChatHistory: %v", err)
	}
	if result.Abandoned {
		t.Fatal("compaction should not be abandoned")
	}
	compactionItem := result.CompactedHistory[result.CompactionIndex]
	foundRestore := false
	for _, contextItem := range compactionItem.ContextItems {
		if contextItem.Name != "post-compact-restore" {
			continue
		}
		foundRestore = true
		if !strings.Contains(contextItem.Content, "src/main.go") {
			t.Fatalf("restore item missing read file:\n%s", contextItem.Content)
		}
	}
	if !foundRestore {
		t.Fatalf("restore context item not attached: %#v", compactionItem.ContextItems)
	}
}

func TestRestoreIncludesIndexedOutputsAndPreCompactNotes(t *testing.T) {
	item := BuildRestoreContextItem(nil, utils.ModelConfig{}, RestoreOptions{
		Root:           t.TempDir(),
		ExtraContext:   "branch feature/x, 3 commits ahead",
		IndexedOutputs: []RestoreIndexedOutput{{ID: "abc123", ToolName: "Bash", Chars: 120000}},
	})
	if item == nil {
		t.Fatal("expected a restore item")
	}
	for _, want := range []string{"Saved large tool outputs", "abc123", "Bash", "State noted before compaction", "branch feature/x"} {
		if !strings.Contains(item.Content, want) {
			t.Fatalf("restore item missing %q:\n%s", want, item.Content)
		}
	}
}
