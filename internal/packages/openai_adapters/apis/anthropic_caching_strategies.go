// Package apis 移植 openai-adapters 的各家 LLM 适配器与提示缓存策略。
//
// 本文件：Anthropic 请求体的提示缓存策略（none / systemOnly / systemAndTools / optimized）。
// 来源：packages/openai-adapters/src/apis/AnthropicCachingStrategies.ts
package apis

import "unicode/utf16"

// CachingStrategy 对干净的 Anthropic 请求体加 cache_control 标记并返回结果。
type CachingStrategy func(anthropicBody map[string]any) map[string]any

// CachingStrategyName 是缓存策略名。
type CachingStrategyName string

const (
	CachingStrategyNone           CachingStrategyName = "none"
	CachingStrategySystemOnly     CachingStrategyName = "systemOnly"
	CachingStrategySystemAndTools CachingStrategyName = "systemAndTools"
	CachingStrategyOptimized      CachingStrategyName = "optimized"
)

// maxCachingMessages 沿用断点总预算（4）。
const maxCachingMessages = AnthropicMaxCacheBreakpoints

// estimateTokenCount 按 TS 的 `text.length`（UTF-16 码元）估算 token 数：ceil(len/4)。
func estimateTokenCount(text string) int {
	units := len(utf16.Encode([]rune(text)))
	return (units + 3) / 4
}

func cloneAnyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func shallowCopyBody(body map[string]any) map[string]any {
	return cloneAnyMap(body)
}

func ephemeralCacheControl() map[string]any {
	return map[string]any{"type": "ephemeral"}
}

// markLastSystemBlock 只标记最后一个 system 块：断点缓存的是它之前的所有前缀。
func markLastSystemBlock(body map[string]any) int {
	items, ok := body["system"].([]any)
	if !ok || len(items) == 0 {
		return 0
	}
	last := len(items) - 1
	next := make([]any, len(items))
	copy(next, items)
	if block, ok := items[last].(map[string]any); ok {
		cloned := cloneAnyMap(block)
		cloned["cache_control"] = ephemeralCacheControl()
		next[last] = cloned
	}
	body["system"] = next
	return 1
}

// markLastTool 只标记最后一个工具定义，理由同上。
func markLastTool(body map[string]any) int {
	items, ok := body["tools"].([]any)
	if !ok || len(items) == 0 {
		return 0
	}
	last := len(items) - 1
	next := make([]any, len(items))
	copy(next, items)
	if tool, ok := items[last].(map[string]any); ok {
		cloned := cloneAnyMap(tool)
		cloned["cache_control"] = ephemeralCacheControl()
		next[last] = cloned
	}
	body["tools"] = next
	return 1
}

// cloneMessages 深拷贝消息数组与每个消息/内容块对象，避免改动调用方的输入。
func cloneMessages(body map[string]any) {
	items, ok := body["messages"].([]any)
	if !ok {
		return
	}
	out := make([]any, len(items))
	for i, raw := range items {
		msg, ok := raw.(map[string]any)
		if !ok {
			out[i] = raw
			continue
		}
		cloned := cloneAnyMap(msg)
		if content, ok := msg["content"].([]any); ok {
			blocks := make([]any, len(content))
			for j, block := range content {
				if bm, ok := block.(map[string]any); ok {
					blocks[j] = cloneAnyMap(bm)
				} else {
					blocks[j] = block
				}
			}
			cloned["content"] = blocks
		}
		out[i] = cloned
	}
	body["messages"] = out
}

func noCachingStrategy(body map[string]any) map[string]any { return body }

func systemOnlyStrategy(body map[string]any) map[string]any {
	result := shallowCopyBody(body)
	markLastSystemBlock(result)
	return result
}

func systemAndToolsStrategy(body map[string]any) map[string]any {
	result := shallowCopyBody(body)
	available := maxCachingMessages
	available -= markLastSystemBlock(result)
	available -= markLastTool(result)

	cloneMessages(result)
	limit := 2
	if available < limit {
		limit = available
	}
	if messages, ok := result["messages"].([]any); ok {
		AddCacheControlToLastTwoUserMessages(messages, limit)
	}
	return result
}

func optimizedStrategy(body map[string]any) map[string]any {
	result := shallowCopyBody(body)
	available := maxCachingMessages
	available -= markLastSystemBlock(result)
	available -= markLastTool(result)
	cloneMessages(result)

	messages, ok := result["messages"].([]any)
	if !ok {
		return result
	}
	// 从新到旧标记大消息：最新的大前缀才是下一轮会重发的那段。
	for i := len(messages) - 1; i >= 0 && available > 0; i-- {
		msg, ok := messages[i].(map[string]any)
		if !ok {
			continue
		}
		switch content := msg["content"].(type) {
		case string:
			if estimateTokenCount(content) > 500 {
				cloned := cloneAnyMap(msg)
				cloned["content"] = []any{
					map[string]any{
						"type":          "text",
						"text":          content,
						"cache_control": ephemeralCacheControl(),
					},
				}
				messages[i] = cloned
				available--
			}
		case []any:
			for j := len(content) - 1; j >= 0; j-- {
				item, ok := content[j].(map[string]any)
				if !ok || item["type"] != "text" {
					continue
				}
				text, _ := item["text"].(string)
				if text != "" && estimateTokenCount(text) > 500 {
					cloned := cloneAnyMap(item)
					cloned["cache_control"] = ephemeralCacheControl()
					content[j] = cloned
					available--
					break
				}
			}
		}
	}
	return result
}

// CachingStrategies 是全部可选缓存策略；保持 TS 的键顺序。
var CachingStrategies = map[string]CachingStrategy{
	string(CachingStrategyNone):           noCachingStrategy,
	string(CachingStrategySystemOnly):     systemOnlyStrategy,
	string(CachingStrategySystemAndTools): systemAndToolsStrategy,
	string(CachingStrategyOptimized):      optimizedStrategy,
}

// cachingStrategyOrder 固定 GetAvailableStrategies 的返回顺序，与 TS 对象键顺序一致。
var cachingStrategyOrder = []CachingStrategyName{
	CachingStrategyNone,
	CachingStrategySystemOnly,
	CachingStrategySystemAndTools,
	CachingStrategyOptimized,
}

// GetAvailableStrategies 返回全部策略名。
func GetAvailableStrategies() []CachingStrategyName {
	out := make([]CachingStrategyName, len(cachingStrategyOrder))
	copy(out, cachingStrategyOrder)
	return out
}

// GetStrategyDescription 返回策略说明文案；未知策略返回空串。
func GetStrategyDescription(strategy CachingStrategyName) string {
	switch strategy {
	case CachingStrategyNone:
		return "No caching - baseline for comparison"
	case CachingStrategySystemOnly:
		return "Cache only system messages (current implementation)"
	case CachingStrategySystemAndTools:
		return "Cache system messages and tool definitions (high impact)"
	case CachingStrategyOptimized:
		return "Intelligent caching - system, tools, and large content (best performance)"
	default:
		return ""
	}
}
