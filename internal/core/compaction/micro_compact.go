// 微压缩：缓存过期后的第一次请求清掉旧轮次工具结果的大段正文，
// 保留消息与工具调用配对关系，只把正文换成标记。
//
// 间隔是 provider 的缓存 TTL：无缓存 provider 不因成本裁剪，
// 长缓存 provider 不会在 5 分钟就被误剪。最后一轮永远不动。
//
// 来源：core/compaction/microCompact.ts
package compaction

import (
	"math"
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// DEFAULT_CACHE_GAP_MS 是默认缓存间隔（1 小时）。
const DEFAULT_CACHE_GAP_MS = 60 * 60 * 1000

// LONG_LIVED_CACHE_GAP_MS 是长缓存间隔（24 小时）。
const LONG_LIVED_CACHE_GAP_MS = 24 * 60 * 60 * 1000

// CLEARED_TOOL_RESULT_CONTENT 是清空后工具结果正文的标记。
const CLEARED_TOOL_RESULT_CONTENT = "[Old tool result content cleared]"

// DefaultCacheGapMs 返回 provider 声明的缓存 TTL 毫秒数；无缓存返回 +Inf。
func DefaultCacheGapMs(provider, modelName string) float64 {
	policy := apis.ResolveCachePolicy(provider, modelName, "", apis.CachePolicyOptions{})
	// 没有缓存的 provider 保留历史没有任何损失。
	if policy.TtlMs == 0 {
		return math.Inf(1)
	}
	return float64(policy.TtlMs)
}

// CacheGapMs 返回生效的缓存间隔，TNT_CACHE_GAP_MS 可覆盖。
func CacheGapMs(provider, modelName string) float64 {
	raw := os.Getenv("TNT_CACHE_GAP_MS")
	if raw == "" {
		return DefaultCacheGapMs(provider, modelName)
	}
	fallback := int(math.MaxInt32)
	if def := DefaultCacheGapMs(provider, modelName); !math.IsInf(def, 0) && def < float64(fallback) {
		fallback = int(def)
	}
	return float64(coreutil.ParseEnvNumber(raw, fallback))
}

var lastRequestAt *int64

// NoteRequestSent 记录实际发出请求的时间点，间隔从这里开始量。
func NoteRequestSent(now int64) {
	lastRequestAt = &now
}

// ForgetLastRequest 清除最近请求时间。
func ForgetLastRequest() {
	lastRequestAt = nil
}

// LastActivityAt 返回最近活动时间：本进程发过请求用请求时间，否则用会话文件的修改时间。
func LastActivityAt() *int64 {
	if lastRequestAt != nil {
		copied := *lastRequestAt
		return &copied
	}
	sessionID := cache.CurrentSessionID()
	if sessionID == "" {
		return nil
	}
	path, err := coreutil.GetSessionFilePath(sessionID)
	if err != nil {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	mtime := info.ModTime().UnixMilli()
	return &mtime
}

// ShouldMicroCompactOptions 是 ShouldMicroCompact 的入参。
type ShouldMicroCompactOptions struct {
	Now          int64
	LastActivity *int64
	GapMs        float64
}

// ShouldMicroCompact 判断距最近活动是否已超过缓存间隔；未知最近活动返回 false。
func ShouldMicroCompact(options ShouldMicroCompactOptions) bool {
	if options.LastActivity == nil || math.IsNaN(options.GapMs) {
		return false
	}
	return float64(options.Now-*options.LastActivity) >= options.GapMs
}

// IsCacheCold 判断现在是否已经过了缓存 TTL。
func IsCacheCold(now int64, provider, modelName string) bool {
	return ShouldMicroCompact(ShouldMicroCompactOptions{
		Now:          now,
		LastActivity: LastActivityAt(),
		GapMs:        CacheGapMs(provider, modelName),
	})
}

// MicroCompactResult 是微压缩结果。
type MicroCompactResult struct {
	History        []core.ChatHistoryItem
	ClearedResults int
	DroppedChars   int
}

func contentLength(item core.ChatHistoryItem) int {
	switch content := item.Message.Content.(type) {
	case string:
		return len([]rune(content))
	case []core.MessagePart:
		total := 0
		for _, part := range content {
			total += len([]rune(part.Text))
		}
		return total
	case []any:
		total := 0
		for _, raw := range content {
			if part, ok := raw.(map[string]any); ok {
				if text, ok := part["text"].(string); ok {
					total += len([]rune(text))
				}
			} else if part, ok := raw.(core.MessagePart); ok {
				total += len([]rune(part.Text))
			}
		}
		return total
	}
	return 0
}

func clearedItem(item core.ChatHistoryItem) core.ChatHistoryItem {
	next := item
	next.Message.Content = CLEARED_TOOL_RESULT_CONTENT
	return next
}

func isClearedOutputContent(contents []string) bool {
	nonEmpty := make([]string, 0, len(contents))
	for _, content := range contents {
		if len(content) > 0 {
			nonEmpty = append(nonEmpty, content)
		}
	}
	return len(nonEmpty) == 0 || (len(nonEmpty) == 1 && nonEmpty[0] == CLEARED_TOOL_RESULT_CONTENT)
}

// clearedToolCallStates 清空助手条目里已持久化的工具结果正文，保留 toolCallId 与函数定义。
func clearedToolCallStates(item core.ChatHistoryItem) (core.ChatHistoryItem, int, int) {
	states := item.ToolCallStates
	if len(states) == 0 {
		return item, 0, 0
	}
	clearedResults := 0
	droppedChars := 0
	changed := false
	nextStates := make([]core.ToolCallState, len(states))
	copy(nextStates, states)
	for i, state := range states {
		output := state.Output
		if len(output) == 0 {
			continue
		}
		contents := make([]string, len(output))
		for j, entry := range output {
			contents[j] = entry.Content
		}
		if isClearedOutputContent(contents) {
			continue
		}
		totalLength := 0
		for _, content := range contents {
			totalLength += len([]rune(content))
		}
		clearedResults++
		droppedChars += totalLength - len([]rune(CLEARED_TOOL_RESULT_CONTENT))
		changed = true
		newOutput := make([]core.ContextItem, len(output))
		copy(newOutput, output)
		for j := range newOutput {
			if j == 0 {
				newOutput[j].Content = CLEARED_TOOL_RESULT_CONTENT
			} else {
				newOutput[j].Content = ""
			}
		}
		updated := state
		updated.Output = newOutput
		nextStates[i] = updated
	}
	if !changed {
		return item, clearedResults, droppedChars
	}
	nextItem := item
	nextItem.ToolCallStates = nextStates
	return nextItem, clearedResults, droppedChars
}

// MicroCompactHistory 清掉最后一轮用户消息之前各轮的工具结果正文，
// 至少保留最后一轮；没有更早内容时原样返回。
func MicroCompactHistory(history []core.ChatHistoryItem) MicroCompactResult {
	if !ContextWindowManagementEnabled() {
		return MicroCompactResult{History: history}
	}
	lastUserIndex := -1
	for index, item := range history {
		if !item.Hidden && item.Message.Role == "user" {
			lastUserIndex = index
		}
	}
	if lastUserIndex <= 0 {
		return MicroCompactResult{History: history, ClearedResults: 0, DroppedChars: 0}
	}

	clearedResults := 0
	droppedChars := 0
	result := make([]core.ChatHistoryItem, len(history))
	for index, item := range history {
		if index >= lastUserIndex {
			result[index] = item
			continue
		}
		nextItem, cleared, dropped := clearedToolCallStates(item)
		clearedResults += cleared
		droppedChars += dropped

		if item.Message.Role == "tool" && item.Message.ToolCallID != "" {
			length := contentLength(item)
			if length > 0 {
				clearedResults++
				droppedChars += length - len([]rune(CLEARED_TOOL_RESULT_CONTENT))
				nextItem = clearedItem(nextItem)
			}
		}
		result[index] = nextItem
	}
	return MicroCompactResult{History: result, ClearedResults: clearedResults, DroppedChars: droppedChars}
}
