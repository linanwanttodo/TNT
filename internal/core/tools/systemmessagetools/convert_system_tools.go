// 把原生工具调用状态转换为文本形式的系统工具调用与输出消息。
// 来源：core/tools/systemMessageTools/convertSystemTools.ts
package systemmessagetools

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func toolCallStateToSystemToolOutput(state core.ToolCallState) string {
	output := "Tool output for " + state.ToolCall.Function.Name + " tool call:\n\n"
	// TODO: 并行调用时包含 tool call id（会迷惑能力较弱的模型）。
	if state.Status == "canceled" {
		output += tools.CancelledToolCallMessage
	} else if len(state.Output) > 0 {
		output += util.RenderContextItems(state.Output)
	} else {
		output += tools.NoToolCallOutputMessage
	}
	return output
}

// ConvertToolCallStatesToSystemCallsAndOutput 把助手消息里的原生工具调用移到
// 文本内容中，并把每个调用状态渲染成用户消息输出。
func ConvertToolCallStatesToSystemCallsAndOutput(
	originalAssistantMessage core.ChatMessage,
	toolCallStates []core.ToolCallState,
	framework SystemMessageToolsFramework,
) (core.ChatMessage, core.ChatMessage) {
	parts := util.NormalizeToMessageParts(originalAssistantMessage)
	if len(originalAssistantMessage.ToolCalls) > 0 {
		for _, state := range toolCallStates {
			parts = append(parts, core.MessagePart{
				Type: "text",
				Text: framework.ToolCallStateToSystemToolCall(state),
			})
		}
	}

	// 新消息：工具调用已移入 content，去掉原生 toolCalls。
	assistantMessage := originalAssistantMessage
	assistantMessage.Content = parts
	assistantMessage.ToolCalls = nil

	userParts := make([]core.MessagePart, 0)
	if len(toolCallStates) > 0 {
		for _, state := range toolCallStates {
			userParts = append(userParts, core.MessagePart{
				Type: "text",
				Text: toolCallStateToSystemToolOutput(state),
			})
		}
	}
	if len(userParts) == 0 {
		userParts = append(userParts, core.MessagePart{
			Type: "text",
			Text: "Error: no tool output for tool calls",
		})
	}

	userMessage := core.ChatMessage{
		Role:    "user",
		Content: userParts,
	}

	return assistantMessage, userMessage
}
