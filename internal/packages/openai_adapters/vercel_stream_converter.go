// 文件说明：把 Vercel AI SDK 的流事件转换为 OpenAI ChatCompletionChunk
// （文本/推理增量、工具调用分片、终态用量与错误事件）。
// 来源：packages/openai-adapters/src/vercelStreamConverter.ts
package openai_adapters

import (
	"errors"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// VercelUsage 是 Vercel AI SDK 的 token 用量；Input/OutputTokens 缺省按 0 处理。
type VercelUsage struct {
	InputTokens       int                      `json:"inputTokens,omitempty"`
	OutputTokens      int                      `json:"outputTokens,omitempty"`
	TotalTokens       *int                     `json:"totalTokens,omitempty"`
	InputTokenDetails *VercelInputTokenDetails `json:"inputTokenDetails,omitempty"`
}

// VercelInputTokenDetails 携带缓存读写 token 明细。
type VercelInputTokenDetails struct {
	CacheReadTokens  *int `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens *int `json:"cacheWriteTokens,omitempty"`
}

// VercelThoughtSignature 是 provider metadata 里的思考签名载体。
type VercelThoughtSignature struct {
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
}

// VercelProviderMetadata 是 tool-call 事件附带的 provider 元数据。
type VercelProviderMetadata struct {
	Google *VercelThoughtSignature `json:"google,omitempty"`
	Vertex *VercelThoughtSignature `json:"vertex,omitempty"`
}

// VercelStreamPart 是 Vercel AI SDK 流事件的统一表示；Type 决定哪些字段有效。
// TS 侧是判别联合，Go 侧合并成一个结构体便于流式解码。
type VercelStreamPart struct {
	Type             string                  `json:"type"`
	ID               string                  `json:"id,omitempty"`
	Text             string                  `json:"text,omitempty"`
	ToolCallID       string                  `json:"toolCallId,omitempty"`
	ToolName         string                  `json:"toolName,omitempty"`
	Input            map[string]any          `json:"input,omitempty"`
	ProviderMetadata *VercelProviderMetadata `json:"providerMetadata,omitempty"`
	Delta            string                  `json:"delta,omitempty"`
	Result           any                     `json:"result,omitempty"`
	Response         any                     `json:"response,omitempty"`
	Usage            *VercelUsage            `json:"usage,omitempty"`
	TotalUsage       *VercelUsage            `json:"totalUsage,omitempty"`
	FinishReason     string                  `json:"finishReason,omitempty"`
	Reason           string                  `json:"reason,omitempty"`
	Error            any                     `json:"error,omitempty"`
	RawValue         any                     `json:"rawValue,omitempty"`
	Source           any                     `json:"source,omitempty"`
	File             any                     `json:"file,omitempty"`
}

// VercelStreamConverterOptions 是转换选项。
type VercelStreamConverterOptions struct {
	Model string
}

// ConvertVercelStreamPart 把一个 Vercel 流事件转换成 OpenAI ChatCompletionChunk。
// 不映射到 chunk 的事件（start-step、finish-step 等）返回 nil。
func ConvertVercelStreamPart(part VercelStreamPart, options VercelStreamConverterOptions) (*apis.ChatCompletionChunk, error) {
	model := options.Model
	zeroIndex := 0

	switch part.Type {
	case "text-delta":
		text := part.Text
		chunk := ChatChunk(ChatChunkOptions{
			Content: &text,
			Model:   model,
		})
		return &chunk, nil

	case "reasoning-delta":
		text := part.Text
		chunk := ChatChunkFromDelta(ChatChunkFromDeltaOptions{
			Delta: apis.ChatCompletionDelta{
				Role:             "assistant",
				ReasoningContent: &text,
			},
			Model: model,
		})
		return &chunk, nil

	case "tool-input-start":
		// 首个分片携带 id 与函数名，与 OpenAI 流式工具调用格式一致。
		chunk := ChatChunkFromDelta(ChatChunkFromDeltaOptions{
			Delta: apis.ChatCompletionDelta{
				ToolCalls: []apis.ChatCompletionMessageToolCall{{
					Index: &zeroIndex,
					ID:    part.ID,
					Type:  "function",
					Function: apis.ToolCallFunction{
						Name:      part.ToolName,
						Arguments: "",
					},
				}},
			},
			Model: model,
		})
		return &chunk, nil

	case "tool-input-delta":
		chunk := ChatChunkFromDelta(ChatChunkFromDeltaOptions{
			Delta: apis.ChatCompletionDelta{
				ToolCalls: []apis.ChatCompletionMessageToolCall{{
					Index: &zeroIndex,
					Function: apis.ToolCallFunction{
						Arguments: part.Delta,
					},
				}},
			},
			Model: model,
		})
		return &chunk, nil

	case "tool-call":
		var thoughtSignature string
		if part.ProviderMetadata != nil {
			if g := part.ProviderMetadata.Google; g != nil {
				thoughtSignature = g.ThoughtSignature
			} else if v := part.ProviderMetadata.Vertex; v != nil {
				thoughtSignature = v.ThoughtSignature
			}
		}
		if thoughtSignature == "" {
			return nil, nil
		}
		// 只补 extra_content；参数已通过 tool-input-delta 流式发出。
		chunk := ChatChunkFromDelta(ChatChunkFromDeltaOptions{
			Delta: apis.ChatCompletionDelta{
				ToolCalls: []apis.ChatCompletionMessageToolCall{{
					Index: &zeroIndex,
					ExtraContent: map[string]any{
						"google": map[string]any{"thought_signature": thoughtSignature},
					},
				}},
			},
			Model: model,
		})
		return &chunk, nil

	case "finish":
		finishReason := FinishReasonFromProvider(part.FinishReason)
		if finishReason == nil {
			stop := "stop"
			finishReason = &stop
		}
		if part.TotalUsage != nil {
			inputTokens := part.TotalUsage.InputTokens
			outputTokens := part.TotalUsage.OutputTokens
			totalTokens := inputTokens + outputTokens
			if part.TotalUsage.TotalTokens != nil {
				totalTokens = *part.TotalUsage.TotalTokens
			}
			var promptDetails *apis.PromptTokensDetails
			if details := part.TotalUsage.InputTokenDetails; details != nil && details.CacheReadTokens != nil {
				read := *details.CacheReadTokens
				write := 0
				if details.CacheWriteTokens != nil {
					write = *details.CacheWriteTokens
				}
				promptDetails = &apis.PromptTokensDetails{
					CachedTokens:     read,
					CacheReadTokens:  read,
					CacheWriteTokens: write,
				}
			}
			// finish_reason 随用量一起返回："length" 是调用方可恢复的截断信号，
			// 只报用量的 chunk 会把它丢掉。
			chunk := ChatChunk(ChatChunkOptions{
				Content:      nil,
				Model:        model,
				FinishReason: finishReason,
				Usage: &apis.CompletionUsage{
					PromptTokens:        inputTokens,
					CompletionTokens:    outputTokens,
					TotalTokens:         totalTokens,
					PromptTokensDetails: promptDetails,
				},
			})
			return &chunk, nil
		}
		chunk := ChatChunk(ChatChunkOptions{
			Content:      nil,
			Model:        model,
			FinishReason: finishReason,
		})
		return &chunk, nil

	case "error":
		if part.Error == nil {
			return nil, errors.New("vercel stream error")
		}
		if err, ok := part.Error.(error); ok {
			return nil, err
		}
		return nil, errors.New(fmt.Sprint(part.Error))

	case "text-start", "text-end", "reasoning-start", "reasoning-end",
		"source", "file", "tool-input-end", "tool-result",
		"start-step", "finish-step", "start", "abort", "raw":
		return nil, nil

	default:
		return nil, nil
	}
}

// ConvertVercelStream 把一整条 Vercel 事件流转换成 OpenAI chunk 流。
func ConvertVercelStream(in apis.Stream[VercelStreamPart], options VercelStreamConverterOptions) apis.Stream[apis.ChatCompletionChunk] {
	out := make(chan apis.ChatCompletionChunk)
	errCh := make(chan error, 1)

	go func() {
		defer close(out)
		defer close(errCh)
		for part := range in.Ch {
			chunk, err := ConvertVercelStreamPart(part, options)
			if err != nil {
				errCh <- err
				return
			}
			if chunk != nil {
				out <- *chunk
			}
		}
		if in.Err != nil {
			if err := <-in.Err; err != nil {
				errCh <- err
			}
		}
	}()

	return apis.Stream[apis.ChatCompletionChunk]{Ch: out, Err: errCh}
}
