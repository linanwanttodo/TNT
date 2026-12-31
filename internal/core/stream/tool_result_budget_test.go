// 单条消息工具结果预算测试：最旧优先落盘替换、2KB 预览、替换记录可重建。
package stream

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func budgetTestEntry(id, toolName, content string) ToolResultWithStatus {
	return ToolResultWithStatus{
		ChatCompletionMessageParam: apis.ChatCompletionMessageParam{
			Role:       "tool",
			ToolCallID: id,
			Content:    content,
		},
		Status: "done",
	}
}

func TestApplyToolResultBudget(t *testing.T) {
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("TNT_MAX_MESSAGE_TOOL_RESULT_CHARS", "6000")
	previous := CurrentSessionIDHook
	CurrentSessionIDHook = func() string { return "budget-session" }
	t.Cleanup(func() { CurrentSessionIDHook = previous })

	first := strings.Repeat("a", 5_000)
	second := strings.Repeat("b", 5_000)
	third := "keep me short"
	entries := []ToolResultWithStatus{
		budgetTestEntry("call_first", "Bash", first),
		budgetTestEntry("call_second", "Bash", second),
		budgetTestEntry("call_third", "Read", third),
	}
	names := map[string]string{"call_first": "Bash", "call_second": "Bash", "call_third": "Read"}

	budgeted, records := ApplyToolResultBudget(entries, names, nil)
	if len(records) != 2 {
		t.Fatalf("records = %d, want 2", len(records))
	}
	if records[0].ToolCallID != "call_first" || records[1].ToolCallID != "call_second" {
		t.Fatalf("records = %+v, want oldest two", records)
	}
	firstText, _ := budgeted[0].Content.(string)
	if firstText == first || !strings.Contains(firstText, "saved to") {
		t.Fatalf("first not replaced: %.120q", firstText)
	}
	if preview := strings.SplitN(firstText, "\n\n[...", 2)[0]; len(preview) > PREVIEW_CHARS {
		t.Fatalf("preview length = %d, want <= %d", len(preview), PREVIEW_CHARS)
	}
	secondText, _ := budgeted[1].Content.(string)
	if secondText == second {
		t.Fatal("second should also be replaced")
	}
	thirdText, _ := budgeted[2].Content.(string)
	if thirdText != third {
		t.Fatalf("newest changed: %q", thirdText)
	}
	total := 0
	for _, entry := range budgeted {
		text, _ := entry.Content.(string)
		total += len(text)
	}
	if total > 6_000 {
		t.Fatalf("total = %d, want <= 6000", total)
	}

	rebuilt := RebuildToolResultReplacement(records[0], nil)
	if rebuilt != firstText {
		t.Fatalf("rebuilt replacement differs:\n got %.120q\nwant %.120q", rebuilt, firstText)
	}
}

func TestPerToolResultCapIsTighterForWriteTools(t *testing.T) {
	t.Setenv("TNT_MAX_TOOL_RESULT_CHARS", "")
	if got := InlineLimitForTool("Edit", nil); got != 4_000 {
		t.Fatalf("Edit inline limit = %d, want 4000", got)
	}
	if got := InlineLimitForTool("Read", nil); got != 25_000 {
		t.Fatalf("Read inline limit = %d, want 25000", got)
	}
}
