// 本文件：提示缓存断点（cache_control）维护——推理块清理、断点计数、
// 端点数上限裁剪、TTL 标记与端能力收窄。
// 来源：packages/openai-adapters/src/apis/cacheControl.ts
package apis

import (
	"os"
	"strconv"
	"strings"
)

// CacheControlFormat 描述某个端点对缓存断点的支持能力。
// 字段为 nil 表示未声明（按 Anthropic 默认：工具与消息都接受，不额外收窄）。
type CacheControlFormat struct {
	// AcceptsCacheControlOnTools 表示端点是否认工具定义上的断点，默认 true。
	AcceptsCacheControlOnTools *bool `json:"acceptsCacheControlOnTools,omitempty"`
	// AcceptsCacheControlOnMessages 表示端点是否认消息块上的断点，默认 true。
	AcceptsCacheControlOnMessages *bool `json:"acceptsCacheControlOnMessages,omitempty"`
	// MaxBreakpoints 是端点最多读回的断点数；nil 表示不收窄。
	MaxBreakpoints *int `json:"maxBreakpoints,omitempty"`
}

func isObject(value any) bool {
	_, ok := value.(map[string]any)
	return ok
}

func hasCacheControl(value any) bool {
	m, ok := value.(map[string]any)
	if !ok {
		return false
	}
	_, exists := m["cache_control"]
	return exists
}

// stripCacheControl 删除 cache_control 键并保留其余键（如 thinking 配置）。
func stripCacheControl(value any) any {
	m, ok := value.(map[string]any)
	if !ok {
		return value
	}
	if _, exists := m["cache_control"]; !exists {
		return value
	}
	out := make(map[string]any, len(m)-1)
	for k, v := range m {
		if k == "cache_control" {
			continue
		}
		out[k] = v
	}
	return out
}

// SanitizeReasoningBlocks 丢弃没有签名（或签名为空）的 thinking 块、去掉推理块上的
// cache_control，并丢弃因此变空的消息。
func SanitizeReasoningBlocks(messages []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		contentRaw, isArray := message["content"]
		content, ok := contentRaw.([]any)
		if !isArray || !ok {
			result = append(result, message)
			continue
		}
		filtered := make([]any, 0, len(content))
		for _, block := range content {
			m, isMap := block.(map[string]any)
			if !isMap {
				filtered = append(filtered, block)
				continue
			}
			blockType, _ := m["type"].(string)
			if blockType != "thinking" && blockType != "redacted_thinking" {
				filtered = append(filtered, block)
				continue
			}
			// redacted_thinking 的载荷在 data 而非签名，无需校验也不剥 cache_control。
			if blockType == "redacted_thinking" {
				filtered = append(filtered, block)
				continue
			}
			sig, sigOK := m["signature"].(string)
			if !sigOK || sig == "" {
				continue
			}
			filtered = append(filtered, stripCacheControl(block))
		}
		out := make(map[string]any, len(message))
		for k, v := range message {
			out[k] = v
		}
		out["content"] = filtered
		result = append(result, out)
	}
	kept := make([]map[string]any, 0, len(result))
	for _, message := range result {
		if content, ok := message["content"].([]any); ok && len(content) == 0 {
			continue
		}
		kept = append(kept, message)
	}
	return kept
}

// CountMessageBreakpoints 统计消息内容块上的断点数量。
func CountMessageBreakpoints(messages []map[string]any) int {
	total := 0
	for _, message := range messages {
		content, ok := message["content"].([]any)
		if !ok {
			continue
		}
		for _, block := range content {
			if hasCacheControl(block) {
				total++
			}
		}
	}
	return total
}

// AnthropicBreakpointsKept 是默认发送的断点数：最新消息 + 稳定头部。
const AnthropicBreakpointsKept = 2

