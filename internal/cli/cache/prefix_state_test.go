// 缓存前缀分类与记忆的测试：逐字节相同（full）、只追加（passthrough）、
// 字段移动或历史重写（invalidated），以及哈希与未命中归因。
//
// 来源：extensions/cli/src/cache/prefixState.test.ts
package cache_test

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/cache"
)

func baseHeader() cache.RequestHeader {
	temp := 0.0
	mode := "default"
	system := "base prompt"
	return cache.RequestHeader{
		Model:         "deepseek-chat",
		SystemMessage: &system,
		Tools:         []any{map[string]any{"function": map[string]any{"name": "Read"}}},
		Temperature:   &temp,
		Mode:          &mode,
	}
}

func withHeader(base cache.RequestHeader, mutate func(*cache.RequestHeader)) cache.RequestHeader {
	clone := base
	if base.Tools != nil {
		clone.Tools = append([]any(nil), base.Tools...)
	}
	mutate(&clone)
	return clone
}

func headerWith(base cache.RequestHeader, overrides map[string]any) cache.RequestHeader {
	clone := withHeader(base, func(*cache.RequestHeader) {})
	if model, ok := overrides["model"].(string); ok {
		clone.Model = model
	}
	if system, ok := overrides["systemMessage"].(string); ok {
		clone.SystemMessage = &system
	}
	if tools, ok := overrides["tools"].([]any); ok {
		clone.Tools = tools
	}
	if temp, ok := overrides["temperature"].(float64); ok {
		clone.Temperature = &temp
	}
	if maxTokens, ok := overrides["maxTokens"].(int); ok {
		clone.MaxTokens = &maxTokens
	}
	if mode, ok := overrides["mode"].(string); ok {
		clone.Mode = &mode
	}
	return clone
}

func expectVerdict(t *testing.T, got *cache.CachePrefixVerdict, state cache.CachePrefixState, reasons ...string) {
	t.Helper()
	if got == nil {
		t.Fatalf("verdict = nil, want %s %v", state, reasons)
	}
	if got.State != state {
		t.Errorf("state = %s, want %s", got.State, state)
	}
	wantReasons := reasons
	if wantReasons == nil {
		wantReasons = []string{}
	}
	if got.Reasons == nil {
		got.Reasons = []string{}
	}
	if !reflect.DeepEqual(got.Reasons, wantReasons) {
		t.Errorf("reasons = %v, want %v", got.Reasons, wantReasons)
	}
}

