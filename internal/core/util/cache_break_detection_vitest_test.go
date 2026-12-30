// 提示缓存失效检测测试。
// 来源：core/util/cacheBreakDetection.vitest.ts
package util

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func fingerprintTool(name, description string) core.Tool {
	return core.Tool{
		Type:         "function",
		DisplayTitle: name,
		Readonly:     true,
		Group:        "test",
		Function: core.ToolFunction{
			Name:        name,
			Description: description,
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

var fingerprintSystem = []core.ChatMessage{
	{Role: "system", Content: "You are a helpful assistant."},
	{Role: "user", Content: "hello"},
}

func resetCacheFingerprintStore() {
	cacheFingerprintMu.Lock()
	cacheFingerprints = make(map[string]CacheFingerprint)
	cacheFingerprintOrder.Init()
	cacheFingerprintMu.Unlock()
}

func TestHashString(t *testing.T) {
	t.Run("is stable and sensitive to content", func(t *testing.T) {
		if HashString("abc") != HashString("abc") {
			t.Error("hash should be stable")
		}
		if HashString("abc") == HashString("abd") {
			t.Error("hash should differ for different content")
		}
	})
}

func TestBuildCacheFingerprint(t *testing.T) {
	t.Run("ignores the user messages that change every turn", func(t *testing.T) {
		tools := []core.Tool{fingerprintTool("read_file", "read a file")}
		first := BuildCacheFingerprint(fingerprintSystem, tools, "gpt-4")
		extended := append(append([]core.ChatMessage(nil), fingerprintSystem...), core.ChatMessage{Role: "user", Content: "a new question"})
		second := BuildCacheFingerprint(extended, tools, "gpt-4")
		if second.SystemHash != first.SystemHash {
			t.Error("systemHash should ignore user messages")
		}
		if second.ToolsHash != first.ToolsHash {
			t.Error("toolsHash should not change")
		}
	})
}

func TestDetectCacheBreak(t *testing.T) {
	tools := []core.Tool{fingerprintTool("read_file", "read a file")}

	t.Run("reports no break when nothing changed", func(t *testing.T) {
		previous := BuildCacheFingerprint(fingerprintSystem, tools, "gpt-4")
		current := BuildCacheFingerprint(fingerprintSystem, tools, "gpt-4")
		if got := DetectCacheBreak(&previous, current); got != nil {
			t.Errorf("DetectCacheBreak = %+v, want nil", got)
		}
	})

	t.Run("has nothing to compare against on the first request", func(t *testing.T) {
		current := BuildCacheFingerprint(fingerprintSystem, tools, "gpt-4")
		if got := DetectCacheBreak(nil, current); got != nil {
			t.Errorf("DetectCacheBreak(nil, ...) = %+v, want nil", got)
		}
	})

	t.Run("detects a system prompt change", func(t *testing.T) {
		previous := BuildCacheFingerprint(fingerprintSystem, tools, "gpt-4")
		current := BuildCacheFingerprint([]core.ChatMessage{{Role: "system", Content: "Different instructions."}}, tools, "gpt-4")
		got := DetectCacheBreak(&previous, current)
		if got == nil || got.Reason != CacheBreakSystemPrompt {
			t.Errorf("break = %+v, want system_prompt", got)
		}
	})

	t.Run("detects a model change", func(t *testing.T) {
		previous := BuildCacheFingerprint(fingerprintSystem, tools, "gpt-4")
		current := BuildCacheFingerprint(fingerprintSystem, tools, "gpt-4o")
		got := DetectCacheBreak(&previous, current)
		if got == nil || got.Reason != CacheBreakModel {
			t.Errorf("break = %+v, want model", got)
		}
	})

	t.Run("names the tool whose definition changed", func(t *testing.T) {
		previous := BuildCacheFingerprint(fingerprintSystem, []core.Tool{
			fingerprintTool("read_file", "read a file"),
			fingerprintTool("grep", "search files"),
		}, "gpt-4")
		current := BuildCacheFingerprint(fingerprintSystem, []core.Tool{
			fingerprintTool("read_file", "read a file"),
			fingerprintTool("grep", "search many files"),
		}, "gpt-4")
		got := DetectCacheBreak(&previous, current)
		if got == nil || got.Reason != CacheBreakTools || !reflect.DeepEqual(got.ChangedTools, []string{"grep"}) {
			t.Errorf("break = %+v, want tools with [grep]", got)
		}
	})

	t.Run("detects a tool added or removed", func(t *testing.T) {
		previous := BuildCacheFingerprint(fingerprintSystem, []core.Tool{fingerprintTool("read_file", "x")}, "gpt-4")
		current := BuildCacheFingerprint(fingerprintSystem, []core.Tool{
			fingerprintTool("read_file", "x"),
			fingerprintTool("grep", "y"),
		}, "gpt-4")
		got := DetectCacheBreak(&previous, current)
		if got == nil || got.Reason != CacheBreakTools {
			t.Errorf("break = %+v, want tools", got)
		}
	})
}

func TestPerConversationFingerprintStore(t *testing.T) {
	tools := []core.Tool{fingerprintTool("read_file", "read a file")}

	t.Run("keys the conversation by the resolved model and its opening user message", func(t *testing.T) {
		otherOpener := []core.ChatMessage{
			{Role: "system", Content: "You are a helpful assistant."},
			{Role: "user", Content: "a different opening question"},
		}
		if CacheBreakConversationKey(fingerprintSystem, "gpt-4") != CacheBreakConversationKey(fingerprintSystem, "gpt-4") {
			t.Error("same conversation should have the same key")
		}
		if CacheBreakConversationKey(fingerprintSystem, "gpt-4") == CacheBreakConversationKey(fingerprintSystem, "gpt-4o") {
			t.Error("different models should have different keys")
		}
		if CacheBreakConversationKey(fingerprintSystem, "gpt-4") == CacheBreakConversationKey(otherOpener, "gpt-4") {
			t.Error("different openers should have different keys")
		}
	})

	t.Run("keeps conversations of the same model from reporting each other's changes", func(t *testing.T) {
		resetCacheFingerprintStore()
		otherOpener := []core.ChatMessage{
			{Role: "system", Content: "Other instructions."},
			{Role: "user", Content: "a different opening question"},
		}
		firstKey := CacheBreakConversationKey(fingerprintSystem, "gpt-4")
		secondKey := CacheBreakConversationKey(otherOpener, "gpt-4")

		if got := CompareStoredCacheFingerprint(firstKey, BuildCacheFingerprint(fingerprintSystem, tools, "gpt-4")); got != nil {
			t.Errorf("first conversation break = %+v, want nil", got)
		}
		if got := CompareStoredCacheFingerprint(secondKey, BuildCacheFingerprint(otherOpener, tools, "gpt-4")); got != nil {
			t.Errorf("second conversation break = %+v, want nil", got)
		}
		got := CompareStoredCacheFingerprint(firstKey, BuildCacheFingerprint(fingerprintSystem, []core.Tool{fingerprintTool("grep", "search")}, "gpt-4"))
		if got == nil || got.Reason != CacheBreakTools || !reflect.DeepEqual(got.ChangedTools, []string{"grep"}) {
			t.Errorf("continuation break = %+v, want tools [grep]", got)
		}
	})

	t.Run("evicts the oldest conversation once the store is full", func(t *testing.T) {
		resetCacheFingerprintStore()
		fingerprint := BuildCacheFingerprint(fingerprintSystem, tools, "gpt-4")
		for i := 0; i < 200; i++ {
			CompareStoredCacheFingerprint(fmt.Sprintf("model:%d", i), fingerprint)
		}
		changed := BuildCacheFingerprint(fingerprintSystem, []core.Tool{fingerprintTool("grep", "search")}, "gpt-4")
		if got := CompareStoredCacheFingerprint("model:0", changed); got != nil {
			t.Errorf("evicted key break = %+v, want nil", got)
		}
		got := CompareStoredCacheFingerprint("model:199", changed)
		if got == nil || got.Reason != CacheBreakTools || !reflect.DeepEqual(got.ChangedTools, []string{"grep"}) {
			t.Errorf("stored key break = %+v, want tools [grep]", got)
		}
	})
}
