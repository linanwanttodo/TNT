// 最近一次请求缓存状态的测试：记录、按作用域隔离、状态栏文案与缺失标签回退。
//
// 来源：extensions/cli/src/cache/lastRequestCacheState.test.ts
package cache_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/cache"
)

func stateLabels() cache.CacheStateLabels {
	return cache.CacheStateLabels{
		States: map[cache.CachePrefixState]string{
			cache.CachePrefixFull:        "cached",
			cache.CachePrefixPassthrough: "extended",
			cache.CachePrefixInvalidated: "moved",
		},
		Prefix: "Prefix",
	}
}

func TestLastRequestCacheState(t *testing.T) {
	// TS 的 beforeEach 在每个用例前清空记录。
	reset := func() { cache.ForgetLastRequestCacheState(nil) }

	t.Run("holds what it was given and gives it back", func(t *testing.T) {
		reset()
		cache.RememberLastRequestCacheState(cache.LastRequestCacheState{
			State:      cache.CachePrefixInvalidated,
			Reasons:    []string{"systemMessage"},
			HitRate:    0.2,
			ReportPath: "/tmp/cache-breaks/session/one.json",
		}, nil)

		got := cache.GetLastRequestCacheState(nil)
		if got == nil {
			t.Fatal("GetLastRequestCacheState() = nil")
		}
		if got.State != cache.CachePrefixInvalidated || len(got.Reasons) != 1 || got.Reasons[0] != "systemMessage" ||
			got.HitRate != 0.2 || got.ReportPath != "/tmp/cache-breaks/session/one.json" {
			t.Errorf("state = %+v", *got)
		}
	})

	t.Run("keeps each prompt cache key's last state apart", func(t *testing.T) {
		reset()
		keyA, keyB, missing := "key-a", "key-b", "missing"
		cache.RememberLastRequestCacheState(cache.LastRequestCacheState{
			State:   cache.CachePrefixInvalidated,
			Reasons: []string{"tools"},
			HitRate: 0.1,
		}, &keyA)
		cache.RememberLastRequestCacheState(cache.LastRequestCacheState{
			State:   cache.CachePrefixFull,
			Reasons: []string{},
			HitRate: 0.9,
		}, &keyB)

		gotA := cache.GetLastRequestCacheState(&keyA)
		if gotA == nil || gotA.State != cache.CachePrefixInvalidated || len(gotA.Reasons) != 1 ||
			gotA.Reasons[0] != "tools" || gotA.HitRate != 0.1 {
			t.Errorf("key-a = %+v", gotA)
		}
		if gotB := cache.GetLastRequestCacheState(&keyB); gotB == nil || gotB.State != cache.CachePrefixFull {
			t.Errorf("key-b = %+v", gotB)
		}
		if got := cache.GetLastRequestCacheState(&missing); got != nil {
			t.Errorf("missing = %+v, want nil", *got)
		}
	})

	t.Run("says nothing while the prefix holds", func(t *testing.T) {
		reset()
		cache.RememberLastRequestCacheState(cache.LastRequestCacheState{
			State:   cache.CachePrefixFull,
			Reasons: []string{},
			HitRate: 0.95,
		}, nil)
		if text := cache.CacheStateText(cache.GetLastRequestCacheState(nil), stateLabels()); text != nil {
			t.Errorf("text = %q, want nil", *text)
		}
	})

	t.Run("names the state and the fields that moved when it does not", func(t *testing.T) {
		reset()
		cache.RememberLastRequestCacheState(cache.LastRequestCacheState{
			State:   cache.CachePrefixInvalidated,
			Reasons: []string{"tools", "systemMessage"},
			HitRate: 0.1,
		}, nil)
		text := cache.CacheStateText(cache.GetLastRequestCacheState(nil), stateLabels())
		if text == nil || *text != "Prefix moved: tools, systemMessage" {
			t.Errorf("text = %v, want Prefix moved: tools, systemMessage", text)
		}
	})

	t.Run("names an extension as one, without reasons to list", func(t *testing.T) {
		reset()
		cache.RememberLastRequestCacheState(cache.LastRequestCacheState{
			State:   cache.CachePrefixPassthrough,
			Reasons: []string{"appended:tools"},
			HitRate: 0.8,
		}, nil)
		text := cache.CacheStateText(cache.GetLastRequestCacheState(nil), stateLabels())
		if text == nil || *text != "Prefix extended: appended:tools" {
			t.Errorf("text = %v, want Prefix extended: appended:tools", text)
		}
	})

	t.Run("says nothing before any request has run", func(t *testing.T) {
		reset()
		cache.ForgetLastRequestCacheState(nil)
		if got := cache.GetLastRequestCacheState(nil); got != nil {
			t.Errorf("state = %+v, want nil", *got)
		}
		if text := cache.CacheStateText(cache.GetLastRequestCacheState(nil), stateLabels()); text != nil {
			t.Errorf("text = %q, want nil", *text)
		}
	})

	t.Run("falls back to the raw state when a label is missing", func(t *testing.T) {
		reset()
		cache.RememberLastRequestCacheState(cache.LastRequestCacheState{
			State:   cache.CachePrefixPassthrough,
			Reasons: []string{},
			HitRate: 0.5,
		}, nil)
		labels := cache.CacheStateLabels{
			States: map[cache.CachePrefixState]string{cache.CachePrefixFull: "cached"},
			Prefix: "Prefix",
		}
		text := cache.CacheStateText(cache.GetLastRequestCacheState(nil), labels)
		if text == nil || *text != "Prefix passthrough" {
			t.Errorf("text = %v, want Prefix passthrough", text)
		}
	})
}
