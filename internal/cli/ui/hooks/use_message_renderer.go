// 消息渲染器：把一条历史项转成 MemoizedMessage 的属性，并给出 React key
// （Go 侧由调用方用作缓存键）。只有拆分同一条消息产生的续块才隐藏前缀，
// 同角色的第二条消息是新回合，保留自己的标记。
//
// 来源：extensions/cli/src/ui/hooks/useMessageRenderer.tsx
package hooks

import (
	"github.com/linanwanttodo/TNT/internal/cli/ui/components"
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"strconv"

	"github.com/linanwanttodo/TNT/internal/core"
)

// MessageRenderer 对应 useMessageRenderer 返回的 renderMessage。
type MessageRenderer struct{}

// UseMessageRenderer 返回渲染器（TS 版为 useCallback 记忆化）。
func UseMessageRenderer() *MessageRenderer {
	return &MessageRenderer{}
}

// RenderMessage 把一条历史项转成 MemoizedMessage 的输入。
func (r *MessageRenderer) RenderMessage(item core.ChatHistoryItem, index int, _ ...core.ChatHistoryItem) components.MemoizedMessageProps {
	return components.MemoizedMessageProps{
		Item:       item,
		Index:      index,
		HideBullet: false,
	}
}

// RenderSplitMessage 渲染拆分后的历史项：续块隐藏角色前缀。
func (r *MessageRenderer) RenderSplitMessage(item utils.SplitChatHistoryItem, index int, _ ...core.ChatHistoryItem) components.MemoizedMessageProps {
	return components.MemoizedMessageProps{
		Item:       item.ChatHistoryItem,
		Index:      index,
		HideBullet: item.SplitContinuation,
	}
}

// MessageUniqueKey 生成消息的唯一键：role-toolCallIds-index。
func MessageUniqueKey(item core.ChatHistoryItem, index int) string {
	toolCallsKey := ""
	for i, tc := range item.ToolCallStates {
		if i > 0 {
			toolCallsKey += "-"
		}
		toolCallsKey += tc.ToolCallID
	}
	return item.Message.Role + "-" + toolCallsKey + "-" + strconv.Itoa(index)
}
