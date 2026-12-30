// 提示缓存用量拆分：把 provider 上报的输入 token 拆成缓存读、缓存写、未缓存三段，
// 并算出命中率（缓存写算 miss）。
//
// 来源：core/cache/cacheUsage.ts
package cache

import (
	"encoding/json"
	"math"
)

// CacheTokenSplit 是一次请求输入 token 的三段拆分。
type CacheTokenSplit struct {
	// ReadTokens 是 provider 从提示缓存直接读取的输入。
	ReadTokens int
	// WriteTokens 是本次请求写入缓存的输入。
	WriteTokens int
	// UncachedTokens 是未命中缓存被重新处理的输入。
	UncachedTokens int
	// TotalTokens = ReadTokens + WriteTokens + UncachedTokens。
	TotalTokens int
	// MissTokens = WriteTokens + UncachedTokens。
	MissTokens int
	// HitRate = ReadTokens / TotalTokens，范围 0..1。
	HitRate float64
}

// CacheHitRateFromTotal 计算输入总数已是计费总量的轮次的命中率（归一化 OpenAI 形状）。
// 读取数大于上报总数属于取整/漏报，不产生大于 1 的比率。
func CacheHitRateFromTotal(totalInputTokens, cacheReadTokens int, cacheWriteTokens ...int) float64 {
	read := max(0, cacheReadTokens)
	write := 0
	if len(cacheWriteTokens) > 0 {
		write = max(0, cacheWriteTokens[0])
	}
	total := max(max(0, totalInputTokens), read+write)
	if total <= 0 {
		return 0
	}
	return math.Min(1, float64(read)/float64(total))
}

// SplitCacheTokensInput 是 SplitCacheTokens 的入参；指针字段区分未提供与 0。
type SplitCacheTokensInput struct {
	CacheReadTokens    *int
	CacheWriteTokens   *int
	InputTokens        *int
	InputIncludesCache *bool
}

// SplitCacheTokens 把输入计数和缓存切片拆成三段。
// InputIncludesCache 未指定时推断：计数覆盖两段缓存即视为总量，否则视为未缓存余量。
func SplitCacheTokens(input SplitCacheTokensInput) *CacheTokenSplit {
	read := 0
	if input.CacheReadTokens != nil {
		read = max(0, *input.CacheReadTokens)
	}
	write := 0
	if input.CacheWriteTokens != nil {
		write = max(0, *input.CacheWriteTokens)
	}
	if read <= 0 && write <= 0 {
		return nil
	}
	if input.InputTokens == nil {
		return nil
	}
	reported := max(0, *input.InputTokens)
	cacheTotal := read + write
	includes := reported >= cacheTotal
	if input.InputIncludesCache != nil {
		includes = *input.InputIncludesCache
	}
	uncached := reported
	if includes {
		uncached = max(0, reported-cacheTotal)
	}
	total := read + write + uncached
	if total <= 0 {
		return nil
	}
	return &CacheTokenSplit{
		ReadTokens:     read,
		WriteTokens:    write,
		UncachedTokens: uncached,
		TotalTokens:    total,
		MissTokens:     write + uncached,
		HitRate:        math.Min(1, float64(read)/float64(total)),
	}
}

// numberValue 读取一个有限的非负数值；其它类型返回 false。
func numberValue(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		if !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
			return v, true
		}
	case float32:
		f := float64(v)
		if !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0 {
			return f, true
		}
	case int:
		if v >= 0 {
			return float64(v), true
		}
	case int64:
		if v >= 0 {
			return float64(v), true
		}
	case json.Number:
		f, err := v.Float64()
		if err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0 {
			return f, true
		}
	}
	return 0, false
}

func objectField(raw map[string]any, key string) (any, bool) {
	if raw == nil {
		return nil, false
	}
	v, ok := raw[key]
	return v, ok
}

func firstCountFromObject(raw map[string]any, keys ...string) (int, bool) {
	for _, key := range keys {
		if value, ok := objectField(raw, key); ok {
			if parsed, ok := numberValue(value); ok {
				return int(parsed), true
			}
		}
	}
	return 0, false
}

func asMap(value any) map[string]any {
	if m, ok := value.(map[string]any); ok {
		return m
	}
	// 兼容以结构体形式传入的 usage：走一次 JSON 往返。
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return nil
	}
	return decoded
}

// CacheSplitFromUsage 从 provider usage 负载（多种字段拼写）解析缓存拆分：
// 归一化 OpenAI 形状、Anthropic 原始流式 usage、AI SDK camelCase、会话存储累计总量。
func CacheSplitFromUsage(usage any) *CacheTokenSplit {
	if usage == nil {
		return nil
	}
	raw := asMap(usage)
	if raw == nil {
		return nil
	}
	var details map[string]any
	for _, key := range []string{"prompt_tokens_details", "promptTokensDetails", "input_tokens_details", "inputTokenDetails"} {
		if value, ok := raw[key]; ok {
			if m, ok := value.(map[string]any); ok {
				details = m
				break
			}
		}
	}
	if details == nil {
		details = map[string]any{}
	}
	read, hasRead := firstCountFromObject(details,
		"cache_read_tokens",
		"cached_tokens",
		"cachedTokens",
		"cacheReadTokens",
		"cached_input_tokens",
	)
	if !hasRead {
		read, _ = firstCountFromObject(raw,
			"cache_read_input_tokens",
			"cache_read_tokens",
			"cached_tokens",
			"cacheReadTokens",
			"cachedContentTokenCount",
			"prompt_cache_hit_tokens",
		)
	}
	write, hasWrite := firstCountFromObject(details,
		"cache_write_tokens",
		"cache_creation_tokens",
		"cacheWriteTokens",
	)
	if !hasWrite {
		write, _ = firstCountFromObject(raw,
			"cache_creation_input_tokens",
			"cache_write_tokens",
			"cache_creation_tokens",
			"cacheWriteTokens",
		)
	}

	prompt, hasPrompt := firstCountFromObject(raw, "prompt_tokens", "promptTokens", "inputTokens")
	if hasPrompt {
		return SplitCacheTokens(SplitCacheTokensInput{
			CacheReadTokens:  &read,
			CacheWriteTokens: &write,
			InputTokens:      &prompt,
		})
	}
	// Anthropic 原始流式 usage 把 input_tokens 命名为未缓存余量，缓存切片并列上报。
	uncached, hasUncached := firstCountFromObject(raw, "input_tokens", "uncached_input_tokens", "uncachedInputTokens")
	if hasUncached {
		includes := false
		return SplitCacheTokens(SplitCacheTokensInput{
			CacheReadTokens:    &read,
			CacheWriteTokens:   &write,
			InputTokens:        &uncached,
			InputIncludesCache: &includes,
		})
	}
	return nil
}
