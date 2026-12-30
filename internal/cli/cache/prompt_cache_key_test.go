// 提示缓存 key 的测试：顶层会话用自己的 id，委派运行共享父会话的 key，
// 没有会话时没有 key。
//
// 来源：extensions/cli/src/cache/promptCacheKey.test.ts
package cache_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/cache"
)

func TestPromptCacheKeyForSession(t *testing.T) {
	t.Run("keys a top-level conversation by its own session", func(t *testing.T) {
		if got := cache.PromptCacheKeyForSession("abc", ""); got != "tnt-abc" {
			t.Errorf("key = %q, want tnt-abc", got)
		}
	})

	t.Run("makes a delegated run share its parent's cache", func(t *testing.T) {
		if got := cache.PromptCacheKeyForSession("abc:1", "abc"); got != "tnt-abc" {
			t.Errorf("key = %q, want tnt-abc", got)
		}
	})
}

func TestCurrentPromptCacheKeyWithoutSession(t *testing.T) {
	// TS 里整个 core/session 模块被 mock 成抛错；Go 的 no-session 状态由空钩子表达。
	originalHosted := cache.CurrentHostedPromptCacheKey
	originalSessions := cache.CurrentSessionIDs
	cache.CurrentHostedPromptCacheKey = func() string { return "" }
	cache.CurrentSessionIDs = func() (string, string, bool) { return "", "", false }
	t.Cleanup(func() {
		cache.CurrentHostedPromptCacheKey = originalHosted
		cache.CurrentSessionIDs = originalSessions
	})
	if got := cache.CurrentPromptCacheKey(); got != nil {
		t.Errorf("CurrentPromptCacheKey() = %q, want nil", *got)
	}
}
