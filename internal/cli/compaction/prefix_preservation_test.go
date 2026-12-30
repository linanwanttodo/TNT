// 前缀保持测试：摘要请求在原历史后追加指令，不折叠结构；可复用前缀判定。
//
// 来源：extensions/cli/src/compaction/prefixPreservation.test.ts
package compaction

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
)

func prefixUser(content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: content}, ContextItems: []core.ContextItemWithID{}}
}

func prefixAssistant(content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: content}, ContextItems: []core.ContextItemWithID{}}
}

func TestBuildSummaryRequestReplaysHistoryAndAppendsInstruction(t *testing.T) {
	history := []core.ChatHistoryItem{prefixUser("a"), prefixAssistant("b"), prefixUser("c")}
	result := corecompaction.BuildSummaryRequest(history, "summarize")
	if len(result.History) != 4 {
		t.Fatalf("history length = %d, want 4", len(result.History))
	}
	for i := range history {
		if result.History[i].Message.Content != history[i].Message.Content {
			t.Fatalf("history item %d changed: %v", i, result.History[i].Message.Content)
		}
	}
	if got := result.History[3].Message.Content; got != "summarize" {
		t.Fatalf("instruction = %v, want summarize", got)
	}
}

func TestBuildSummaryRequestReportsReusablePrefixLength(t *testing.T) {
	history := []core.ChatHistoryItem{prefixUser("a"), prefixAssistant("b")}
	if got := corecompaction.BuildSummaryRequest(history, "x").ReusablePrefixLength; got != 2 {
		t.Fatalf("reusablePrefixLength = %d, want 2", got)
	}
}

func TestBuildSummaryRequestKeepsEarlierItemsByteIdentical(t *testing.T) {
	history := []core.ChatHistoryItem{prefixUser("a"), prefixAssistant("b")}
	result := corecompaction.BuildSummaryRequest(history, "x")
	if !corecompaction.IsPrefixReusable(history, result.History) {
		t.Fatal("prefix should be reusable")
	}
}

func TestBuildSummaryRequestDoesNotFoldHistoryIntoOneMessage(t *testing.T) {
	history := []core.ChatHistoryItem{prefixUser("a"), prefixAssistant("b"), prefixUser("c")}
	result := corecompaction.BuildSummaryRequest(history, "summarize")
	userCount := 0
	for _, item := range result.History {
		if item.Message.Role == "user" {
			userCount++
		}
	}
	if userCount != 3 {
		t.Fatalf("user messages = %d, want 3", userCount)
	}
}

func TestBuildSummaryRequestHandlesEmptyHistory(t *testing.T) {
	result := corecompaction.BuildSummaryRequest(nil, "summarize")
	if len(result.History) != 1 || result.ReusablePrefixLength != 0 {
		t.Fatalf("result = %+v", result)
	}
}

func TestIsPrefixReusableTrueWhenNextExtendsPrevious(t *testing.T) {
	if !corecompaction.IsPrefixReusable([]core.ChatHistoryItem{prefixUser("a")}, []core.ChatHistoryItem{prefixUser("a"), prefixAssistant("b")}) {
		t.Fatal("extending history should reuse prefix")
	}
}

func TestIsPrefixReusableFalseWhenEarlierItemChanged(t *testing.T) {
	if corecompaction.IsPrefixReusable([]core.ChatHistoryItem{prefixUser("a")}, []core.ChatHistoryItem{prefixUser("z"), prefixAssistant("b")}) {
		t.Fatal("changed prefix must not be reusable")
	}
}

func TestIsPrefixReusableFalseWhenNextIsShorter(t *testing.T) {
	if corecompaction.IsPrefixReusable([]core.ChatHistoryItem{prefixUser("a"), prefixAssistant("b")}, []core.ChatHistoryItem{prefixUser("a")}) {
		t.Fatal("shorter next must not reuse prefix")
	}
}

func TestIsPrefixReusableTrueForIdenticalHistories(t *testing.T) {
	history := []core.ChatHistoryItem{prefixUser("a")}
	if !corecompaction.IsPrefixReusable(history, history) {
		t.Fatal("identical histories should reuse prefix")
	}
}

func TestIsPrefixReusableDetectsContextItemChanges(t *testing.T) {
	before := []core.ChatHistoryItem{{Message: core.ChatMessage{Role: "user", Content: "a"}, ContextItems: []core.ContextItemWithID{}}}
	after := []core.ChatHistoryItem{{
		Message: core.ChatMessage{Role: "user", Content: "a"},
		ContextItems: []core.ContextItemWithID{{
			ContextItem: core.ContextItem{Content: "file", Name: "f", Description: "d"},
			ID:          core.ContextItemID{ProviderTitle: "file", ItemID: "ctx-1"},
		}},
	}}
	if corecompaction.IsPrefixReusable(before, after) {
		t.Fatal("context item change must invalidate prefix")
	}
}
