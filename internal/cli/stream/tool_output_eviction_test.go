// 旧工具结果清理测试：超过阈值后只保留最近若干条，其余替换为占位符且不改输入。
//
// 来源：extensions/cli/src/stream/toolOutputEviction.test.ts
package stream_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func evictionUser(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func evictionAssistant(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func evictionToolResult(id string, sizeChars int) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: "tool", ToolCallID: id, Content: strings.Repeat("x", sizeChars)},
		ContextItems: []core.ContextItemWithID{},
	}
}

func evictionHistoryWithTools(count int, sizeChars int) []core.ChatHistoryItem {
	items := []core.ChatHistoryItem{evictionUser("start")}
	for i := 0; i < count; i++ {
		items = append(items, evictionAssistant("call "+evictionItoa(i)))
		items = append(items, evictionToolResult("call-"+evictionItoa(i), sizeChars))
	}
	return items
}

func evictionItoa(value int) string {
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

func evictionIntPtr(value int) *int { return &value }

func evictionContent(item core.ChatHistoryItem) string {
	text, _ := item.Message.Content.(string)
	return text
}

func TestEvictOldToolResults(t *testing.T) {
	const size = 60_000

	t.Run("leaves the history alone under the threshold", func(t *testing.T) {
		history := evictionHistoryWithTools(2, 1000)
		result := corestream.EvictOldToolResults(corestream.EvictionOptions{History: history, ContextWindow: 1_000_000})
		if result.Evicted != 0 {
			t.Fatalf("evicted = %d, want 0", result.Evicted)
		}
		if &result.History[0] != &history[0] {
			t.Fatal("history was copied, want the input slice unchanged")
		}
	})

	t.Run("replaces older tool results with the placeholder past the threshold", func(t *testing.T) {
		history := evictionHistoryWithTools(8, size)
		result := corestream.EvictOldToolResults(corestream.EvictionOptions{
			History: history, ContextWindow: 1_000_000, KeepRecent: evictionIntPtr(5),
		})
		if result.Evicted != 3 {
			t.Fatalf("evicted = %d, want 3", result.Evicted)
		}
		var toolsSeen []core.ChatHistoryItem
		for _, item := range result.History {
			if item.Message.Role == "tool" {
				toolsSeen = append(toolsSeen, item)
			}
		}
		for i := 0; i < 3; i++ {
			if evictionContent(toolsSeen[i]) != corestream.EVICTION_PLACEHOLDER {
				t.Fatalf("tools[%d].content = %q, want placeholder", i, evictionContent(toolsSeen[i]))
			}
			if toolsSeen[i].Message.ToolCallID != "call-"+evictionItoa(i) {
				t.Fatalf("tools[%d].toolCallId = %q", i, toolsSeen[i].Message.ToolCallID)
			}
		}
		for i := 5; i < 8; i++ {
			if evictionContent(toolsSeen[i]) != strings.Repeat("x", size) {
				t.Fatalf("tools[%d] content was changed", i)
			}
		}
		if result.History[0].Message.Role != "user" || result.History[0].Message.Content != "start" {
			t.Fatalf("non-tool message changed: %+v", result.History[0])
		}
	})

	t.Run("does not mutate the input history", func(t *testing.T) {
		history := evictionHistoryWithTools(8, size)
		corestream.EvictOldToolResults(corestream.EvictionOptions{
			History: history, ContextWindow: 1_000_000, KeepRecent: evictionIntPtr(5),
		})
		for _, item := range history {
			if item.Message.Role == "tool" {
				if evictionContent(item) == corestream.EVICTION_PLACEHOLDER {
					t.Fatal("input history was mutated")
				}
				break
			}
		}
	})

	t.Run("is a no-op again once everything older than the newest N is evicted", func(t *testing.T) {
		history := evictionHistoryWithTools(8, size)
		first := corestream.EvictOldToolResults(corestream.EvictionOptions{
			History: history, ContextWindow: 1_000_000, KeepRecent: evictionIntPtr(5),
		})
		second := corestream.EvictOldToolResults(corestream.EvictionOptions{
			History: first.History, ContextWindow: 1_000_000, KeepRecent: evictionIntPtr(5),
		})
		if second.Evicted != 0 {
			t.Fatalf("second evicted = %d, want 0", second.Evicted)
		}
		if len(second.History) != len(first.History) {
			t.Fatalf("history lengths differ")
		}
	})

	t.Run("keeps everything when there are fewer results than keepRecent", func(t *testing.T) {
		history := evictionHistoryWithTools(3, size)
		result := corestream.EvictOldToolResults(corestream.EvictionOptions{History: history, ContextWindow: 1_000_000})
		if result.Evicted != 0 {
			t.Fatalf("evicted = %d, want 0", result.Evicted)
		}
		if &result.History[0] != &history[0] {
			t.Fatal("history was copied")
		}
	})

	t.Run("uses the provider's measurement over the char estimate", func(t *testing.T) {
		history := evictionHistoryWithTools(8, 1000)
		result := corestream.EvictOldToolResults(corestream.EvictionOptions{
			History: history, ContextWindow: 1_000_000, MeasuredInputTokens: evictionIntPtr(500_000),
		})
		if result.Evicted != 3 {
			t.Fatalf("evicted = %d, want 3", result.Evicted)
		}
	})

	t.Run("reports the chars it saved and the moving window it would re-pay", func(t *testing.T) {
		history := evictionHistoryWithTools(8, size)
		result := corestream.EvictOldToolResults(corestream.EvictionOptions{
			History: history, ContextWindow: 1_000_000, KeepRecent: evictionIntPtr(5),
		})
		if result.NewlyEvictedChars != 3*size {
			t.Fatalf("newlyEvictedChars = %d, want %d", result.NewlyEvictedChars, 3*size)
		}
		if result.MovingWindowChars != 5*size+5*6 {
			t.Fatalf("movingWindowChars = %d, want %d", result.MovingWindowChars, 5*size+5*6)
		}
	})

	t.Run("holds the set at what the cached prefix carries when growth is gated", func(t *testing.T) {
		allowGrowth := false
		history := evictionHistoryWithTools(9, size)
		result := corestream.EvictOldToolResults(corestream.EvictionOptions{
			History: history, ContextWindow: 1_000_000, KeepRecent: evictionIntPtr(5),
			AppliedEvicted: 3, AllowGrowth: &allowGrowth,
		})
		if result.Evicted != 3 {
			t.Fatalf("evicted = %d, want 3", result.Evicted)
		}
		if result.NewlyEvictedChars != 0 {
			t.Fatalf("newlyEvictedChars = %d, want 0", result.NewlyEvictedChars)
		}
		var toolsSeen []core.ChatHistoryItem
		for _, item := range result.History {
			if item.Message.Role == "tool" {
				toolsSeen = append(toolsSeen, item)
			}
		}
		if evictionContent(toolsSeen[3]) != strings.Repeat("x", size) {
			t.Fatalf("tools[3] content = %q, want untouched", evictionContent(toolsSeen[3]))
		}
	})

	t.Run("grows the set past what the prefix carries when the caller approves", func(t *testing.T) {
		history := evictionHistoryWithTools(9, size)
		result := corestream.EvictOldToolResults(corestream.EvictionOptions{
			History: history, ContextWindow: 1_000_000, KeepRecent: evictionIntPtr(5), AppliedEvicted: 3,
		})
		if result.Evicted != 4 {
			t.Fatalf("evicted = %d, want 4", result.Evicted)
		}
		if result.NewlyEvictedChars != size {
			t.Fatalf("newlyEvictedChars = %d, want %d", result.NewlyEvictedChars, size)
		}
	})

	t.Run("caps the absolute threshold at 40% of the window", func(t *testing.T) {
		t.Setenv("TNT_TOOL_EVICTION_TOKENS", "")
		if got := corestream.EvictionTokenThreshold(200_000); got != 80_000 {
			t.Fatalf("threshold(200k) = %v, want 80000", got)
		}
		if got := corestream.EvictionTokenThreshold(1_000_000); got != 100_000 {
			t.Fatalf("threshold(1M) = %v, want 100000", got)
		}
		t.Setenv("TNT_TOOL_EVICTION_TOKENS", "40000")
		if got := corestream.EvictionTokenThreshold(1_000_000); got != 40_000 {
			t.Fatalf("threshold(1M) with env = %v, want 40000", got)
		}
		if got := corestream.EvictionTokenThreshold(50_000); got != 20_000 {
			t.Fatalf("threshold(50k) = %v, want 20000", got)
		}
	})

	t.Run("reads keepRecent from the environment", func(t *testing.T) {
		t.Setenv("TNT_TOOL_EVICTION_KEEP", "2")
		history := evictionHistoryWithTools(8, size)
		result := corestream.EvictOldToolResults(corestream.EvictionOptions{History: history, ContextWindow: 1_000_000})
		if result.Evicted != 6 {
			t.Fatalf("evicted = %d, want 6", result.Evicted)
		}
	})
}

func TestShouldApplyWarmEviction(t *testing.T) {
	t.Run("always grows for a provider without a cache discount", func(t *testing.T) {
		if !corestream.ShouldApplyWarmEviction(1, 1_000_000, 0) {
			t.Fatal("shouldApplyWarmEviction = false, want true")
		}
	})

	t.Run("grows when the saved discounted re-reads outweigh the full-price tail", func(t *testing.T) {
		if !corestream.ShouldApplyWarmEviction(1000, 100, 0.1) {
			t.Fatal("shouldApplyWarmEviction = false, want true")
		}
	})

	t.Run("holds growth when the tail re-pay dominates", func(t *testing.T) {
		if corestream.ShouldApplyWarmEviction(1000, 100_000, 0.1) {
			t.Fatal("shouldApplyWarmEviction = true, want false")
		}
	})
}
