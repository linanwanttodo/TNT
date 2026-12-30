// 工具结果压缩测试。
//
// 来源：core/util/toolResultCompaction.vitest.ts
package util

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core"
)

func toolResultMessage(id, body string) core.ChatMessage {
	return core.ChatMessage{Role: "tool", Content: body, ToolCallID: id}
}

func TestCompactToolResultsRetainsHeadAndTailExcerpts(t *testing.T) {
	head := strings.Repeat("h", 4096)
	tail := strings.Repeat("t", 1024)
	messages := []core.ChatMessage{
		{Role: "user", Content: "start"},
		toolResultMessage("old", head+strings.Repeat("m", 2048)+tail),
		toolResultMessage("recent-1", "recent result 1"),
		toolResultMessage("recent-2", "recent result 2"),
		toolResultMessage("recent-3", "recent result 3"),
		toolResultMessage("recent-4", "recent result 4"),
		toolResultMessage("recent-5", "recent result 5"),
	}
	result := CompactToolResults(messages, DefaultToolResultKeepRecent)
	if result.TruncatedCount != 1 {
		t.Fatalf("truncatedCount = %d", result.TruncatedCount)
	}
	content := result.Messages[1].Content.(string)
	if !strings.HasPrefix(content, strings.Repeat("h", 100)) {
		t.Error("missing head")
	}
	if !strings.HasSuffix(content, strings.Repeat("t", 100)) {
		t.Error("missing tail")
	}
	if !regexp.MustCompile(`omitted \d+ chars / \d+ lines`).MatchString(content) {
		t.Error("missing marker")
	}
	if len(content) >= len(head)+len(tail)+2048 {
		t.Error("content not shorter")
	}
	wantRecent := []string{"recent result 1", "recent result 2", "recent result 3", "recent result 4", "recent result 5"}
	for i, want := range wantRecent {
		if result.Messages[i+2].Content != want {
			t.Errorf("recent[%d] = %v, want %q", i, result.Messages[i+2].Content, want)
		}
	}
}

func TestCompactToolResultsPreservesToolCallID(t *testing.T) {
	result := CompactToolResults([]core.ChatMessage{toolResultMessage("call-1", "body")}, 0)
	if result.Messages[0].Role != "tool" || result.Messages[0].ToolCallID != "call-1" {
		t.Errorf("message = %+v", result.Messages[0])
	}
}

func TestCompactToolResultsIdempotent(t *testing.T) {
	body := strings.Repeat("h", 4096) + strings.Repeat("m", 2048) + strings.Repeat("t", 1024)
	once := CompactToolResults([]core.ChatMessage{toolResultMessage("a", "body")}, 0)
	truncated := CompactToolResults([]core.ChatMessage{toolResultMessage("a", body)}, 0)
	twice := CompactToolResults(truncated.Messages, 0)
	if once.TruncatedCount != 0 || twice.TruncatedCount != 0 {
		t.Errorf("counts = %d, %d", once.TruncatedCount, twice.TruncatedCount)
	}
	if twice.Messages[0].Content != truncated.Messages[0].Content {
		t.Error("not idempotent")
	}
}

func TestCompactToolResultsTruncatesOversizedWithMarkerInside(t *testing.T) {
	head := strings.Repeat("h", 4096)
	tail := strings.Repeat("t", 1024)
	body := head + ToolResultTruncationMarker + strings.Repeat("m", 2048) + tail
	result := CompactToolResults([]core.ChatMessage{toolResultMessage("a", body)}, 0)
	if result.TruncatedCount != 1 {
		t.Fatalf("truncatedCount = %d", result.TruncatedCount)
	}
	content := result.Messages[0].Content.(string)
	if !regexp.MustCompile(`omitted \d+ chars`).MatchString(content) {
		t.Error("missing marker")
	}
	if len(content) >= len(body) {
		t.Error("content not shorter")
	}
}