// AnthropicBreakpointBudget 解析请求的断点预算；无效值或超出 1..4 回退默认值。
func AnthropicBreakpointBudget(raw string) int {
	if strings.TrimSpace(raw) == "" {
		return AnthropicBreakpointsKept
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || parsed < 1 || parsed > AnthropicMaxCacheBreakpoints {
		return AnthropicBreakpointsKept
	}
	return parsed
}

// AnthropicBreakpointBudgetFromEnv 读取环境变量中的断点预算。
func AnthropicBreakpointBudgetFromEnv() int {
	return AnthropicBreakpointBudget(os.Getenv("TNT_ANTHROPIC_BREAKPOINTS"))
}

type breakpointSpot struct {
	section int
	index   int
}

// CapBreakpointsForAnthropic 保留最新消息与稳定头部（优先最后一个工具，否则系统块）上的
// 断点，预算大于 2 时再保留最近的消息级断点，其余全部剥除。
func CapBreakpointsForAnthropic(body map[string]any, max int) map[string]any {
	sections := [3][]any{}
	for i, key := range []string{"system", "tools", "messages"} {
		if items, ok := body[key].([]any); ok {
			sections[i] = items
		}
	}
	var positions []breakpointSpot
	for section, items := range sections {
		for index, item := range items {
			if hasBreakpointAnywhere(item) {
				positions = append(positions, breakpointSpot{section: section, index: index})
			}
		}
	}
	if len(positions) <= max {
		return body
	}

	keyOf := func(spot breakpointSpot) string {
		return strconv.Itoa(spot.section) + ":" + strconv.Itoa(spot.index)
	}
	keep := map[string]bool{}
	if max > 0 {
		newest := positions[len(positions)-1]
		keep[keyOf(newest)] = true
		if max > 1 {
			var head *breakpointSpot
			for i := len(positions) - 1; i >= 0; i-- {
				if positions[i].section == 1 {
					spot := positions[i]
					head = &spot
					break
				}
			}
			if head == nil {
				for i := len(positions) - 1; i >= 0; i-- {
					if positions[i].section == 0 {
						spot := positions[i]
						head = &spot
						break
					}
				}
			}
			if head != nil {
				keep[keyOf(*head)] = true
			}
		}
		if max > 2 {
			newestKey := keyOf(newest)
			var intermediates []breakpointSpot
			for _, spot := range positions {
				if spot.section == 2 && keyOf(spot) != newestKey {
					intermediates = append(intermediates, spot)
				}
			}
			if limit := max - 2; len(intermediates) > limit {
				intermediates = intermediates[len(intermediates)-limit:]
			}
			for _, spot := range intermediates {
				keep[keyOf(spot)] = true
			}
		}
	}

	narrow := func(items []any, section int) []any {
		if items == nil {
			return nil
		}
		out := make([]any, len(items))
		for i, item := range items {
			if hasBreakpointAnywhere(item) && !keep[strconv.Itoa(section)+":"+strconv.Itoa(i)] {
				out[i] = stripCacheControlDeep(item)
			} else {
				out[i] = item
			}
		}
		return out
	}

	result := make(map[string]any, len(body))
	for k, v := range body {
		result[k] = v
	}
	if sections[0] != nil {
		result["system"] = narrow(sections[0], 0)
	}
	if sections[1] != nil {
		result["tools"] = narrow(sections[1], 1)
	}
	if sections[2] != nil {
		result["messages"] = narrow(sections[2], 2)
	}
	return result
}

// stripCacheControlDeep 去掉条目自身的断点，并递归去掉其 content 块上的断点。
func stripCacheControlDeep(value any) any {
	if !isObject(value) {
		return value
	}
	out, ok := stripCacheControl(value).(map[string]any)
	if !ok {
		return value
	}
	content, isArray := out["content"].([]any)
	if !isArray {
		return out
	}
	blocks := make([]any, len(content))
	for i, block := range content {
		if isObject(block) {
			blocks[i] = stripCacheControl(block)
		} else {
			blocks[i] = block
		}
	}
	cloned := make(map[string]any, len(out))
	for k, v := range out {
		cloned[k] = v
	}
	cloned["content"] = blocks
	return cloned
}

// ApplyCacheTtl 给所有存留的断点打上 ttl（如 "1h"），不修改入参。
func ApplyCacheTtl(body map[string]any, ttl string) map[string]any {
	withTtl := func(item any) any {
		m, ok := item.(map[string]any)
		if !ok {
			return item
		}
		out := make(map[string]any, len(m)+1)
		for k, v := range m {
			out[k] = v
		}
		if hasCacheControl(m) {
			cc := map[string]any{}
			if existing, ok := m["cache_control"].(map[string]any); ok {
				for k, v := range existing {
					cc[k] = v
				}
			}
			cc["ttl"] = ttl
			out["cache_control"] = cc
		}
		if content, ok := out["content"].([]any); ok {
			blocks := make([]any, len(content))
			for i, block := range content {
				if bm, ok := block.(map[string]any); ok && hasCacheControl(bm) {
					cloned := make(map[string]any, len(bm))
					for k, v := range bm {
						cloned[k] = v
					}
					cc := map[string]any{}
					if existing, ok := bm["cache_control"].(map[string]any); ok {
						for k, v := range existing {
							cc[k] = v
						}
					}
					cc["ttl"] = ttl
					cloned["cache_control"] = cc
					blocks[i] = cloned
				} else {
					blocks[i] = block
				}
			}
			out["content"] = blocks
		}
		return out
	}

	mapItems := func(value any) any {
		items, ok := value.([]any)
		if !ok {
			return value
		}
		out := make([]any, len(items))
		for i, item := range items {
			out[i] = withTtl(item)
		}
		return out
	}

	result := make(map[string]any, len(body))
	for k, v := range body {
		result[k] = v
	}
	for _, key := range []string{"system", "tools", "messages"} {
		if _, ok := body[key].([]any); ok {
			result[key] = mapItems(body[key])
		}
	}
	return result
}

func hasBreakpointAnywhere(item any) bool {
	if hasCacheControl(item) {
		return true
	}
	m, ok := item.(map[string]any)
	if !ok {
		return false
	}
	content, ok := m["content"].([]any)
	if !ok {
		return false
	}
	for _, block := range content {
		if hasCacheControl(block) {
			return true
		}
	}
	return false
}

func stripBreakpointsDeep(items []any) []any {
	if items == nil {
		return nil
	}
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = stripCacheControlDeep(item)
	}
	return out
}