func TestClassifyCachePrefix(t *testing.T) {
	base := baseHeader()

	t.Run("reports no verdict without a previous request", func(t *testing.T) {
		if verdict := cache.ClassifyCachePrefix(nil, base); verdict != nil {
			t.Errorf("verdict = %+v, want nil", *verdict)
		}
	})

	t.Run("calls an identical prefix full", func(t *testing.T) {
		previous := withHeader(base, func(*cache.RequestHeader) {})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, base), cache.CachePrefixFull)
	})

	t.Run("treats an empty tool list as the same as a missing one", func(t *testing.T) {
		previous := headerWith(base, map[string]any{"tools": []any{}})
		current := headerWith(base, map[string]any{})
		current.Tools = nil
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current), cache.CachePrefixFull)
	})

	t.Run("calls a newly appended system update a passthrough", func(t *testing.T) {
		previous := withHeader(base, func(h *cache.RequestHeader) {
			h.SystemMessageUpdates = []string{"rule one"}
		})
		current := withHeader(base, func(h *cache.RequestHeader) {
			h.SystemMessageUpdates = []string{"rule one", "rule two"}
		})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current), cache.CachePrefixPassthrough, "appended:systemMessageUpdates")
	})

	t.Run("calls a newly appended tool a passthrough", func(t *testing.T) {
		previous := withHeader(base, func(*cache.RequestHeader) {})
		current := withHeader(base, func(h *cache.RequestHeader) {
			h.Tools = append(append([]any(nil), h.Tools...), map[string]any{"function": map[string]any{"name": "Edit"}})
		})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current), cache.CachePrefixPassthrough, "appended:tools")
	})

	t.Run("calls a suffix-extended system message a passthrough", func(t *testing.T) {
		previous := headerWith(base, map[string]any{"systemMessage": "base prompt"})
		current := headerWith(base, map[string]any{"systemMessage": "base prompt\n\nagent notice"})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current), cache.CachePrefixPassthrough, "extended:systemMessage")
	})

	t.Run("blames the system message when it shrinks", func(t *testing.T) {
		previous := headerWith(base, map[string]any{"systemMessage": "base prompt\n\nagent notice"})
		current := headerWith(base, map[string]any{"systemMessage": "base prompt"})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current), cache.CachePrefixInvalidated, "systemMessage")
	})

	t.Run("calls a rewritten system message a passthrough while its old bytes still prefix the new ones", func(t *testing.T) {
		previous := withHeader(base, func(*cache.RequestHeader) {})
		current := headerWith(base, map[string]any{"systemMessage": "base prompt v2"})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current), cache.CachePrefixPassthrough, "extended:systemMessage")
	})

	t.Run("blames the tool list when a tool was reordered", func(t *testing.T) {
		twoTools := withHeader(base, func(h *cache.RequestHeader) {
			h.Tools = []any{
				map[string]any{"function": map[string]any{"name": "Read"}},
				map[string]any{"function": map[string]any{"name": "Edit"}},
			}
		})
		reordered := withHeader(base, func(h *cache.RequestHeader) {
			h.Tools = []any{
				map[string]any{"function": map[string]any{"name": "Edit"}},
				map[string]any{"function": map[string]any{"name": "Read"}},
			}
		})
		expectVerdict(t, cache.ClassifyCachePrefix(&twoTools, reordered), cache.CachePrefixInvalidated, "tools")
	})

	t.Run("blames the tool list when a tool was dropped", func(t *testing.T) {
		twoTools := withHeader(base, func(h *cache.RequestHeader) {
			h.Tools = []any{
				map[string]any{"function": map[string]any{"name": "Read"}},
				map[string]any{"function": map[string]any{"name": "Edit"}},
			}
		})
		expectVerdict(t, cache.ClassifyCachePrefix(&twoTools, base), cache.CachePrefixInvalidated, "tools")
	})

	t.Run("does not blame a permission mode the provider never sees", func(t *testing.T) {
		previous := withHeader(base, func(*cache.RequestHeader) {})
		current := headerWith(base, map[string]any{"mode": "plan"})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current), cache.CachePrefixFull)
	})

	t.Run("calls a mode-appended prompt tail a passthrough", func(t *testing.T) {
		previous := withHeader(base, func(*cache.RequestHeader) {})
		current := headerWith(base, map[string]any{
			"mode":          "plan",
			"systemMessage": "base prompt plan rules",
		})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current), cache.CachePrefixPassthrough, "extended:systemMessage")
	})

	t.Run("does not invalidate a prefix because the output budget moved", func(t *testing.T) {
		previous := headerWith(base, map[string]any{"maxTokens": 2048})
		current := headerWith(base, map[string]any{"maxTokens": 1024})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current), cache.CachePrefixFull)
	})

	t.Run("names every field that moved", func(t *testing.T) {
		previous := withHeader(base, func(*cache.RequestHeader) {})
		current := headerWith(base, map[string]any{"model": "deepseek-reasoner", "mode": "plan"})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current), cache.CachePrefixInvalidated, "model")
	})

	t.Run("reports nothing when neither a previous request nor a rewrite exists", func(t *testing.T) {
		if verdict := cache.ClassifyCachePrefix(nil, base, false); verdict != nil {
			t.Errorf("verdict = %+v, want nil", *verdict)
		}
	})

	t.Run("blames a rewritten history even without a previous request", func(t *testing.T) {
		expectVerdict(t, cache.ClassifyCachePrefix(nil, base, true), cache.CachePrefixInvalidated, cache.HISTORY_REWRITTEN)
	})

	t.Run("blames the rewrite on top of an otherwise identical prefix", func(t *testing.T) {
		previous := withHeader(base, func(*cache.RequestHeader) {})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, base, true), cache.CachePrefixInvalidated, cache.HISTORY_REWRITTEN)
	})

	t.Run("keeps both reasons when the prefix moved and the history was rewritten", func(t *testing.T) {
		previous := withHeader(base, func(*cache.RequestHeader) {})
		current := headerWith(base, map[string]any{"systemMessage": "base prompt more"})
		expectVerdict(t, cache.ClassifyCachePrefix(&previous, current, true), cache.CachePrefixInvalidated, "extended:systemMessage", cache.HISTORY_REWRITTEN)
	})
}

func TestSerializeCachePrefix(t *testing.T) {
	t.Run("keeps nested tool fields instead of collapsing them", func(t *testing.T) {
		read := cache.SerializeCachePrefix(cache.RequestHeader{
			Model: "m",
			Tools: []any{map[string]any{"function": map[string]any{"name": "Read"}}},
		})
		edit := cache.SerializeCachePrefix(cache.RequestHeader{
			Model: "m",
			Tools: []any{map[string]any{"function": map[string]any{"name": "Edit"}}},
		})
		if read == edit {
			t.Errorf("read = edit = %s, want different serializations", read)
		}
	})

	t.Run("is stable for the same prefix built twice", func(t *testing.T) {
		base := baseHeader()
		first := cache.SerializeCachePrefix(base)
		second := cache.SerializeCachePrefix(withHeader(base, func(*cache.RequestHeader) {}))
		if first != second {
			t.Errorf("first = %s, second = %s", first, second)
		}
	})
}

