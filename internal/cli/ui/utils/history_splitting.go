// 把过高的聊天历史项按安全 Markdown 边界拆成多项，避免长消息导致整屏重绘闪烁。
// 来源：extensions/cli/src/ui/utils/historySplitting.ts
package utils

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// maxHeightBeforeSplit 是拆分前允许的最大估算行数。
const maxHeightBeforeSplit = 20

// SplitChatHistoryItem 是拆分后的一项。
//
// TS 用 SPLIT_CONTINUATION 符号挂在对象上，标记“这是同一条消息的续块”，
// 渲染器据此不重复角色前缀；Go 侧改为显式字段。
type SplitChatHistoryItem struct {
	core.ChatHistoryItem
	SplitContinuation bool
}

// splitChatHistoryItem 按内容估算高度决定是否拆分单项。
//
// 规则：
//   - 用户消息永不拆：服务端提示词开头注入的提醒（技能说明、上下文）本身就超阈值，
//     拆分曾把用户输入的 userText 复制到每个分块，导致同一条消息重复显示；
//   - 系统消息、带工具调用的消息、非字符串内容永不拆；
//   - 助手消息超过高度阈值时按安全边界拆分。
func splitChatHistoryItem(item core.ChatHistoryItem, terminalWidth int) []SplitChatHistoryItem {
	// 只给模型看的上下文从不渲染，无需拆分。
	if item.Hidden {
		return []SplitChatHistoryItem{}
	}

	content, isString := item.Message.Content.(string)
	if len(item.ToolCallStates) > 0 || !isString {
		return []SplitChatHistoryItem{{ChatHistoryItem: item}}
	}

	if item.Message.Role == "system" {
		return []SplitChatHistoryItem{{ChatHistoryItem: item}}
	}

	// 用户消息不拆（见函数注释：注入的提醒会把内容撑过阈值）。
	if item.Message.Role == "user" {
		return []SplitChatHistoryItem{{ChatHistoryItem: item}}
	}

	if !shouldSplitContent(content, terminalWidth) {
		return []SplitChatHistoryItem{{ChatHistoryItem: item}}
	}

	return splitContentIntoHistoryItems(item, content, terminalWidth)
}

// splitContentIntoHistoryItems 在安全 Markdown 边界处把内容切成多项。
func splitContentIntoHistoryItems(originalItem core.ChatHistoryItem, content string, terminalWidth int) []SplitChatHistoryItem {
	items := []SplitChatHistoryItem{}
	remainingContent := content
	itemIndex := 0

	pushChunk := func(chunk string) {
		base := originalItem
		// 思考内容属于整条消息而不是每一块：复制到每个分块会让同一段推理重复绘制。
		if len(items) > 0 {
			base.Reasoning = nil
		}
		base.Message.Content = chunk
		items = append(items, SplitChatHistoryItem{
			ChatHistoryItem:   base,
			SplitContinuation: len(items) > 0,
		})
	}

	for len(remainingContent) > 0 {
		if !shouldSplitContent(remainingContent, terminalWidth) {
			if strings.TrimSpace(remainingContent) != "" {
				pushChunk(remainingContent)
			}
			break
		}

		splitPoint := FindLastSafeSplitPoint(remainingContent)
		if splitPoint == len(remainingContent) {
			// 没有安全拆分点：整块作为一项。
			if strings.TrimSpace(remainingContent) != "" {
				pushChunk(remainingContent)
			}
			break
		}

		beforeText := strings.TrimSpace(remainingContent[:splitPoint])
		remainingContent = strings.TrimSpace(remainingContent[splitPoint:])

		if beforeText != "" {
			pushChunk(beforeText)
		}

		itemIndex++
		if itemIndex > 50 {
			util.SessionLog.Warn("Message splitting exceeded maximum iterations, stopping")
			if strings.TrimSpace(remainingContent) != "" {
				pushChunk(remainingContent)
			}
			break
		}
	}

	return items
}

// SplitChatHistory 处理整个聊天历史数组，把过大项拆成多项。
func SplitChatHistory(chatHistory []core.ChatHistoryItem, terminalWidth int) []SplitChatHistoryItem {
	result := []SplitChatHistoryItem{}
	for _, item := range chatHistory {
		result = append(result, splitChatHistoryItem(item, terminalWidth)...)
	}
	return result
}

// estimateContentHeight 估算内容渲染后的终端行数（含折行）。
func estimateContentHeight(content string, terminalWidth int) int {
	if content == "" {
		return 0
	}

	lines := strings.Split(content, "\n")
	totalHeight := 0
	wrapWidth := terminalWidth - 2
	if wrapWidth < 40 {
		wrapWidth = 40
	}
	for _, line := range lines {
		if line == "" {
			totalHeight++ // 空行
			continue
		}
		// 按码点计字符数，贴近 JS 的字符串长度。
		totalHeight += int(math.Ceil(float64(utf8.RuneCountInString(line)) / float64(wrapWidth)))
	}
	return totalHeight
}

// shouldSplitContent 判断内容按估算高度是否需要拆分。
func shouldSplitContent(content string, terminalWidth int) bool {
	return estimateContentHeight(content, terminalWidth) > maxHeightBeforeSplit
}
