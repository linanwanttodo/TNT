// Package apis 移植 openai-adapters 的各家 LLM 适配器与提示缓存策略。
//
// 本文件：各 provider 的提示缓存（prompt cache）触达方式与存活时长策略。
// 来源：packages/openai-adapters/src/apis/cachePolicy.ts
package apis

import (
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// CacheRetention 是用户请求的缓存保留档位。
type CacheRetention string

// CacheMode 是 provider 的缓存模式。
type CacheMode string

const (
	CacheRetentionShort CacheRetention = "short"
	CacheRetentionLong  CacheRetention = "long"
	CacheRetentionNone  CacheRetention = "none"

	CacheModeExplicit CacheMode = "explicit"
	CacheModeImplicit CacheMode = "implicit"
	CacheModeNone     CacheMode = "none"
)

// CachePolicy 描述某次请求选定的缓存策略。
type CachePolicy struct {
	Retention CacheRetention
	Mode      CacheMode
	// TtlMs 是本次请求选定的 provider 侧存活时长；无缓存时为 0。
	TtlMs int64
	// RequestedTtlMs 是用户请求的时长（未经 provider 档位钳制）。
	RequestedTtlMs int64
	// TtlOptionsMs 是 provider 提供的档位，从短到长。
	TtlOptionsMs []int64
	// MaxBreakpoints 是 provider 可读取的缓存标记数；隐式缓存为 0。
	MaxBreakpoints int
	// MinTokens 是 provider 愿意缓存的最短前缀。
	MinTokens int
	// SupportsLongRetention 表示该 provider 是否存在比最短档更长的档位。
	SupportsLongRetention bool
}

// CachePolicyOptions 是 ResolveCachePolicy 的显式覆盖项；零值表示未设置。
type CachePolicyOptions struct {
	Retention CacheRetention
	TtlMs     int64
}

const (
	// CacheRetentionEnv 是保留档位环境变量名。
	CacheRetentionEnv = "TNT_CACHE_RETENTION"
	// CacheTtlMsEnv 是毫秒 TTL 环境变量名。
	CacheTtlMsEnv = "TNT_CACHE_TTL_MS"
	// CacheTtlEnv 是带单位 TTL 环境变量名。
	CacheTtlEnv = "TNT_CACHE_TTL"
)

const (
	minuteMs = 60 * 1000
	hourMs   = 60 * minuteMs
)

// DefaultCacheTtlMs 是用户未配置时默认请求的缓存时长。
const DefaultCacheTtlMs int64 = hourMs

const (
	fiveMinutesMs = 5 * minuteMs
	deepseekTtlMs = 24 * hourMs
)

var cacheTtlPattern = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*(ms|s|m|h|d)?$`)

// ParseCacheTtlMs 解析配置的缓存时长：纯数字按毫秒，带单位按 duration
// （90s、30m、1h、1.5h、2d）。无法解析或非正值返回 false，让笔误回退默认值。
func ParseCacheTtlMs(raw any) (int64, bool) {
	switch v := raw.(type) {
	case int:
		return roundPositive(float64(v))
	case int64:
		return roundPositive(float64(v))
	case float64:
		return roundPositive(v)
	case string:
		return parseCacheTtlString(v)
	default:
		return 0, false
	}
}

func roundPositive(v float64) (int64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, false
	}
	rounded := int64(math.Round(v))
	return rounded, rounded > 0
}

func parseCacheTtlString(raw string) (int64, bool) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return 0, false
	}
	match := cacheTtlPattern.FindStringSubmatch(value)
	if match == nil {
		return 0, false
	}
	var unitMs float64
	switch match[2] {
	case "d":
		unitMs = 24 * hourMs
	case "h":
		unitMs = hourMs
	case "m":
		unitMs = minuteMs
	case "s":
		unitMs = 1000
	default:
		unitMs = 1
	}
	amount, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, false
	}
	return roundPositive(math.Round(amount * unitMs))
}

// ParseCacheRetention 把原始值解析为保留档位；未设置或无效时按默认 long。
func ParseCacheRetention(raw string) CacheRetention {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "short" || value == "none" {
		return CacheRetention(value)
	}
	return CacheRetentionLong
}

// CacheRetentionFromEnv 读取环境变量中的保留档位。
func CacheRetentionFromEnv() CacheRetention {
	return ParseCacheRetention(os.Getenv(CacheRetentionEnv))
}

// CacheTtlMsFromEnv 读取环境变量中请求的 TTL；未配置时返回 false。
func CacheTtlMsFromEnv() (int64, bool) {
	if v, ok := ParseCacheTtlMs(os.Getenv(CacheTtlMsEnv)); ok {
		return v, true
	}
	return ParseCacheTtlMs(os.Getenv(CacheTtlEnv))
}

// CacheTtlLabel 返回 TTL 的线上标签（5m、30m、1h、12h）。
func CacheTtlLabel(ttlMs int64) string {
	if ttlMs%hourMs == 0 {
		return strconv.FormatInt(ttlMs/hourMs, 10) + "h"
	}
	minutes := int64(math.Round(float64(ttlMs) / float64(minuteMs)))
	if minutes < 1 {
		minutes = 1
	}
	return strconv.FormatInt(minutes, 10) + "m"
}

var gptModelPattern = regexp.MustCompile(`(?i)gpt-(\d+)(?:\.(\d+))?`)

// supportsExplicitBreakpoints 判断模型是否支持显式缓存断点（GPT-5.6 及以后）。
func supportsExplicitBreakpoints(modelName string) bool {
	match := gptModelPattern.FindStringSubmatch(modelName)
	if match == nil {
		return false
	}
	major, _ := strconv.Atoi(match[1])
	minor := 0
	if match[2] != "" {
		minor, _ = strconv.Atoi(match[2])
	}
	return major > 5 || (major == 5 && minor >= 6)
}

type providerCache struct {
	Mode           CacheMode
	TtlOptionsMs   []int64
	MaxBreakpoints int
	MinTokens      int
	// FloorTtlMs 是 provider 无论请求什么都至少保留的时长（隐式磁盘缓存）。
	FloorTtlMs int64
}

func selectTtlMs(provider providerCache, retention CacheRetention, requestedTtlMs int64, hasRequested bool) (int64, int64) {
	options := provider.TtlOptionsMs
	shortest := options[0]
	longest := options[len(options)-1]
	clamp := func(target int64) int64 {
		for i := len(options) - 1; i >= 0; i-- {
			if options[i] <= target {
				return options[i]
			}
		}
		return shortest
	}
	var ttlMs, requested int64
	switch {
	case retention == CacheRetentionShort:
		ttlMs = shortest
		requested = shortest
		if hasRequested {
			requested = requestedTtlMs
		}
	case hasRequested:
		ttlMs = clamp(requestedTtlMs)
		requested = requestedTtlMs
	case retention == CacheRetentionLong:
		ttlMs = longest
		requested = longest
	default:
		ttlMs = clamp(DefaultCacheTtlMs)
		requested = DefaultCacheTtlMs
	}
	if ttlMs < provider.FloorTtlMs {
		ttlMs = provider.FloorTtlMs
	}
	return ttlMs, requested
}

func nonePolicy(requestedTtlMs int64, hasRequested bool) CachePolicy {
	requested := DefaultCacheTtlMs
	if hasRequested {
		requested = requestedTtlMs
	}
	return CachePolicy{
		Retention:      CacheRetentionNone,
		Mode:           CacheModeNone,
		TtlMs:          0,
		RequestedTtlMs: requested,
		TtlOptionsMs:   nil,
	}
}

// ResolveCachePolicy 解析某 provider/模型的缓存策略与 TTL。
func ResolveCachePolicy(provider, modelName, baseURL string, options CachePolicyOptions) CachePolicy {
	retention := options.Retention
	if retention == "" {
		envRetention := strings.ToLower(strings.TrimSpace(os.Getenv(CacheRetentionEnv)))
		if envRetention == "short" || envRetention == "long" || envRetention == "none" {
			retention = CacheRetention(envRetention)
		}
	}
	requestedTtlMs := options.TtlMs
	hasRequested := requestedTtlMs > 0
	if !hasRequested {
		requestedTtlMs, hasRequested = CacheTtlMsFromEnv()
	}

	if retention == CacheRetentionNone {
		return nonePolicy(requestedTtlMs, hasRequested)
	}

	hint := strings.ToLower(provider + " " + modelName + " " + baseURL)
	providerName := strings.ToLower(strings.TrimSpace(provider))

	var cache providerCache
	switch {
	case providerName == "bedrock" || strings.Contains(hint, "bedrock"):
		// provider 名优先于模型名里出现的其他厂商家族（Bedrock 模型 id 含 claude/nova）。
		cache = providerCache{Mode: CacheModeExplicit, TtlOptionsMs: []int64{fiveMinutesMs, hourMs}, MaxBreakpoints: 4, MinTokens: 1024}
	case strings.Contains(hint, "deepseek"):
		// 放在 anthropic 之前：DeepSeek 的 Anthropic 兼容端点同时含两个词，其缓存是长寿命隐式缓存。
		cache = providerCache{Mode: CacheModeImplicit, TtlOptionsMs: []int64{deepseekTtlMs}, MaxBreakpoints: 0, MinTokens: 1024, FloorTtlMs: deepseekTtlMs}
	case strings.Contains(hint, "anthropic") || strings.Contains(hint, "claude"):
		cache = providerCache{Mode: CacheModeExplicit, TtlOptionsMs: []int64{fiveMinutesMs, hourMs}, MaxBreakpoints: 4, MinTokens: 1024}
	case strings.Contains(hint, "openai") || strings.Contains(hint, "gpt") || strings.Contains(hint, "codex"):
		explicit := supportsExplicitBreakpoints(modelName)
		if explicit {
			cache = providerCache{Mode: CacheModeExplicit, TtlOptionsMs: []int64{30 * minuteMs, 12 * hourMs}, MaxBreakpoints: 4, MinTokens: 1024}
		} else {
			cache = providerCache{Mode: CacheModeImplicit, TtlOptionsMs: []int64{30 * minuteMs, 12 * hourMs}, MaxBreakpoints: 0, MinTokens: 2048}
		}
	case strings.Contains(hint, "moonshot") || strings.Contains(hint, "kimi"):
		cache = providerCache{Mode: CacheModeImplicit, TtlOptionsMs: []int64{fiveMinutesMs, hourMs}, MaxBreakpoints: 0, MinTokens: 1024}
	case strings.Contains(hint, "gemini") || strings.Contains(hint, "vertex"):
		cache = providerCache{Mode: CacheModeImplicit, TtlOptionsMs: []int64{fiveMinutesMs, hourMs}, MaxBreakpoints: 0, MinTokens: 2048}
	case strings.Contains(hint, "dashscope") || strings.Contains(hint, "qwen"):
		cache = providerCache{Mode: CacheModeExplicit, TtlOptionsMs: []int64{fiveMinutesMs}, MaxBreakpoints: 4, MinTokens: 1024}
	case strings.Contains(hint, "zai") || strings.Contains(hint, "glm") || strings.Contains(hint, "bigmodel"):
		cache = providerCache{Mode: CacheModeImplicit, TtlOptionsMs: []int64{fiveMinutesMs}, MaxBreakpoints: 0, MinTokens: 1024}
	case strings.Contains(hint, "ollama") || strings.Contains(hint, "llama.cpp") || strings.Contains(hint, "llamafile") ||
		strings.Contains(hint, "lmstudio") || strings.Contains(hint, "vllm") || strings.Contains(hint, "text-gen-webui"):
		return nonePolicy(requestedTtlMs, hasRequested)
	default:
		// 未知 provider 仍可缓存；按请求时长估计而非假设最短档。
		cache = providerCache{Mode: CacheModeImplicit, TtlOptionsMs: []int64{fiveMinutesMs, hourMs, 12 * hourMs, deepseekTtlMs}, MaxBreakpoints: 0, MinTokens: 1024}
	}

	ttlMs, requested := selectTtlMs(cache, retention, requestedTtlMs, hasRequested)
	finalRetention := CacheRetentionShort
	if ttlMs > cache.TtlOptionsMs[0] || ttlMs >= hourMs {
		finalRetention = CacheRetentionLong
	}
	return CachePolicy{
		Retention:             finalRetention,
		Mode:                  cache.Mode,
		TtlMs:                 ttlMs,
		RequestedTtlMs:        requested,
		TtlOptionsMs:          cache.TtlOptionsMs,
		MaxBreakpoints:        cache.MaxBreakpoints,
		MinTokens:             cache.MinTokens,
		SupportsLongRetention: cache.TtlOptionsMs[len(cache.TtlOptionsMs)-1] > cache.TtlOptionsMs[0],
	}
}
