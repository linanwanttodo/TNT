// 生成轮次后的输入建议：把最近几轮对话交给当前模型，预测用户下一句会输入什么。
// 失败只写日志，不产生任何可见影响。
//
// 来源：extensions/cli/src/session/promptSuggestionGenerator.ts
package session

import (
	"context"
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// suggestionPrompt 与 TS 模板保持一致；$TRANSCRIPT 处替换为最近对话。
const suggestionPrompt = "Predict what the user would type next in this conversation. Answer with ONLY that text: 2-12 words, matching the user's language and phrasing style. Output nothing (empty) when nothing natural comes to mind - never a question, never a polite phrase, never a summary of the conversation.\n\nConversation so far:\n$TRANSCRIPT"

// streamAnyIterator 把 apis 流适配为 utils.ChunkIterator[any]。
type streamAnyIterator struct {
	stream  apis.Stream[apis.ChatCompletionChunk]
	errRead bool
	err     error
}

func (s *streamAnyIterator) Next(ctx context.Context) (any, bool, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case chunk, ok := <-s.stream.Ch:
			if !ok {
				if s.stream.Err != nil && !s.errRead {
					s.errRead = true
					s.err = <-s.stream.Err
				}
				if s.err != nil {
					return nil, false, s.err
				}
				return nil, false, nil
			}
			return chunk, true, nil
		}
	}
}

func (s *streamAnyIterator) Close() {}

// GeneratePromptSuggestion 生成并写入一条输入建议；没有可用模型或任何失败时静默返回。
func GeneratePromptSuggestion(ctx context.Context, recentTurns string) {
	if ctx == nil {
		ctx = context.Background()
	}
	services, ok := engine.TryEngineServices(ctx)
	if !ok || services == nil || services.Model == nil {
		return
	}
	state := services.Model.GetState()
	if state.LlmAPI == nil || state.Model == nil || state.Model.Model == "" {
		return
	}
	llmAPI := state.LlmAPI
	params := apis.ChatCompletionCreateParams{
		Model: state.Model.Model,
		Messages: []apis.ChatCompletionMessageParam{{
			Role:    "user",
			Content: strings.Replace(suggestionPrompt, "$TRANSCRIPT", recentTurns, 1),
		}},
		Stream: true,
	}

	var text strings.Builder
	// 建议是尽力而为：用户中断即结束，其余失败走指数退避后重试。
	// 与 TS 一致，外层 withExponentialBackoff 包住内层的 chatCompletionStreamWithBackoff。
	err := utils.WithExponentialBackoff[any](
		ctx,
		func(retryCtx context.Context) (utils.ChunkIterator[any], error) {
			iterator, err := utils.ChatCompletionStreamWithBackoff(
				retryCtx,
				func(callCtx context.Context, request any) (utils.ChunkIterator[any], error) {
					createParams, ok := request.(apis.ChatCompletionCreateParams)
					if !ok {
						return nil, errors.New("invalid chat completion params")
					}
					return &streamAnyIterator{stream: llmAPI.ChatCompletionStream(callCtx, createParams)}, nil
				},
				params,
				utils.ExponentialBackoffOptions{},
			)
			if err != nil {
				return nil, err
			}
			return iterator, nil
		},
		func(chunk any) error {
			if typed, ok := chunk.(apis.ChatCompletionChunk); ok {
				if len(typed.Choices) > 0 && typed.Choices[0].Delta.Content != nil {
					text.WriteString(*typed.Choices[0].Delta.Content)
				}
			}
			return nil
		},
		utils.ExponentialBackoffOptions{},
	)
	if err != nil {
		util.GetLogger().Debug("Prompt suggestion generation failed", map[string]any{"error": err})
		return
	}
	SetPromptSuggestion(FilterSuggestion(text.String()))
}

// 过滤用的预编译判定（与 TS 正则等价）。
const (
	suggestionMinExcluded = 100
)

// FilterSuggestion 丢弃不该出现在输入框里的回答：关于"建议"的元文本、
// 多句长文、以及过长的文本。
func FilterSuggestion(raw string) string {
	text := strings.TrimSpace(raw)
	// replace(/^["']|["']$/g, "")：去掉开头和结尾各一个引号。
	if len(text) > 0 && (text[0] == '"' || text[0] == '\'') {
		text = text[1:]
	}
	if len(text) > 0 && (text[len(text)-1] == '"' || text[len(text)-1] == '\'') {
		text = text[:len(text)-1]
	}
	if text == "" || utf16Length(text) >= suggestionMinExcluded {
		return ""
	}
	if strings.ContainsAny(text, "\n") {
		return ""
	}
	switch strings.ToLower(text) {
	case "no suggestion", "nothing", "none", "(silence)":
		return ""
	}
	return text
}

// utf16Length 按 JS 字符串长度（UTF-16 码元数）计算，避免代理对计数偏差。
func utf16Length(text string) int {
	length := 0
	for _, r := range text {
		if r >= 0x10000 {
			length += 2
		} else {
			length++
		}
	}
	return length
}

var _ = utf16.RuneLen
var _ = utf8.RuneLen
