// 请求消息组装：把统一历史、system 字段、历史内更新与环境快照拼成线协议消息。
// 更新用 user 角色的 <system-update> 包裹（OpenAI 兼容服务会挪走或丢掉历史中段的
// system 消息，Anthropic 只提升首条 system），环境快照放在第一条 user 消息头部。
//
// 来源：core/stream/requestMessages.ts
package stream

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

const (
	updateOpen    = "<system-update>"
	updateClose   = "</system-update>"
	reminderOpen  = "<system-reminder>"
	reminderClose = "</system-reminder>"
)

// FormatInHistoryUpdate 把历史内更新文本包进 <system-update> 标记。
func FormatInHistoryUpdate(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	return updateOpen + "\n" + trimmed + "\n" + updateClose
}

// FormatTailReminder 标记请求尾部的上下文，表明它是 harness 自己的提示而非用户输入。
func FormatTailReminder(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	return reminderOpen + "\n" + trimmed + "\n" + reminderClose
}

// InHistoryUpdate 是一条带历史位置的历史内更新。
type InHistoryUpdate struct {
	Text string
	// At 是插入位置（历史下标）；超出末尾的落在末尾。
	At int
}

// ComposeRequestMessagesOptions 是请求消息组装的入参。
type ComposeRequestMessagesOptions struct {
	ChatHistory        []core.ChatHistoryItem
	SystemMessage      string
	Updates            []InHistoryUpdate
	EnvironmentContext *string
}

func prependEnvironment(message coreutil.ChatCompletionMessageParam, environmentContext string) coreutil.ChatCompletionMessageParam {
	switch content := message.Content.(type) {
	case string:
		message.Content = environmentContext + "\n\n" + content
		return message
	case []core.MessagePart:
		parts := make([]any, 0, len(content)+1)
		parts = append(parts, core.MessagePart{Type: "text", Text: environmentContext})
		for _, part := range content {
			parts = append(parts, part)
		}
		message.Content = parts
		return message
	case []any:
		parts := make([]any, 0, len(content)+1)
		parts = append(parts, map[string]any{"type": "text", "text": environmentContext})
		parts = append(parts, content...)
		message.Content = parts
		return message
	}
	return message
}

// ComposeRequestMessages 从统一历史 + system 字段 + 历史内更新 + 环境快照构建请求消息。
func ComposeRequestMessages(options ComposeRequestMessagesOptions) []coreutil.ChatCompletionMessageParam {
	messages := []coreutil.ChatCompletionMessageParam{
		{Role: "system", Content: options.SystemMessage},
	}

	// 更新按锚点分组，一次遍历历史即可在产生位置插入；
	// 越界锚点落在末尾（历史被裁剪时唯一安全的位置）。
	updatesByAnchor := map[int][]string{}
	for _, update := range options.Updates {
		text := FormatInHistoryUpdate(update.Text)
		if text == "" {
			continue
		}
		at := update.At
		if at < 0 {
			at = 0
		}
		if at > len(options.ChatHistory) {
			at = len(options.ChatHistory)
		}
		updatesByAnchor[at] = append(updatesByAnchor[at], text)
	}

	environmentDelivered := options.EnvironmentContext == nil
	deliverEnvironmentIfNeeded := func() {
		if environmentDelivered || options.EnvironmentContext == nil {
			return
		}
		messages = append(messages, coreutil.ChatCompletionMessageParam{
			Role:    "user",
			Content: *options.EnvironmentContext,
		})
		environmentDelivered = true
	}

	for index := 0; index <= len(options.ChatHistory); index++ {
		if index == len(options.ChatHistory) {
			// 末尾既是针对当前尾部的更新锚点，也是没有 user 消息时环境快照的落点。
			deliverEnvironmentIfNeeded()
		}
		for _, text := range updatesByAnchor[index] {
			messages = append(messages, coreutil.ChatCompletionMessageParam{Role: "user", Content: text})
		}
		if index == len(options.ChatHistory) {
			break
		}

		// 宿主可能把与请求头相同的系统提示词也写进历史（tnt serve 会），
		// 以请求头为准，重复发送会出现两条 system 消息。
		if index == 0 && options.ChatHistory[index].Message.Role == "system" {
			continue
		}

		conversion, err := coreutil.ConvertFromUnifiedHistory([]core.ChatHistoryItem{options.ChatHistory[index]})
		if err != nil {
			continue
		}
		if !environmentDelivered && options.ChatHistory[index].Message.Role == "user" && !options.ChatHistory[index].Hidden {
			firstUser := -1
			for i := range conversion {
				if conversion[i].Role == "user" {
					firstUser = i
					break
				}
			}
			if firstUser >= 0 {
				conversion[firstUser] = prependEnvironment(conversion[firstUser], *options.EnvironmentContext)
				environmentDelivered = true
			}
		}
		messages = append(messages, conversion...)
	}
	return messages
}

// toAPIMessageParams 把历史转换包的 OpenAI 消息转成适配器包的请求消息类型。
func toAPIMessageParams(messages []coreutil.ChatCompletionMessageParam) []apis.ChatCompletionMessageParam {
	out := make([]apis.ChatCompletionMessageParam, 0, len(messages))
	for _, message := range messages {
		converted := apis.ChatCompletionMessageParam{
			Role:       message.Role,
			Content:    message.Content,
			ToolCallID: message.ToolCallID,
		}
		for _, toolCall := range message.ToolCalls {
			converted.ToolCalls = append(converted.ToolCalls, apis.ChatCompletionMessageToolCall{
				ID:   toolCall.ID,
				Type: toolCall.Type,
				Function: apis.ToolCallFunction{
					Name:      toolCall.Function.Name,
					Arguments: toolCall.Function.Arguments,
				},
				ExtraContent: asMap(toolCall.ExtraContent),
			})
		}
		out = append(out, converted)
	}
	return out
}

func asMap(value any) map[string]any {
	if value == nil {
		return nil
	}
	if m, ok := value.(map[string]any); ok {
		return m
	}
	return nil
}
