// 旧工具结果清理：上下文里过长的工具输出只保留最近若干条，其余替换为占位符；
// 清理按位置确定，保证后续轮次字节一致、缓存前缀只在尾部移动。
//
// 来源：core/stream/toolOutputEviction.ts
package stream

import (
	"math"
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// EVICTION_PLACEHOLDER 是被清理工具结果的占位文本。
const EVICTION_PLACEHOLDER = "[Old tool result content cleared]"

// DEFAULT_EVICTION_TOKENS 是触发清理的提示词 token 阈值。
const DEFAULT_EVICTION_TOKENS = 100_000

// DEFAULT_KEEP_RECENT 是清理后仍原样保留的最近工具结果数。
const DEFAULT_KEEP_RECENT = 5

// EVICTION_WINDOW_RATIO 是触发阈值相对上下文窗口的最大占比。
const EVICTION_WINDOW_RATIO = 0.4

// EvictionTokenThreshold 返回清理的 token 阈值：绝对阈值与窗口占比取较小值。
func EvictionTokenThreshold(contextWindow int) float64 {
	absolute := float64(util.ParseEnvNumber(os.Getenv("TNT_TOOL_EVICTION_TOKENS"), DEFAULT_EVICTION_TOKENS))
	return math.Min(absolute, float64(contextWindow)*EVICTION_WINDOW_RATIO)
}

// estimateHistoryTokens 粗略估算历史 token 数：字符数/4，门槛判断无需精确。
func estimateHistoryTokens(history []core.ChatHistoryItem) int {
	chars := 0
	for _, item := range history {
		chars += contentChars(item)
	}
	return (chars + 3) / 4
}

func contentChars(item core.ChatHistoryItem) int {
	switch content := item.Message.Content.(type) {
	case string:
		return stringUTF16Length(content)
	case []core.MessagePart:
		total := 0
		for _, part := range content {
			if part.Type == "text" && part.Text != "" {
				total += stringUTF16Length(part.Text)
			}
		}
		return total
	case []any:
		total := 0
		for _, raw := range content {
			switch part := raw.(type) {
			case core.MessagePart:
				if part.Type == "text" && part.Text != "" {
					total += stringUTF16Length(part.Text)
				}
			case map[string]any:
				if kind, _ := part["type"].(string); kind == "text" {
					if text, _ := part["text"].(string); text != "" {
						total += stringUTF16Length(text)
					}
				}
			}
		}
		return total
	}
	return 0
}

// stringUTF16Length 返回 JS 字符串 length 对应的 UTF-16 code unit 数。
func stringUTF16Length(value string) int {
	n := 0
	for _, r := range value {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// EvictionOptions 是一次清理的入参。
type EvictionOptions struct {
	History       []core.ChatHistoryItem
	ContextWindow int
	// MeasuredInputTokens 是 provider 上报的上次请求输入量（若有）。
	MeasuredInputTokens *int
	// KeepRecent 是原样保留的最近工具结果数；nil 时读取环境变量/默认值。
	KeepRecent *int
	// AppliedEvicted 是缓存前缀里已被占位符替代的旧结果数量。
	AppliedEvicted int
	// AllowGrowth 控制本轮是否允许扩大已清理集合；nil 视为允许（仅 false 禁止）。
	AllowGrowth *bool
}

// EvictionResult 是一次清理的结果。
type EvictionResult struct {
	History []core.ChatHistoryItem
	// Evicted 是本轮以占位符发送的工具结果数。
	Evicted int
	// NewlyEvictedChars 是本轮新吞掉的工具结果字符数。
	NewlyEvictedChars int
	// MovingWindowChars 是最后一个占位符之后的字符数（前缀移动后需全价重付）。
	MovingWindowChars int
}

// ShouldApplyWarmEviction 判断热缓存下是否值得扩大已清理集合。
func ShouldApplyWarmEviction(newlyEvictedTokens, movingWindowTokens, cacheReadDiscount float64) bool {
	if cacheReadDiscount <= 0 {
		return true
	}
	return newlyEvictedTokens*cacheReadDiscount > movingWindowTokens*(1-cacheReadDiscount)
}

// EvictOldToolResults 返回应发送的历史：未达阈值时原样返回，否则把除最近 keepRecent 条
// 之外的工具结果替换为占位符；除非 AllowGrowth 为 true，否则集合不会超过 AppliedEvicted。
func EvictOldToolResults(options EvictionOptions) EvictionResult {
	history := options.History
	if !compaction.ContextWindowManagementEnabled() {
		return EvictionResult{History: history}
	}
	keepRecent := 0
	if options.KeepRecent != nil {
		keepRecent = *options.KeepRecent
	} else {
		keepRecent = util.ParseEnvNumber(os.Getenv("TNT_TOOL_EVICTION_KEEP"), DEFAULT_KEEP_RECENT)
	}

	measured := 0
	if options.MeasuredInputTokens != nil {
		measured = *options.MeasuredInputTokens
	}
	estimate := max(measured, estimateHistoryTokens(history))
	if float64(estimate) < EvictionTokenThreshold(options.ContextWindow) {
		return EvictionResult{
			History:           history,
			Evicted:           0,
			NewlyEvictedChars: 0,
			MovingWindowChars: 0,
		}
	}

	toolResultIndexes := make([]int, 0, len(history))
	for i := range history {
		if history[i].Message.Role == "tool" {
			toolResultIndexes = append(toolResultIndexes, i)
		}
	}
	target := len(toolResultIndexes) - keepRecent
	appliedEvicted := options.AppliedEvicted
	evictCount := max(target, 0)
	if options.AllowGrowth != nil && !*options.AllowGrowth {
		evictCount = min(evictCount, appliedEvicted)
	}
	if evictCount <= 0 {
		return EvictionResult{
			History:           history,
			Evicted:           0,
			NewlyEvictedChars: 0,
			MovingWindowChars: 0,
		}
	}
	evictSet := make(map[int]bool, evictCount)
	for _, index := range toolResultIndexes[:evictCount] {
		evictSet[index] = true
	}
	lastEvictedIndex := toolResultIndexes[evictCount-1]

	evicted := 0
	evictedOrdinal := 0
	newlyEvictedChars := 0
	next := make([]core.ChatHistoryItem, len(history))
	copy(next, history)
	for index := range history {
		if !evictSet[index] {
			continue
		}
		evicted++
		evictedOrdinal++
		if evictedOrdinal > appliedEvicted {
			newlyEvictedChars += contentChars(history[index])
		}
		next[index].Message.Content = EVICTION_PLACEHOLDER
	}
	movingWindowChars := 0
	for i := lastEvictedIndex + 1; i < len(history); i++ {
		movingWindowChars += contentChars(history[i])
	}
	return EvictionResult{
		History:           next,
		Evicted:           evicted,
		NewlyEvictedChars: newlyEvictedChars,
		MovingWindowChars: movingWindowChars,
	}
}
