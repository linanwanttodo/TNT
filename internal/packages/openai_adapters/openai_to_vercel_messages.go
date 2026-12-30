// 本文件：把 OpenAI ChatCompletionMessageParam 列表转成 Vercel AI SDK CoreMessage 列表。
// 来源：packages/openai-adapters/src/openaiToVercelMessages.ts
package openai_adapters

import (
	"encoding/json"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// VercelCoreMessage 是 Vercel AI SDK 的消息（content 为字符串或内容块数组）。
type VercelCoreMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

func jsonStringify(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}

// ConvertOpenAIMessagesToVercel 把 OpenAI 消息列表转成 Vercel CoreMessage：
// assistant 的 tool_calls 转成 {type:"tool-call", toolCallId, toolName, input}，
// tool 结果转成 {type:"tool-result", toolCallId, toolName, output:{type:"text", value}}。
func ConvertOpenAIMessagesToVercel(messages []apis.ChatCompletionMessageParam) []VercelCoreMessage {
	vercelMessages := make([]VercelCoreMessage, 0, len(messages))

	// 第一遍：收集 tool_call_id → 工具名，供 tool 结果块回填 toolName。
	toolCallMap := make(map[string]string)
	for _, msg := range messages {
		if msg.Role == "assistant" {
			for _, tc := range msg.ToolCalls {
				if tc.Type == "function" {
					toolCallMap[tc.ID] = tc.Function.Name
				}
			}
		}
	}

	for _, msg := range messages {
		switch msg.Role {
		case "system":
			content := msg.Content
			if text, ok := content.(string); ok {
				content = text
			} else {
				content = jsonStringify(msg.Content)
			}
			vercelMessages = append(vercelMessages, VercelCoreMessage{Role: "system", Content: content})

		case "user":
			vercelMessages = append(vercelMessages, VercelCoreMessage{Role: "user", Content: msg.Content})

		case "assistant":
			if len(msg.ToolCalls) > 0 {
				contentParts := make([]any, 0, len(msg.ToolCalls)+1)
				if text, ok := msg.Content.(string); ok && text != "" {
					contentParts = append(contentParts, map[string]any{"type": "text", "text": text})
				}
				for _, tc := range msg.ToolCalls {
					if tc.Type != "function" {
						continue
					}
					var input any
					if err := json.Unmarshal([]byte(tc.Function.Arguments), &input); err != nil {
						input = tc.Function.Arguments
					}
					toolCallPart := map[string]any{
						"type":       "tool-call",
						"toolCallId": tc.ID,
						"toolName":   tc.Function.Name,
						"input":      input,
					}
					// Gemini 思考签名存在 extra_content.google.thought_signature 里，转成 providerOptions。
					if google, ok := tc.ExtraContent["google"].(map[string]any); ok {
						if signature, ok := google["thought_signature"].(string); ok && signature != "" {
							toolCallPart["providerOptions"] = map[string]any{
								"google": map[string]any{"thoughtSignature": signature},
							}
						}
					}
					contentParts = append(contentParts, toolCallPart)
				}
				vercelMessages = append(vercelMessages, VercelCoreMessage{Role: "assistant", Content: contentParts})
			} else {
				content := ""
				if text, ok := msg.Content.(string); ok {
					content = text
				}
				vercelMessages = append(vercelMessages, VercelCoreMessage{Role: "assistant", Content: content})
			}

		case "tool":
			toolName := toolCallMap[msg.ToolCallID]
			if toolName == "" {
				toolName = "unknown_tool"
			}
			value := ""
			if text, ok := msg.Content.(string); ok {
				value = text
			} else {
				value = jsonStringify(msg.Content)
			}
			vercelMessages = append(vercelMessages, VercelCoreMessage{
				Role: "tool",
				Content: []any{map[string]any{
					"type":       "tool-result",
					"toolCallId": msg.ToolCallID,
					"toolName":   toolName,
					"output":     map[string]any{"type": "text", "value": value},
				}},
			})
		}
	}

	return vercelMessages
}