func TestCompactToolResultsLeavesNonToolMessages(t *testing.T) {
	messages := []core.ChatMessage{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "hi"},
	}
	result := CompactToolResults(messages, 0)
	if result.TruncatedCount != 0 {
		t.Errorf("truncatedCount = %d", result.TruncatedCount)
	}
	if result.Messages[0].Content != "hello" || result.Messages[1].Content != "hi" {
		t.Errorf("messages changed: %+v", result.Messages)
	}
}

func TestCompactToolResultsDoesNotSplitSurrogatePairs(t *testing.T) {
	emoji := "😀"
	body := strings.Repeat("a", 4095) + emoji + strings.Repeat("b", 3000) +
		strings.Repeat("c", 1018) + emoji + strings.Repeat("d", 5)
	result := CompactToolResults([]core.ChatMessage{toolResultMessage("a", body)}, 0)
	content := result.Messages[0].Content.(string)
	if !strings.Contains(content, emoji) {
		t.Error("emoji lost")
	}
	if !utf8.ValidString(content) {
		t.Error("invalid UTF-8 in excerpt")
	}
	for _, r := range content {
		if r >= 0xd800 && r <= 0xdfff {
			t.Error("lone surrogate found")
		}
	}
}

func TestCompactToolResultsPreservesSkillURIResults(t *testing.T) {
	message := toolResultMessage("skill-read", "skill://"+strings.Repeat("content", 1000))
	result := CompactToolResults([]core.ChatMessage{message}, 0)
	if result.TruncatedCount != 0 || result.Messages[0].Content != message.Content {
		t.Errorf("skill URI result changed: count=%d", result.TruncatedCount)
	}
}

func TestCompactToolResultsPreservesReadSkillHistory(t *testing.T) {
	body := strings.Repeat("0123456789abcdef", 400)
	history := []core.ChatHistoryItem{{
		Message:      core.ChatMessage{Role: "assistant", Content: ""},
		ContextItems: []core.ContextItemWithID{},
		ToolCallStates: []core.ToolCallState{{
			ToolCallID: "skill-read",
			ToolCall: core.ToolCall{
				ID:       "skill-read",
				Type:     "function",
				Function: core.ToolCallFunction{Name: "read_skill", Arguments: "{}"},
			},
			Status:     "done",
			ParsedArgs: map[string]any{},
			Output: []core.ContextItem{{
				Content:     body,
				Name:        "Tool Result: read_skill",
				Description: "Tool execution result",
			}},
		}},
	}}
	result := CompactToolCallOutputs(history, 0, nil)
	if result.TruncatedCount != 0 {
		t.Errorf("truncatedCount = %d", result.TruncatedCount)
	}
	if result.History[0].ToolCallStates[0].Output[0].Content != body {
		t.Error("read_skill output changed")
	}
}

func TestCompactToolResultsPreservesArtifactRecoveryTools(t *testing.T) {
	body := strings.Repeat("0123456789abcdef", 400)
	messages := []core.ChatMessage{
		{
			Role:    "assistant",
			Content: "",
			ToolCalls: []core.ToolCallDelta{{
				ID:       "artifact-read",
				Type:     "function",
				Function: &core.ToolCallFunction{Name: "restore_artifact", Arguments: "{}"},
			}},
		},
		toolResultMessage("artifact-read", body),
	}
	result := CompactToolResults(messages, 0)
	if result.TruncatedCount != 0 {
		t.Errorf("truncatedCount = %d", result.TruncatedCount)
	}
	if result.Messages[1].Content != body {
		t.Error("artifact output changed")
	}
}

func TestCompactToolResultsPrefixByteStable(t *testing.T) {
	body := strings.Repeat("line of output\n", 600) + "Error: boom\n" + strings.Repeat("more output\n", 600)
	first := CompactToolResults([]core.ChatMessage{toolResultMessage("old", body)}, 0)
	excerpt := first.Messages[0].Content
	grown := append([]core.ChatMessage{}, first.Messages...)
	grown = append(grown, toolResultMessage("new-1", "fresh"), toolResultMessage("new-2", "fresher"))
	second := CompactToolResults(grown, 0)
	if second.Messages[0].Content != excerpt {
		t.Error("excerpt changed as history grew")
	}
	if second.TruncatedCount != 0 {
		t.Errorf("new results should not be truncated: %d", second.TruncatedCount)
	}
}

