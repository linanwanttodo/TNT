// 任务分层：小任务只带核心工具，跨文件/重构/长流程的大任务保留完整工程工具面。
package selection

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// largeTaskMinChars 是仅凭请求长度判为大任务的下限。
const largeTaskMinChars = 300

var largeTaskSignals = []string{
	"refactor", "migrate", "architecture", "multiple files", "across the codebase",
	"end-to-end", "rewrite", "project-wide", "whole repo",
	"重构", "迁移", "架构", "多文件", "跨文件", "全仓库", "端到端", "重写",
}

// IsLargeTaskHistory 根据会话里的用户消息判断当前任务是否属于大任务；
// 一旦有一条大任务请求，后续短追问仍保持完整工程工具面。
func IsLargeTaskHistory(history []core.ChatHistoryItem) bool {
	for i := len(history) - 1; i >= 0; i-- {
		item := history[i]
		if item.Hidden || item.Message.Role != "user" {
			continue
		}
		text := utils.StripServedReminders(messageText(item.Message.Content))
		if text == "" {
			continue
		}
		if len([]rune(text)) >= largeTaskMinChars {
			return true
		}
		lower := strings.ToLower(text)
		for _, signal := range largeTaskSignals {
			if strings.Contains(lower, signal) {
				return true
			}
		}
	}
	return false
}

func messageText(content core.MessageContent) string {
	switch value := content.(type) {
	case string:
		return value
	case []core.MessagePart:
		var sb strings.Builder
		for _, part := range value {
			if part.Type == "text" {
				sb.WriteString(part.Text)
			}
		}
		return sb.String()
	case []any:
		var sb strings.Builder
		for _, item := range value {
			if part, ok := item.(core.MessagePart); ok && part.Type == "text" {
				sb.WriteString(part.Text)
			}
		}
		return sb.String()
	}
	return ""
}
