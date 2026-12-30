// Fetch 缓存（TTL、LRU 淘汰）测试。
//
// 来源：core/tools/fetchCache.vitest.ts
package tools

import (
	"strconv"
	"testing"
)

func TestFetchCache(t *testing.T) {
	t.Run("serves a page it saw a moment ago", func(t *testing.T) {
		ClearFetchCache()
		RememberFetch("https://example.com", "body", 1_000)
		if got := CachedFetch("https://example.com", 1_500); got != "body" {
			t.Fatalf("expected cached body, got %q", got)
		}
	})

	t.Run("forgets a page once its window has passed", func(t *testing.T) {
		ClearFetchCache()
		RememberFetch("https://example.com", "body", 1_000)
		// 边界即工具文案承诺的十分钟。
		if got := CachedFetch("https://example.com", 1_000+FetchCacheTTLMs); got != "" {
			t.Fatalf("expected expired entry, got %q", got)
		}
	})

	t.Run("keeps the cache bounded, dropping the least recently used page", func(t *testing.T) {
		ClearFetchCache()
		RememberFetch("https://example.com/keep", "keep", 1_000)
		for i := 0; i < 49; i++ {
			RememberFetch("https://example.com/"+strconv.Itoa(i), "body "+strconv.Itoa(i), 1_000)
		}
		// 满 50 条，keep 最旧；读一次后它变最新，下一次插入淘汰的是没人再读的条目。
		if got := CachedFetch("https://example.com/keep", 1_001); got != "keep" {
			t.Fatalf("expected keep, got %q", got)
		}

		RememberFetch("https://example.com/new", "new", 1_001)

		if got := CachedFetch("https://example.com/new", 1_002); got != "new" {
			t.Fatalf("expected new, got %q", got)
		}
		if got := CachedFetch("https://example.com/keep", 1_002); got != "keep" {
			t.Fatalf("expected keep, got %q", got)
		}
		if got := CachedFetch("https://example.com/0", 1_002); got != "" {
			t.Fatalf("expected /0 evicted, got %q", got)
		}
	})
}
