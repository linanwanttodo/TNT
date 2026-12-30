// 缓存用量/前缀状态/命中下限的轻量自检。
//
// 来源：core/cache/cacheUsage.ts、core/cache/prefixState.ts、core/cache/cacheHitGuard.ts
package cache

import "testing"

func TestSplitCacheTokensInference(t *testing.T) {
	read := 80
	write := 10
	total := 100
	split := SplitCacheTokens(SplitCacheTokensInput{CacheReadTokens: &read, CacheWriteTokens: &write, InputTokens: &total})
	if split == nil || split.UncachedTokens != 10 || split.MissTokens != 20 || split.TotalTokens != 100 {
		t.Fatalf("split = %+v", split)
	}
	if split.HitRate < 0.799 || split.HitRate > 0.801 {
		t.Fatalf("hitRate = %v, want 0.8", split.HitRate)
	}
	uncached := 30
	anthropic := SplitCacheTokens(SplitCacheTokensInput{CacheReadTokens: &read, CacheWriteTokens: &write, InputTokens: &uncached, InputIncludesCache: boolPtr(false)})
	if anthropic == nil || anthropic.TotalTokens != 120 || anthropic.MissTokens != 40 {
		t.Fatalf("anthropic split = %+v", anthropic)
	}
	if SplitCacheTokens(SplitCacheTokensInput{InputTokens: &total}) != nil {
		t.Fatalf("no cache activity must be nil")
	}
}

func boolPtr(v bool) *bool { return &v }

func TestCacheSplitFromUsageShapes(t *testing.T) {
	openAI := CacheSplitFromUsage(map[string]any{
		"prompt_tokens": float64(1000),
		"prompt_tokens_details": map[string]any{
			"cached_tokens": float64(800),
		},
	})
	if openAI == nil || openAI.ReadTokens != 800 || openAI.UncachedTokens != 200 {
		t.Fatalf("openai split = %+v", openAI)
	}
	anthropic := CacheSplitFromUsage(map[string]any{
		"input_tokens":                float64(200),
		"cache_read_input_tokens":     float64(700),
		"cache_creation_input_tokens": float64(100),
	})
	if anthropic == nil || anthropic.TotalTokens != 1000 || anthropic.MissTokens != 300 {
		t.Fatalf("anthropic split = %+v", anthropic)
	}
}

func TestClassifyCachePrefixPassthroughAndInvalidated(t *testing.T) {
	model := "gpt"
	sys := "base"
	extended := "base plus notice"
	previous := RequestHeader{Model: model, SystemMessage: &sys}
	current := RequestHeader{Model: model, SystemMessage: &extended}
	verdict := ClassifyCachePrefix(&previous, current)
	if verdict == nil || verdict.State != CachePrefixPassthrough {
		t.Fatalf("verdict = %+v, want passthrough", verdict)
	}
	moved := RequestHeader{Model: model, SystemMessage: &extended, Temperature: floatPtr(0.5)}
	verdict = ClassifyCachePrefix(&previous, moved)
	if verdict == nil || verdict.State != CachePrefixInvalidated {
		t.Fatalf("verdict = %+v, want invalidated", verdict)
	}
	if len(verdict.Reasons) != 1 || verdict.Reasons[0] != "temperature" {
		t.Fatalf("reasons = %v", verdict.Reasons)
	}
	if ClassifyCachePrefix(nil, previous) != nil {
		t.Fatalf("first request without rewrite must be nil")
	}
}

func floatPtr(v float64) *float64 { return &v }

func TestCacheHitFloor(t *testing.T) {
	bad := "2"
	if CacheHitFloor(&bad) != DefaultCacheHitFloor {
		t.Fatalf("out of range floor must fall back")
	}
	if !MeetsCacheHitFloor([]float64{0.2, 0.98, 0.99, 0.97}) {
		t.Fatalf("tail rounds should clear the floor")
	}
	if MeetsCacheHitFloor([]float64{0.99, 0.5}) {
		t.Fatalf("fewer rounds than the tail is not a pass")
	}
}
