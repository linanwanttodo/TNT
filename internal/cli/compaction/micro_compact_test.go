// 微压缩测试：清空旧工具结果、保留最后一轮、保留配对与持久状态，以及缓存间隔规则。
//
// 来源：extensions/cli/src/compaction/microCompact.test.ts
package compaction

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	corecache "github.com/linanwanttodo/TNT/internal/core/cache"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

func microItem(message core.ChatMessage) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: message}
}

func microToolResult(id, text string) core.ChatHistoryItem {
	return microItem(core.ChatMessage{Role: "tool", ToolCallID: id, Content: text})
}

func microAssistant(text string) core.ChatHistoryItem {
	return microItem(core.ChatMessage{Role: "assistant", Content: text})
}

func microUser(text string) core.ChatHistoryItem {
	return microItem(core.ChatMessage{Role: "user", Content: text})
}

func TestShouldMicroCompactNeedsKnownLastActivity(t *testing.T) {
	if corecompaction.ShouldMicroCompact(corecompaction.ShouldMicroCompactOptions{
		Now:          1000000,
		LastActivity: nil,
		GapMs:        1000,
	}) {
		t.Fatal("unknown last activity must not fire")
	}
}

func TestShouldMicroCompactFiresAtGapAndNotBefore(t *testing.T) {
	zero := int64(0)
	if !corecompaction.ShouldMicroCompact(corecompaction.ShouldMicroCompactOptions{Now: 1000, LastActivity: &zero, GapMs: 1000}) {
		t.Fatal("must fire at the gap")
	}
	if corecompaction.ShouldMicroCompact(corecompaction.ShouldMicroCompactOptions{Now: 999, LastActivity: &zero, GapMs: 1000}) {
		t.Fatal("must not fire a millisecond before")
	}
}

func microTwoTurns() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		microUser("first question"),
		microAssistant("calling a tool"),
		microToolResult("call_1", strings.Repeat("x", 4000)),
		microToolResult("call_2", strings.Repeat("y", 2000)),
		microAssistant("the answer"),
		microUser("second question"),
		microAssistant("working on it"),
	}
}

func TestMicroCompactHistoryClearsOldToolResultsKeepingPairing(t *testing.T) {
	result := corecompaction.MicroCompactHistory(microTwoTurns())
	if result.ClearedResults != 2 {
		t.Fatalf("clearedResults = %d, want 2", result.ClearedResults)
	}
	if result.DroppedChars <= 5000 {
		t.Fatalf("droppedChars = %d, want > 5000", result.DroppedChars)
	}
	cleared := result.History[2].Message
	if cleared.Role != "tool" || cleared.ToolCallID != "call_1" || cleared.Content != corecompaction.CLEARED_TOOL_RESULT_CONTENT {
		t.Fatalf("cleared message = %+v", cleared)
	}
}

func TestMicroCompactHistoryLeavesLastTurnAlone(t *testing.T) {
	history := []core.ChatHistoryItem{
		microUser("first question"),
		microToolResult("call_1", strings.Repeat("x", 1000)),
		microUser("second question"),
		microToolResult("call_2", strings.Repeat("y", 1000)),
		microAssistant("the current answer so far"),
	}
	result := corecompaction.MicroCompactHistory(history)
	if got := result.History[3].Message.Content; got != strings.Repeat("y", 1000) {
		t.Fatalf("last turn result changed: %v", got)
	}
	if got := result.History[1].Message.Content; got != corecompaction.CLEARED_TOOL_RESULT_CONTENT {
		t.Fatalf("old result = %v, want marker", got)
	}
}

func TestMicroCompactHistoryKeepsSingleTurnUntouched(t *testing.T) {
	history := []core.ChatHistoryItem{
		microUser("only question"),
		microToolResult("call_1", strings.Repeat("z", 500)),
	}
	result := corecompaction.MicroCompactHistory(history)
	if result.ClearedResults != 0 {
		t.Fatalf("clearedResults = %d, want 0", result.ClearedResults)
	}
	if got := result.History[1].Message.Content; got != strings.Repeat("z", 500) {
		t.Fatalf("single turn changed: %v", got)
	}
}