// ApplyCacheControlFormat 按端点能力收窄请求，未声明能力时原样返回。
// 预算在 system/tools/messages 之间共享（从序列尾部往前消耗）。
func ApplyCacheControlFormat(body map[string]any, format *CacheControlFormat) map[string]any {
	if format == nil {
		return body
	}
	result := body
	copyBody := func() map[string]any {
		out := make(map[string]any, len(result))
		for k, v := range result {
			out[k] = v
		}
		return out
	}

	if format.AcceptsCacheControlOnMessages != nil && !*format.AcceptsCacheControlOnMessages {
		next := copyBody()
		if items, ok := result["messages"].([]any); ok {
			next["messages"] = stripBreakpointsDeep(items)
		} else {
			next["messages"] = nil
		}
		result = next
	}
	if format.AcceptsCacheControlOnTools != nil && !*format.AcceptsCacheControlOnTools {
		next := copyBody()
		if items, ok := result["tools"].([]any); ok {
			next["tools"] = stripBreakpointsDeep(items)
		} else {
			next["tools"] = nil
		}
		result = next
	}
	if format.MaxBreakpoints != nil {
		remaining := *format.MaxBreakpoints
		if remaining < 0 {
			remaining = 0
		}
		consume := func(items []any) []any {
			if items == nil {
				return nil
			}
			kept := map[int]bool{}
			for i := len(items) - 1; i >= 0 && remaining > 0; i-- {
				if hasBreakpointAnywhere(items[i]) {
					kept[i] = true
					remaining--
				}
			}
			out := make([]any, len(items))
			for i, item := range items {
				if hasBreakpointAnywhere(item) && !kept[i] {
					out[i] = stripCacheControlDeep(item)
				} else {
					out[i] = item
				}
			}
			return out
		}

		next := copyBody()
		// 请求序列是 system → tools → messages，从后往前花预算保留最长可复用前缀。
		if items, ok := result["messages"].([]any); ok {
			next["messages"] = consume(items)
		}
		if items, ok := result["tools"].([]any); ok {
			next["tools"] = consume(items)
		}
		if items, ok := result["system"].([]any); ok {
			next["system"] = consume(items)
		}
		result = next
	}
	return result
}
