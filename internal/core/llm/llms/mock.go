// 文件用途：MockLLM，测试与离线场景使用的假模型（固定补全、脚本化对话流）。
// 来源：core/llm/llms/Mock.ts
package llms

import (
	"context"
	"errors"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// MockLLM 是可脚本化的假模型。
type MockLLM struct {
	*providerBase
	// Completion 是非流式/默认流式补全文本。
	Completion string
	// ChatStreams 是按“用户/工具消息序号”索引的脚本化回复。
	ChatStreams [][]any
}

// NewMockLLM 创建 MockLLM 实例。
func NewMockLLM(options core.LLMOptions) *MockLLM {
	b := newProviderBase("mock", core.LLMOptions{}, options)
	b.TemplateMessages = nil
	m := &MockLLM{providerBase: b, Completion: "Test Completion"}
	if options.RequestOptions != nil && options.RequestOptions.ExtraBodyProperties != nil {
		if raw, ok := options.RequestOptions.ExtraBodyProperties["chatStream"]; ok {
			if list, ok := raw.([]any); ok {
				for _, item := range list {
					if entries, ok := item.([]any); ok {
						m.ChatStreams = append(m.ChatStreams, entries)
					}
				}
			}
		}
	}
	b.streamCompleteHook = func(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
		return emit(m.Completion)
	}
	b.streamChatHook = func(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
		if m.ChatStreams != nil {
			index := 0
			for _, msg := range messages {
				if msg.Role == "user" || msg.Role == "tool" {
					index++
				}
			}
			index--
			if index >= 0 && index < len(m.ChatStreams) {
				for _, entry := range m.ChatStreams[index] {
					switch v := entry.(type) {
					case string:
						switch v {
						case "REPEAT_LAST_MSG":
							if len(messages) == 0 {
								continue
							}
							last := messages[len(messages)-1]
							if err := emit(core.ChatMessage{Role: "assistant", Content: last.Content}); err != nil {
								return err
							}
						case "REPEAT_SYSTEM_MSG":
							content := ""
							for _, msg := range messages {
								if msg.Role == "system" {
									content = utilRenderContent(msg.Content)
									break
								}
							}
							if err := emit(core.ChatMessage{Role: "assistant", Content: content}); err != nil {
								return err
							}
						case "ERROR":
							return errors.New("Intentional error")
						default:
							if err := emit(core.ChatMessage{Role: "assistant", Content: v}); err != nil {
								return err
							}
						}
					case map[string]any:
						if err := emit(chatMessageFromWire(v)); err != nil {
							return err
						}
					case core.ChatMessage:
						if err := emit(v); err != nil {
							return err
						}
					}
				}
			}
			return nil
		}
		for _, ch := range m.Completion {
			if err := emit(core.ChatMessage{Role: "assistant", Content: string(ch)}); err != nil {
				return err
			}
		}
		return nil
	}
	return m
}

// utilRenderContent 把 MessageContent 当作字符串或文本片段拼接。
func utilRenderContent(content any) string {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []core.MessagePart:
		var sb strings.Builder
		for _, part := range v {
			if part.Type == "text" {
				sb.WriteString(part.Text)
			}
		}
		return sb.String()
	default:
		return ""
	}
}