func TestMicroCompactHistoryNeverClearsAssistantOrUserText(t *testing.T) {
	long := strings.Repeat("a", 3000)
	result := corecompaction.MicroCompactHistory([]core.ChatHistoryItem{
		microUser("ask"),
		microAssistant(long),
		microToolResult("call_1", long),
		microUser("again"),
	})
	if got := result.History[1].Message.Content; got != long {
		t.Fatalf("assistant text changed")
	}
	if got := result.History[2].Message.Content; got != corecompaction.CLEARED_TOOL_RESULT_CONTENT {
		t.Fatalf("tool result = %v, want marker", got)
	}
}

func TestMicroCompactHistoryDropsArrayToolResultDownToMarker(t *testing.T) {
	result := corecompaction.MicroCompactHistory([]core.ChatHistoryItem{
		microUser("look at this"),
		microItem(core.ChatMessage{
			Role:       "tool",
			ToolCallID: "call_9",
			Content: []any{
				map[string]any{"type": "text", "text": "a screenshot arrived"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}},
			},
		}),
		microUser("next"),
	})
	if got := result.History[1].Message.Content; got != corecompaction.CLEARED_TOOL_RESULT_CONTENT {
		t.Fatalf("array result = %v, want marker", got)
	}
}

func TestMicroCompactHistoryRefusesOrphanToolResult(t *testing.T) {
	orphan := microToolResult("", strings.Repeat("k", 900))
	orphan.Message.ToolCallID = ""
	result := corecompaction.MicroCompactHistory([]core.ChatHistoryItem{
		microUser("ask"),
		orphan,
		microUser("again"),
	})
	if result.ClearedResults != 0 {
		t.Fatalf("clearedResults = %d, want 0", result.ClearedResults)
	}
	if got := result.History[1].Message.Content; got != strings.Repeat("k", 900) {
		t.Fatalf("orphan result changed: %v", got)
	}
}

func TestMicroCompactHistoryClearsPersistedToolCallStatesKeepingCallShape(t *testing.T) {
	assistantWithTool := func(id, text, body string) core.ChatHistoryItem {
		toolCall := core.ToolCall{ID: id, Type: "function", Function: core.ToolCallFunction{Name: "read_file", Arguments: `{"path":"a.txt"}`}}
		return core.ChatHistoryItem{
			Message: core.ChatMessage{
				Role:      "assistant",
				Content:   text,
				ToolCalls: []core.ToolCallDelta{{ID: id, Type: "function", Function: &core.ToolCallFunction{Name: "read_file", Arguments: `{"path":"a.txt"}`}}},
			},
			ContextItems: []core.ContextItemWithID{},
			ToolCallStates: []core.ToolCallState{{
				ToolCallID: id,
				ToolCall:   toolCall,
				Status:     "done",
				ParsedArgs: map[string]any{"path": "a.txt"},
				Output: []core.ContextItem{{
					Content:     body,
					Name:        "Tool Result: read_file",
					Description: "Tool execution result",
				}},
			}},
		}
	}
	history := []core.ChatHistoryItem{
		microUser("first question"),
		assistantWithTool("call_1", "reading", strings.Repeat("x", 4000)),
		microUser("second question"),
		assistantWithTool("call_2", "reading", strings.Repeat("y", 2000)),
	}
	result := corecompaction.MicroCompactHistory(history)
	if result.ClearedResults != 1 {
		t.Fatalf("clearedResults = %d, want 1", result.ClearedResults)
	}
	wantDropped := 4000 - len(corecompaction.CLEARED_TOOL_RESULT_CONTENT)
	if result.DroppedChars != wantDropped {
		t.Fatalf("droppedChars = %d, want %d", result.DroppedChars, wantDropped)
	}
	cleared := result.History[1].ToolCallStates[0]
	if cleared.ToolCallID != "call_1" || cleared.ToolCall != history[1].ToolCallStates[0].ToolCall {
		t.Fatalf("cleared state = %+v", cleared)
	}
	if len(cleared.Output) != 1 || cleared.Output[0].Content != corecompaction.CLEARED_TOOL_RESULT_CONTENT ||
		cleared.Output[0].Name != "Tool Result: read_file" || cleared.Output[0].Description != "Tool execution result" {
		t.Fatalf("cleared output = %+v", cleared.Output)
	}
	if got := result.History[1].Message.Content; got != history[1].Message.Content {
		t.Fatalf("message changed: %v", got)
	}
	if got := result.History[3].ToolCallStates[0].Output[0].Content; got != strings.Repeat("y", 2000) {
		t.Fatalf("current turn result changed")
	}
	if got := history[1].ToolCallStates[0].Output[0].Content; got != strings.Repeat("x", 4000) {
		t.Fatalf("original history mutated")
	}
	if again := corecompaction.MicroCompactHistory(result.History); again.ClearedResults != 0 {
		t.Fatalf("second pass cleared = %d, want 0", again.ClearedResults)
	}
}