func TestCompactToolResultsDoesNotMutateInput(t *testing.T) {
	messages := []core.ChatMessage{toolResultMessage("a", "original body")}
	CompactToolResults(messages, 0)
	if messages[0].Content != "original body" {
		t.Error("input mutated")
	}
}

func historyWithOutput(id, toolName, body string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: "assistant", Content: ""},
		ContextItems: []core.ContextItemWithID{},
		ToolCallStates: []core.ToolCallState{{
			ToolCallID: id,
			ToolCall: core.ToolCall{
				ID:       id,
				Type:     "function",
				Function: core.ToolCallFunction{Name: toolName, Arguments: "{}"},
			},
			Status:     "done",
			ParsedArgs: map[string]any{},
			Output: []core.ContextItem{{
				Content:     body,
				Name:        "Tool Result: " + toolName,
				Description: "Tool execution result",
			}},
		}},
	}
}

func intPtr(v int) *int { return &v }

func TestCompactToolCallOutputsPerToolBudget(t *testing.T) {
	body := strings.Repeat("line of old output\n", 400)
	history := []core.ChatHistoryItem{
		historyWithOutput("search-1", "Search", body),
		historyWithOutput("read-1", "Read", body),
	}
	budgets := map[string]int{"Search": 600, "Read": 1800}
	result := CompactToolCallOutputs(history, 0, &ToolHistoryCompactionOptions{
		MaxExcerptCharsForTool: func(name string) *int {
			if v, ok := budgets[name]; ok {
				return &v
			}
			return nil
		},
	})
	if result.TruncatedCount != 2 {
		t.Fatalf("truncatedCount = %d", result.TruncatedCount)
	}
	searchContent := result.History[0].ToolCallStates[0].Output[0].Content
	readContent := result.History[1].ToolCallStates[0].Output[0].Content
	if !regexp.MustCompile(`omitted \d+ chars`).MatchString(searchContent) {
		t.Error("search content not excerpted")
	}
	if !regexp.MustCompile(`omitted \d+ chars`).MatchString(readContent) {
		t.Error("read content not excerpted")
	}
	if len(searchContent) >= 1000 {
		t.Errorf("search content too long: %d", len(searchContent))
	}
	if len(readContent) >= 2200 {
		t.Errorf("read content too long: %d", len(readContent))
	}
	if len(readContent) <= len(searchContent) {
		t.Error("larger budget should produce larger excerpt")
	}
	if history[0].ToolCallStates[0].Output[0].Content != body {
		t.Error("input history mutated")
	}
}

func TestCompactToolCallOutputsFallsBackToDefaultBudget(t *testing.T) {
	body := strings.Repeat("line of old output\n", 400)
	history := []core.ChatHistoryItem{historyWithOutput("old-1", "Search", body)}
	missing := CompactToolCallOutputs(history, 0, &ToolHistoryCompactionOptions{
		MaxExcerptCharsForTool: func(string) *int { return nil },
	})
	zero := CompactToolCallOutputs(history, 0, &ToolHistoryCompactionOptions{
		MaxExcerptCharsForTool: func(string) *int { return intPtr(0) },
	})
	negative := CompactToolCallOutputs(history, 0, &ToolHistoryCompactionOptions{
		MaxExcerptCharsForTool: func(string) *int { return intPtr(-5) },
	})
	defaultResult := CompactToolCallOutputs(history, 0, nil)
	defaultContent := defaultResult.History[0].ToolCallStates[0].Output[0].Content
	for _, result := range []ToolHistoryCompactionResult{missing, zero, negative} {
		if result.TruncatedCount != 1 {
			t.Errorf("truncatedCount = %d, want 1", result.TruncatedCount)
		}
		content := result.History[0].ToolCallStates[0].Output[0].Content
		if !regexp.MustCompile(`omitted \d+ chars`).MatchString(content) {
			t.Error("content not excerpted")
		}
		if len(content) <= 3000 {
			t.Errorf("content too short: %d", len(content))
		}
		if content != defaultContent {
			t.Error("fallback content differs from default")
		}
	}
}
