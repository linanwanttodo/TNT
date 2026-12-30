// 一个进程里服务两段对话时，每轮都取到本段对话的缓存 key，互不串台。
//
// 来源：extensions/cli/src/cache/promptCacheKey.sessionIsolation.test.ts
//
// 移植说明：TS 用 runWithEngineServices 注入宿主会话；Go 侧宿主会话通过
// core/cache 暴露的 CurrentHostedPromptCacheKey / CurrentSessionIDs 钩子注入，
// 这里用同一钩子验证同样的隔离行为。
package cache_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/cache"
)

func TestPromptCacheKeySessionIsolation(t *testing.T) {
	originalHosted := cache.CurrentHostedPromptCacheKey
	originalSessions := cache.CurrentSessionIDs
	t.Cleanup(func() {
		cache.CurrentHostedPromptCacheKey = originalHosted
		cache.CurrentSessionIDs = originalSessions
	})

	// 宿主进程同时提供这两段对话，每轮由钩子说出自己属于哪一段。
	keyFor := func(sessionID string) string {
		cache.CurrentHostedPromptCacheKey = func() string { return sessionID }
		got := cache.CurrentPromptCacheKey()
		if got == nil {
			t.Fatalf("CurrentPromptCacheKey() = nil for session %q", sessionID)
		}
		return *got
	}

	if keyA := keyFor("cache-session-a"); keyA != "cache-session-a" {
		t.Errorf("keyA = %q, want cache-session-a", keyA)
	}
	if keyB := keyFor("cache-session-b"); keyB != "cache-session-b" {
		t.Errorf("keyB = %q, want cache-session-b", keyB)
	}
}
