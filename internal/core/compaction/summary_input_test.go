package compaction

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func toolHistoryItem(id, name, status, content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "assistant", Content: "calling"},
		ToolCallStates: []core.ToolCallState{{
			ToolCallID: id,
			ToolCall:   core.ToolCall{ID: id, Function: core.ToolCallFunction{Name: name}},
			Status:     status,
			Output:     []core.ContextItem{{Content: content}},
		}},
	}
}

func TestSanitizeHistorySplitsSuccessAndFailureOutputs(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	big := strings.Repeat("line of output\n", 400)
	failure := "Error (exit code 2): command failed\n" + strings.Join(makeLines("stderr line", 50), "\n")
	history := []core.ChatHistoryItem{
		toolHistoryItem("call-ok", "Read", "success", "package main\nsrc/main.go:42"),
		toolHistoryItem("call-fail", "Bash", "success", failure),
		toolHistoryItem("call-big", "Bash", "success", big),
	}
	sanitized := SanitizeHistoryForSummary(history)

	okOut := sanitized[0].ToolCallStates[0].Output[0].Content
	if !strings.HasPrefix(okOut, "tool=Read exit=0") || !strings.Contains(okOut, "src/main.go:42") {
		t.Fatalf("success output = %q", okOut)
	}
	failOut := sanitized[1].ToolCallStates[0].Output[0].Content
	if !strings.HasPrefix(failOut, "tool=Bash failed") || !strings.Contains(failOut, "stderr line X") || strings.Contains(failOut, "stderr line A") {
		t.Fatalf("failure output = %q", failOut)
	}
	bigOut := sanitized[2].ToolCallStates[0].Output[0].Content
	if !strings.Contains(bigOut, "full output") || !strings.Contains(bigOut, "compaction-output") {
		t.Fatalf("large output should reference a spilled file: %q", bigOut)
	}
	spillPath := ""
	for _, line := range strings.Split(bigOut, "\n") {
		if strings.HasPrefix(line, "full output") {
			if parts := strings.SplitN(line, "): ", 2); len(parts) == 2 {
				spillPath = strings.TrimSpace(parts[1])
			}
		}
	}
	if data, err := os.ReadFile(spillPath); err != nil || string(data) != big {
		t.Fatalf("spilled file %q missing or wrong: %v", spillPath, err)
	}
	if original := history[2].ToolCallStates[0].Output[0].Content; original != big {
		t.Fatal("original history must not be mutated")
	}
}

func makeLines(prefix string, count int) []string {
	lines := make([]string, count)
	for i := range lines {
		lines[i] = prefix + " " + string(rune('A'+i%26))
	}
	return lines
}

func TestValidateCompactionSummary(t *testing.T) {
	if err := ValidateCompactionSummary(validTestSummary); err != nil {
		t.Fatalf("valid summary rejected: %v", err)
	}
	if err := ValidateCompactionSummary("Summary"); err == nil {
		t.Fatal("vague summary must be rejected")
	}
	tooLong := validTestSummary + strings.Repeat("x", maxSummaryChars)
	if err := ValidateCompactionSummary(tooLong); err == nil {
		t.Fatal("too-long summary must be rejected")
	}
}

func TestCompactionSummaryRetriesOnceOnInvalidOutput(t *testing.T) {
	history := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: strings.Repeat("details ", 200)}},
		{Message: core.ChatMessage{Role: "assistant", Content: strings.Repeat("details ", 200)}},
	}
	model := utils.ModelConfig{Name: "test-model", Provider: "test", Model: "test-model"}
	calls := 0
	result, err := CompactChatHistory(history, model, nil, &CompactionOptions{
		Summarize: func(ctx context.Context, request SummaryRequest) (string, error) {
			calls++
			if calls == 1 {
				return "vague recap", nil
			}
			return validTestSummary, nil
		},
	})
	if err != nil {
		t.Fatalf("CompactChatHistory: %v", err)
	}
	if calls != 2 || result.CompactionContent != validTestSummary {
		t.Fatalf("calls=%d content=%q", calls, result.CompactionContent)
	}
	calls = 0
	_, err = CompactChatHistory(history, model, nil, &CompactionOptions{
		Summarize: func(ctx context.Context, request SummaryRequest) (string, error) {
			calls++
			return "vague recap", nil
		},
	})
	if err == nil || calls != 2 {
		t.Fatalf("invalid summary after retry should fail: err=%v calls=%d", err, calls)
	}
}
