package stream

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestSpillToolResultSkippedWhenToolResultCompressionDisabled(t *testing.T) {
	t.Setenv("TNT_TOOL_RESULT_COMPRESSION", "off")
	content := strings.Repeat("x", 100000)
	got := SpillOversizedToolResult(SpillOversizedToolResultOptions{ToolName: "Read", CallID: "c1", Content: content})
	if got != content {
		t.Fatalf("disabled spill must pass through, got %d chars", len(got))
	}
	budgetEntries := []ToolResultWithStatus{{ChatCompletionMessageParam: apis.ChatCompletionMessageParam{Role: "tool", ToolCallID: "c1", Content: content}}}
	replaced, records := ApplyToolResultBudget(budgetEntries, map[string]string{"c1": "Read"}, nil)
	if len(records) != 0 || replaced[0].Content != content {
		t.Fatalf("disabled budget must pass through")
	}
	evicted := EvictOldToolResults(EvictionOptions{History: nil, ContextWindow: 1000})
	if evicted.Evicted != 0 {
		t.Fatalf("disabled eviction must be noop")
	}
}