func TestCachePrefixKeys(t *testing.T) {
	t.Run("gives stable short hashes for the prefix and its halves", func(t *testing.T) {
		base := baseHeader()
		first := cache.ComputeCachePrefixKeys(base)
		second := cache.ComputeCachePrefixKeys(withHeader(base, func(*cache.RequestHeader) {}))
		if first != second {
			t.Errorf("first = %+v, second = %+v", first, second)
		}
		if len(first.Prefix) != 12 || len(first.System) != 12 || len(first.Tools) != 12 {
			t.Errorf("hash lengths = %d/%d/%d, want 12", len(first.Prefix), len(first.System), len(first.Tools))
		}
	})

	t.Run("changes the system hash only when the system block moved", func(t *testing.T) {
		base := baseHeader()
		before := cache.ComputeCachePrefixKeys(base)
		after := cache.ComputeCachePrefixKeys(headerWith(base, map[string]any{"tools": []any{map[string]any{"function": map[string]any{"name": "Edit"}}}}))
		if after.System != before.System {
			t.Errorf("system hash changed: %s -> %s", before.System, after.System)
		}
		if after.Tools == before.Tools {
			t.Errorf("tools hash unchanged: %s", before.Tools)
		}
	})
}

func TestCachePrefixMemory(t *testing.T) {
	t.Run("returns what was remembered for a scope", func(t *testing.T) {
		cache.ForgetCachePrefixes()
		base := baseHeader()
		scope := "tnt-a"
		cache.RememberCachePrefix(&scope, base)
		got := cache.RecallCachePrefix(&scope)
		if got == nil || got.Model != base.Model {
			t.Errorf("recalled = %+v, want base", got)
		}
	})

	t.Run("keeps scopes apart", func(t *testing.T) {
		cache.ForgetCachePrefixes()
		scopeA, scopeB := "tnt-a", "tnt-b"
		cache.RememberCachePrefix(&scopeA, baseHeader())
		if got := cache.RecallCachePrefix(&scopeB); got != nil {
			t.Errorf("scope-b = %+v, want nil", *got)
		}
	})

	t.Run("shares one slot for a missing scope", func(t *testing.T) {
		cache.ForgetCachePrefixes()
		base := baseHeader()
		cache.RememberCachePrefix(nil, base)
		got := cache.RecallCachePrefix(nil)
		if got == nil || got.Model != base.Model {
			t.Errorf("recalled = %+v, want base", got)
		}
	})
}

func TestAttributeCacheMiss(t *testing.T) {
	longEnough := cache.MIN_CACHEABLE_PREFIX_TOKENS

	t.Run("says nothing when the cache was read", func(t *testing.T) {
		owner := cache.AttributeCacheMiss(cache.AttributeCacheMissOptions{
			Verdict:         &cache.CachePrefixVerdict{State: cache.CachePrefixFull, Reasons: []string{}},
			CacheReadTokens: 400,
			InputTokens:     2000,
		})
		if owner != nil {
			t.Errorf("owner = %s, want nil", *owner)
		}
	})

	t.Run("says nothing below the cacheable prefix length", func(t *testing.T) {
		owner := cache.AttributeCacheMiss(cache.AttributeCacheMissOptions{
			Verdict:         &cache.CachePrefixVerdict{State: cache.CachePrefixFull, Reasons: []string{}},
			CacheReadTokens: 0,
			InputTokens:     longEnough - 1,
		})
		if owner != nil {
			t.Errorf("owner = %s, want nil", *owner)
		}
	})

	t.Run("says nothing without a verdict", func(t *testing.T) {
		owner := cache.AttributeCacheMiss(cache.AttributeCacheMissOptions{
			CacheReadTokens: 0,
			InputTokens:     5000,
		})
		if owner != nil {
			t.Errorf("owner = %s, want nil", *owner)
		}
	})

	t.Run("keeps the labels for a first request and a compaction request apart", func(t *testing.T) {
		if cache.COLD_PREFIX_STATE != "cold" {
			t.Errorf("COLD_PREFIX_STATE = %q, want cold", cache.COLD_PREFIX_STATE)
		}
		if cache.COMPACTION_PREFIX_STATE != "compaction" {
			t.Errorf("COMPACTION_PREFIX_STATE = %q, want compaction", cache.COMPACTION_PREFIX_STATE)
		}
	})

	t.Run("blames the provider for a miss on an identical prefix", func(t *testing.T) {
		owner := cache.AttributeCacheMiss(cache.AttributeCacheMissOptions{
			Verdict:         &cache.CachePrefixVerdict{State: cache.CachePrefixFull, Reasons: []string{}},
			CacheReadTokens: 0,
			InputTokens:     longEnough,
		})
		if owner == nil || *owner != cache.CacheMissProvider {
			t.Fatalf("owner = %v, want provider", owner)
		}
	})

	t.Run("blames the prefix when it was invalidated", func(t *testing.T) {
		owner := cache.AttributeCacheMiss(cache.AttributeCacheMissOptions{
			Verdict:         &cache.CachePrefixVerdict{State: cache.CachePrefixInvalidated, Reasons: []string{"systemMessage"}},
			CacheReadTokens: 0,
			InputTokens:     longEnough,
		})
		if owner == nil || *owner != cache.CacheMissPrefix {
			t.Fatalf("owner = %v, want prefix", owner)
		}
	})
}
