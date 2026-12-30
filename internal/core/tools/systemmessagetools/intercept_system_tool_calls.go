// 拦截聊天消息流里 markdown 代码块形式的工具调用，并转成标准工具调用增量。
// 来源：core/tools/systemMessageTools/interceptSystemToolCalls.ts
package systemmessagetools

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MessageChunkNext 取出下一批聊天消息与对应日志；done 为 true 表示流结束。
type MessageChunkNext func() (messages []core.ChatMessage, log *core.PromptLog, done bool)

// InterceptSystemToolCalls 拦截消息流里的代码块形式工具调用：
//  1. 跳过非助手消息；
//  2. 拦截形如 ```tool 的文本；
//  3. 逐行解析并产出标准工具调用增量；
//  4. 调用结束后重置状态以支持后续调用。
//
// TS 版是 async generator；Go 版由调用方提供 next 与 emit，返回结束时的日志。
func InterceptSystemToolCalls(
	next MessageChunkNext,
	abortController context.Context,
	systemToolFramework SystemMessageToolsFramework,
	emit func([]core.ChatMessage),
) *core.PromptLog {
	buffer := ""
	var parseState *ToolCallParseState

	for {
		messages, log, done := next()
		if done {
			// 非标准终止导致参数残留时补上收尾括号。
			if parseState != nil && !parseState.Done && len(parseState.ProcessedArgNames) > 0 {
				emit([]core.ChatMessage{{
					Role:      "assistant",
					Content:   "",
					ToolCalls: []core.ToolCallDelta{CreateDelta("", "}", parseState.ToolCallID)},
				}})
			}
			return log
		}

		for _, message := range messages {
			if abortController != nil && abortController.Err() != nil {
				break
			}
			// 跳过非助手消息或已带原生工具调用的消息。
			if message.Role != "assistant" || len(message.ToolCalls) > 0 {
				emit([]core.ChatMessage{message})
				continue
			}

			parts := util.NormalizeToMessageParts(message)

			// 图片输出无法与工具调用并存。
			hasImage := false
			for _, part := range parts {
				if part.Type == "imageUrl" {
					hasImage = true
					break
				}
				if part.Type == "attachment" && part.Attachment != nil && part.Attachment.Kind == "image" {
					hasImage = true
					break
				}
			}
			if hasImage {
				emit([]core.ChatMessage{message})
				continue
			}

			chunks := make([]string, 0)
			for _, part := range parts {
				chunks = append(chunks, SplitAtCodeblocksAndNewLines(part.Text)...)
			}

			for _, chunk := range chunks {
				buffer += chunk
				if parseState == nil {
					detected := DetectToolCallStart(buffer, systemToolFramework)
					if detected.IsInPartialStart {
						continue
					}
					if detected.IsInToolCall {
						parseState = GetInitialToolCallParseState()
						buffer = detected.ModifiedBuffer
					}
				}

				if parseState != nil && !parseState.Done {
					delta, err := systemToolFramework.HandleToolCallBuffer(buffer, parseState)
					if err == nil && delta != nil {
						outgoing := message
						outgoing.Content = ""
						outgoing.ToolCalls = []core.ToolCallDelta{*delta}
						emit([]core.ChatMessage{outgoing})
					}
					// 完成的调用不应终止后续解析，重置状态以处理普通内容或下一次调用。
					if parseState.Done {
						parseState = nil
					}
				} else {
					outgoing := message
					outgoing.Content = []core.MessagePart{{Type: "text", Text: buffer}}
					emit([]core.ChatMessage{outgoing})
				}
				buffer = ""
			}
		}
	}
}
