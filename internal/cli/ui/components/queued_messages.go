// 排队消息：当前回合结束后要发送的消息列表，只读单行预览，操作键在编辑器侧。
//
// 来源：extensions/cli/src/ui/components/QueuedMessages.tsx
package components

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const queuedMaxPreview = 80

var queuedWhitespacePattern = regexp.MustCompile(`\s+`)

// PreviewQueuedMessage 把消息压成一行，避免粘贴的多行内容把停靠区顶出屏幕。
func PreviewQueuedMessage(text string) string {
	flat := strings.TrimSpace(queuedWhitespacePattern.ReplaceAllString(text, " "))
	runes := []rune(flat)
	if len(runes) > queuedMaxPreview {
		return string(runes[:queuedMaxPreview]) + "..."
	}
	return flat
}

// QueuedMessagesProps 是排队消息列表属性。
type QueuedMessagesProps struct {
	Messages []stream.QueuedMessage
}

// RenderQueuedMessages 渲染排队消息；队列为空时返回空串。
func RenderQueuedMessages(props QueuedMessagesProps) string {
	if len(props.Messages) == 0 {
		return ""
	}
	theme := compDefaultTheme
	rows := make([]string, 0, len(props.Messages))
	for index, message := range props.Messages {
		isLast := index == len(props.Messages)-1
		row := "  " +
			compStyle(i18n.T("composer.queuedLabel", nil), theme.Text.Secondary, "", false, false, false, false, true) +
			compStyle(compSanitizeTerminalText(PreviewQueuedMessage(message.Message)), theme.Text.Primary, "", false, false, false, false, false)
		if isLast {
			row += compStyle("  "+i18n.T("composer.queuedHint", map[string]any{"count": len(props.Messages)}), theme.Text.Secondary, "", false, false, false, false, true)
		}
		rows = append(rows, row)
	}
	return strings.Join(rows, "\n")
}
