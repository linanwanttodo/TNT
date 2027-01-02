package compaction

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestContextGovernanceSwitchesDefaultOnAndCanDisable(t *testing.T) {
	if !ToolResultCompressionEnabled() || !ContextWindowManagementEnabled() || !CompactionLifecycleHooksEnabled() {
		t.Fatal("governance components must default on")
	}
	t.Setenv("TNT_TOOL_RESULT_COMPRESSION", "off")
	if ToolResultCompressionEnabled() {
		t.Fatal("tool result compression should be off")
	}
	if !ContextWindowManagementEnabled() {
		t.Fatal("other switches must stay on")
	}
	t.Setenv("TNT_CONTEXT_GOVERNANCE", "0")
	if ContextWindowManagementEnabled() || CompactionLifecycleHooksEnabled() {
		t.Fatal("master switch should disable everything")
	}
}

func TestMicroCompactSkipsWhenContextWindowManagementDisabled(t *testing.T) {
	t.Setenv("TNT_CONTEXT_WINDOW_MANAGEMENT", "off")
	toolItem := historyItem("assistant", "")
	toolItem.ToolCallStates = []core.ToolCallState{{
		ToolCallID: "call-1",
		ToolCall:   core.ToolCall{ID: "call-1", Function: core.ToolCallFunction{Name: "Read"}},
		Output:     []core.ContextItem{{Content: strings.Repeat("x", 100)}},
	}}
	history := []core.ChatHistoryItem{historyItem("user", "a"), toolItem, historyItem("user", "b")}
	result := MicroCompactHistory(history)
	if result.ClearedResults != 0 || result.History[1].ToolCallStates[0].Output[0].Content != strings.Repeat("x", 100) {
		t.Fatalf("disabled micro compact must pass through: %+v", result)
	}
}
