// 请求前准备中的工具输出淘汰接线测试：冷缓存剥离旧结果，热缓存延迟扩张，
// 已应用集合保持稳定，小历史原样通过。
//
// 来源：extensions/cli/src/stream/requestPreparation.eviction.test.ts
package stream_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func evictionOptions(history []core.ChatHistoryItem, cacheKey string) stream.PrepareRoundOptions {
	key := cacheKey
	return stream.PrepareRoundOptions{
		ChatHistory:    history,
		RequestHeader:  cache.RequestHeader{Model: "deepseek-flash"},
		PromptCacheKey: &key,
		Compaction: stream.CompactionRoundConfig{
			Model: schemas.ModelConfig{
				Provider: "anthropic",
				Model:    "deepseek-flash",
			},
			IsHeadless: true,
		},
	}
}

func toolHeavyHistory() []core.ChatHistoryItem {
	items := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: "start"}},
	}
	for i := 0; i < 8; i++ {
		items = append(items,
			core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: "call " + itoa(i)}},
			core.ChatHistoryItem{Message: core.ChatMessage{
				Role:       "tool",
				ToolCallID: "call-" + itoa(i),
				Content:    strings.Repeat("x", 60_000),
			}},
		)
	}
	return items
}

func nowMillisForTest() int64 { return time.Now().UnixMilli() }

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	digits := ""
	for i > 0 {
		digits = string(rune('0'+i%10)) + digits
		i /= 10
	}
	return digits
}

func cacheGapEnv(t *testing.T, value string) {
	t.Helper()
	previous, existed := os.LookupEnv("TNT_CACHE_GAP_MS")
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv("TNT_CACHE_GAP_MS", previous)
		} else {
			_ = os.Unsetenv("TNT_CACHE_GAP_MS")
		}
		compaction.ForgetLastRequest()
	})
	if err := os.Setenv("TNT_CACHE_GAP_MS", value); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareRoundRequestEvictsOldToolResultsWhenCacheCold(t *testing.T) {
	cacheGapEnv(t, "1000")
	compaction.NoteRequestSent(nowMillisForTest() - 60*60_000)
	history := toolHeavyHistory()
	prepared, err := stream.PrepareRoundRequest(context.Background(), evictionOptions(history, fmt.Sprintf("cold-scope-%d", time.Now().UnixNano())))
	if err != nil {
		t.Fatalf("prepare failed: %v", err)
	}
	tools := make([]core.ChatHistoryItem, 0, 8)
	for _, item := range prepared.ChatHistory {
		if item.Message.Role == "tool" {
			tools = append(tools, item)
		}
	}
	if len(tools) != 8 {
		t.Fatalf("tool count = %d, want 8", len(tools))
	}
	for i := 0; i < 3; i++ {
		if tools[i].Message.Content != stream.EVICTION_PLACEHOLDER {
			t.Fatalf("tool %d content = %q", i, tools[i].Message.Content)
		}
	}
	for i := 5; i < 8; i++ {
		if tools[i].Message.Content != strings.Repeat("x", 60_000) {
			t.Fatalf("tool %d content changed", i)
		}
	}
	if prepared.Verdict == nil || prepared.Verdict.State != cache.CachePrefixInvalidated ||
		len(prepared.Verdict.Reasons) == 0 || prepared.Verdict.Reasons[0] != "tool_eviction" {
		t.Fatalf("verdict = %#v", prepared.Verdict)
	}
}

func TestPrepareRoundRequestDefersGrowthOnWarmCacheWhenTailRepayDominates(t *testing.T) {
	cacheGapEnv(t, "1000")
	compaction.NoteRequestSent(nowMillisForTest())
	history := toolHeavyHistory()
	prepared, err := stream.PrepareRoundRequest(context.Background(), evictionOptions(history, fmt.Sprintf("warm-defer-scope-%d", time.Now().UnixNano())))
	if err != nil {
		t.Fatalf("prepare failed: %v", err)
	}
	if len(prepared.ChatHistory) != len(history) {
		t.Fatalf("history changed: %d -> %d", len(history), len(prepared.ChatHistory))
	}
	for i := range history {
		if prepared.ChatHistory[i].Message.Content != history[i].Message.Content {
			t.Fatalf("history[%d] changed", i)
		}
	}
	if prepared.Verdict != nil {
		t.Fatalf("verdict = %#v, want nil", prepared.Verdict)
	}
}

func TestPrepareRoundRequestKeepsAppliedSetStableOnWarmCache(t *testing.T) {
	cacheGapEnv(t, "1000")
	history := toolHeavyHistory()
	compaction.NoteRequestSent(nowMillisForTest() - 60*60_000)
	// 前缀记忆与淘汰形态按作用域存在包级全局里，作用域按次唯一，避免重复运行读到上一轮状态。
	stableScope := fmt.Sprintf("stable-scope-%d", time.Now().UnixNano())
	cold, err := stream.PrepareRoundRequest(context.Background(), evictionOptions(history, stableScope))
	if err != nil {
		t.Fatalf("cold prepare failed: %v", err)
	}
	compaction.NoteRequestSent(nowMillisForTest())
	warm, err := stream.PrepareRoundRequest(context.Background(), evictionOptions(history, stableScope))
	if err != nil {
		t.Fatalf("warm prepare failed: %v", err)
	}
	if len(cold.ChatHistory) != len(warm.ChatHistory) {
		t.Fatalf("lengths differ: %d vs %d", len(cold.ChatHistory), len(warm.ChatHistory))
	}
	for i := range cold.ChatHistory {
		if cold.ChatHistory[i].Message.Content != warm.ChatHistory[i].Message.Content {
			t.Fatalf("message %d differs", i)
		}
	}
}

func TestPrepareRoundRequestSendsSmallHistoriesThroughUntouched(t *testing.T) {
	history := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: "hi"}},
		{Message: core.ChatMessage{Role: "tool", ToolCallID: "t1", Content: "small"}},
	}
	prepared, err := stream.PrepareRoundRequest(context.Background(), evictionOptions(history, "small-scope"))
	if err != nil {
		t.Fatalf("prepare failed: %v", err)
	}
	if len(prepared.ChatHistory) != len(history) {
		t.Fatalf("history length = %d, want %d", len(prepared.ChatHistory), len(history))
	}
	if prepared.Compacted {
		t.Fatal("small history was compacted")
	}
}