func withMicroCompactEnv(t *testing.T) (string, func()) {
	t.Helper()
	keys := []string{"TNT_GLOBAL_DIR", "TNT_TEST_SESSION_ID", "TNT_CACHE_GAP_MS", "TNT_CACHE_RETENTION"}
	saved := map[string]*string{}
	for _, key := range keys {
		if value, ok := os.LookupEnv(key); ok {
			copied := value
			saved[key] = &copied
		} else {
			saved[key] = nil
		}
	}
	dir := t.TempDir()
	_ = os.Setenv("TNT_GLOBAL_DIR", dir)
	_ = os.Setenv("TNT_TEST_SESSION_ID", "gap-session")
	previousSessionID := corecache.CurrentSessionID
	corecache.CurrentSessionID = func() string { return "gap-session" }
	corecompaction.ForgetLastRequest()
	cleanup := func() {
		corecache.CurrentSessionID = previousSessionID
		for key, value := range saved {
			if value == nil {
				_ = os.Unsetenv(key)
			} else {
				_ = os.Setenv(key, *value)
			}
		}
		corecompaction.ForgetLastRequest()
	}
	return dir, cleanup
}

func TestCacheGapDefaultsToOneHourAndEnvOverrides(t *testing.T) {
	_, cleanup := withMicroCompactEnv(t)
	defer cleanup()
	_ = os.Unsetenv("TNT_CACHE_GAP_MS")
	if got := corecompaction.CacheGapMs("", ""); got != corecompaction.DEFAULT_CACHE_GAP_MS {
		t.Fatalf("cacheGapMs = %v, want %d", got, corecompaction.DEFAULT_CACHE_GAP_MS)
	}
	if corecompaction.DEFAULT_CACHE_GAP_MS != 60*60*1000 {
		t.Fatalf("DEFAULT_CACHE_GAP_MS = %d", corecompaction.DEFAULT_CACHE_GAP_MS)
	}
	_ = os.Setenv("TNT_CACHE_GAP_MS", "1000")
	if got := corecompaction.CacheGapMs("", ""); got != 1000 {
		t.Fatalf("cacheGapMs with env = %v, want 1000", got)
	}
}

