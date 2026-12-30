// 压缩算法自检：微压缩、按保留预算切分、丢弃最旧轮次与结果预算。
//
// 来源：core/compaction/microCompact.ts、core/compaction/index.ts、core/compaction/resultBudget.ts
package compaction

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func historyItem(role, content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: role, Content: content}}
}

func TestMicroCompactHistoryClearsEarlierToolResults(t *testing.T) {
	toolItem := historyItem("assistant", "")
	toolItem.ToolCallStates = []core.ToolCallState{{
		ToolCallID: "call-1",
		ToolCall:   core.ToolCall{ID: "call-1", Function: core.ToolCallFunction{Name: "Read"}},
		Output:     []core.ContextItem{{Content: strings.Repeat("x", 100)}},
	}}
	history := []core.ChatHistoryItem{
		historyItem("user", "first"),
		toolItem,
		historyItem("user", "second"),
		historyItem("assistant", "answer"),
	}
	result := MicroCompactHistory(history)
	if result.ClearedResults != 1 || result.DroppedChars <= 0 {
		t.Fatalf("result = %+v", result)
	}
	if result.History[1].ToolCallStates[0].Output[0].Content != CLEARED_TOOL_RESULT_CONTENT {
		t.Fatalf("output = %q", result.History[1].ToolCallStates[0].Output[0].Content)
	}
	// 最后一轮用户消息之后的内容不动。
	if result.History[3].Message.Content != "answer" {
		t.Fatalf("last turn changed")
	}
	if len(MicroCompactHistory([]core.ChatHistoryItem{historyItem("user", "only")}).History) != 1 {
		t.Fatalf("single user history should be untouched")
	}
}

func TestDropOldestHistoryTurnSkipsSummaryAndSystem(t *testing.T) {
	history := []core.ChatHistoryItem{
		historyItem("system", "sys"),
		{Message: core.ChatMessage{Role: "assistant", Content: "summary"}, ConversationSummary: "summary"},
		historyItem("user", "old question"),
		historyItem("assistant", "old answer"),
		historyItem("user", "new question"),
	}
	next := DropOldestHistoryTurn(history)
	if len(next) != 3 {
		t.Fatalf("len = %d, want 3", len(next))
	}
	if next[0].Message.Role != "system" || next[1].ConversationSummary != "summary" {
		t.Fatalf("system/summary must stay: %+v", next)
	}
	if next[2].Message.Content != "new question" {
		t.Fatalf("oldest normal turn should be dropped, got %q", next[2].Message.Content)
	}
}

func TestCompactionHelpers(t *testing.T) {
	if got := ClassifyResult("Read"); got != ResultClassRead {
		t.Fatalf("classify Read = %s", got)
	}
	if got := ResultBudget(ResultClassRead, 1000, map[string]string{}); got != 200 {
		t.Fatalf("budget = %d, want 200", got)
	}
	if got := ResultBudget(ResultClassRead, 1000, map[string]string{"RESULT_BUDGET_READ": "0.9"}); got != 500 {
		t.Fatalf("clamped budget = %d, want 500", got)
	}
	window := 1000.0
	if got := CompactedResultExcerptCharsForTool("Search", &window); got == nil || *got != 100 {
		t.Fatalf("excerpt budget = %v, want 100", got)
	}
	if CompactedResultExcerptCharsForTool("Read", nil) != nil {
		t.Fatalf("nil window must return nil")
	}
}

func TestBuildSummaryRequestAppendsInstruction(t *testing.T) {
	history := []core.ChatHistoryItem{historyItem("user", "hi")}
	built := BuildSummaryRequest(history, "summarize")
	if built.ReusablePrefixLength != 1 || len(built.History) != 2 {
		t.Fatalf("built = %+v", built)
	}
	if built.History[1].Message.Role != "user" || !strings.Contains(built.History[1].Message.Content.(string), "summarize") {
		t.Fatalf("instruction not appended: %+v", built.History[1])
	}
	if !IsPrefixReusable(history, built.History) {
		t.Fatalf("prefix should be reusable")
	}
}

func TestMeasuredInputTokens(t *testing.T) {
	ClearMeasuredRequests()
	RecordMeasuredRequest("prefix-a", MeasuredRequest{PromptTokens: 1000, HistoryLength: 2, PrefixKey: "prefix-a"})
	record := MeasuredRequestFor("prefix-a")
	got := MeasuredInputTokens(record, MeasuredInputTokensInput{HistoryLength: 3, PrefixKey: "prefix-a", TailTokens: 50})
	if got == nil || *got != 1050 {
		t.Fatalf("measured = %v, want 1050", got)
	}
	if MeasuredInputTokens(record, MeasuredInputTokensInput{HistoryLength: 1, PrefixKey: "prefix-a"}) != nil {
		t.Fatalf("rewritten history must invalidate measurement")
	}
	if MeasuredInputTokens(record, MeasuredInputTokensInput{HistoryLength: 3, PrefixKey: "prefix-b"}) != nil {
		t.Fatalf("different prefix must invalidate measurement")
	}
	ClearMeasuredRequests()
}

func TestHistoryExtendsSnapshotAndMerge(t *testing.T) {
	snapshot := []core.ChatHistoryItem{historyItem("user", "a")}
	current := []core.ChatHistoryItem{historyItem("user", "a"), historyItem("assistant", "b")}
	if !HistoryExtendsSnapshot(snapshot, current) {
		t.Fatalf("history should extend snapshot")
	}
	prepared := &PreparedCompaction{
		Snapshot: snapshot,
		Result: &CompactionResult{
			CompactedHistory: []core.ChatHistoryItem{historyItem("assistant", "summary")},
		},
	}
	merged := MergePreparedCompaction(prepared, current)
	if len(merged) != 2 || merged[1].Message.Content != "b" {
		t.Fatalf("merged = %+v", merged)
	}
	diverged := []core.ChatHistoryItem{historyItem("user", "different")}
	if MergePreparedCompaction(prepared, diverged) != nil {
		t.Fatalf("diverged history must discard preparation")
	}
	prepared.Result.Abandoned = true
	if MergePreparedCompaction(prepared, current) != nil {
		t.Fatalf("abandoned result must not merge")
	}
}