func TestCacheGapMeasuresResumedSessionFromSessionFileTimestamp(t *testing.T) {
	_, cleanup := withMicroCompactEnv(t)
	defer cleanup()
	_ = os.Setenv("TNT_CACHE_GAP_MS", "1000")
	sessionFile, err := coreutil.GetSessionFilePath("gap-session")
	if err != nil {
		t.Fatalf("GetSessionFilePath: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(sessionFile), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(sessionFile, []byte("{}"), 0o644); err != nil {
		t.Fatalf("write session: %v", err)
	}
	written := time.Now().UnixMilli()
	mtime := time.UnixMilli(written - 5000)
	if err := os.Chtimes(sessionFile, mtime, mtime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if !corecompaction.IsCacheCold(written, "", "") {
		t.Fatal("cache should be cold after gap")
	}
	if corecompaction.IsCacheCold(written-5000+500, "", "") {
		t.Fatal("cache should still be warm before gap")
	}
}

func TestCacheGapTakesProviderCacheLifetime(t *testing.T) {
	_, cleanup := withMicroCompactEnv(t)
	defer cleanup()
	_ = os.Unsetenv("TNT_CACHE_GAP_MS")
	_ = os.Unsetenv("TNT_CACHE_RETENTION")

	if got := corecompaction.DefaultCacheGapMs("deepseek", "deepseek-reasoner"); got != corecompaction.LONG_LIVED_CACHE_GAP_MS {
		t.Fatalf("deepseek-reasoner = %v", got)
	}
	if corecompaction.LONG_LIVED_CACHE_GAP_MS != 24*60*60*1000 {
		t.Fatalf("LONG_LIVED_CACHE_GAP_MS = %d", corecompaction.LONG_LIVED_CACHE_GAP_MS)
	}
	if got := corecompaction.CacheGapMs("deepseek", ""); got != corecompaction.LONG_LIVED_CACHE_GAP_MS {
		t.Fatalf("deepseek = %v", got)
	}
	if got := corecompaction.CacheGapMs("anthropic", "claude-sonnet"); got != corecompaction.DEFAULT_CACHE_GAP_MS {
		t.Fatalf("anthropic = %v", got)
	}
	if got := corecompaction.CacheGapMs("moonshot", "kimi-k3"); got != corecompaction.DEFAULT_CACHE_GAP_MS {
		t.Fatalf("moonshot = %v", got)
	}
	if got := corecompaction.CacheGapMs("gemini", "gemini-4-pro"); got != corecompaction.DEFAULT_CACHE_GAP_MS {
		t.Fatalf("gemini = %v", got)
	}
	if got := corecompaction.CacheGapMs("openai", "gpt-4"); got != 30*60*1000 {
		t.Fatalf("openai gpt-4 = %v", got)
	}
	if got := corecompaction.CacheGapMs("openai", "gpt-5.6-sol"); got != 30*60*1000 {
		t.Fatalf("openai gpt-5.6-sol = %v", got)
	}
	if got := corecompaction.CacheGapMs("ollama", "llama3"); !math.IsInf(got, 1) {
		t.Fatalf("ollama = %v, want +Inf", got)
	}

	_ = os.Setenv("TNT_CACHE_RETENTION", "long")
	if got := corecompaction.CacheGapMs("anthropic", "claude-sonnet"); got != 60*60*1000 {
		t.Fatalf("anthropic long = %v", got)
	}
	if got := corecompaction.CacheGapMs("openai", "gpt-5.6-sol"); got != 12*60*60*1000 {
		t.Fatalf("openai long = %v", got)
	}
	if got := corecompaction.CacheGapMs("deepseek", ""); got != corecompaction.LONG_LIVED_CACHE_GAP_MS {
		t.Fatalf("deepseek long = %v", got)
	}

	_ = os.Setenv("TNT_CACHE_GAP_MS", "1000")
	if got := corecompaction.CacheGapMs("deepseek", ""); got != 1000 {
		t.Fatalf("explicit override = %v, want 1000", got)
	}
}

func TestCacheDoesNotPruneLongLivedCacheAfterSixIdleMinutes(t *testing.T) {
	_, cleanup := withMicroCompactEnv(t)
	defer cleanup()
	_ = os.Unsetenv("TNT_CACHE_GAP_MS")
	now := time.Now().UnixMilli()
	corecompaction.NoteRequestSent(now - 6*60*1000)
	if corecompaction.IsCacheCold(now, "deepseek", "deepseek-chat") {
		t.Fatal("deepseek cache should still be warm")
	}
	if corecompaction.IsCacheCold(now, "anthropic", "claude-sonnet") {
		t.Fatal("one-hour cache should still be warm")
	}
}

func TestCachePrefersProcessLastRequestOnceSent(t *testing.T) {
	_, cleanup := withMicroCompactEnv(t)
	defer cleanup()
	_ = os.Setenv("TNT_CACHE_GAP_MS", "1000")
	sessionFile, err := coreutil.GetSessionFilePath("gap-session")
	if err != nil {
		t.Fatalf("GetSessionFilePath: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(sessionFile), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(sessionFile, []byte("{}"), 0o644); err != nil {
		t.Fatalf("write session: %v", err)
	}
	epoch := time.UnixMilli(0)
	if err := os.Chtimes(sessionFile, epoch, epoch); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	sent := time.Now().UnixMilli()
	corecompaction.NoteRequestSent(sent)
	if corecompaction.IsCacheCold(sent+100, "", "") {
		t.Fatal("cache should be warm just after send")
	}
	if !corecompaction.IsCacheCold(sent+5000, "", "") {
		t.Fatal("cache should be cold after gap")
	}
}
