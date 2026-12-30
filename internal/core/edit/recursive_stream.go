// 递归流式补全：驱动 LLM 输出编辑结果，按 token 上限保护并注入 apply 令牌。
//
// 来源：core/edit/recursiveStream.ts
package edit

import (
	"context"
	"errors"
	"reflect"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const infiniteStreamSafety = 0.9

var dudPromptLog = core.PromptLog{
	ModelTitle:    "",
	ModelProvider: "",
	Prompt:        "",
	Completion:    "",
}

const recursivePrompt = "Continue EXACTLY where you left"

// RecursiveStreamLLM 是递归流用到的最小 LLM 接口。
type RecursiveStreamLLM interface {
	ProviderName() string
	UnderlyingProviderName() string
	CountTokens(text string) int
	StreamComplete(ctx context.Context, prompt string, options *core.LLMFullCompletionOptions, emit func(string) error) (core.PromptLog, error)
	StreamChat(ctx context.Context, messages []core.ChatMessage, options *core.LLMFullCompletionOptions, messageOptions *core.MessageOption, emit func(core.ChatMessage) error) (core.PromptLog, error)
}

// llmFieldString 通过反射读取 ILLM 实现上的字符串字段（Model / BaseChatSystemMessage 等）。
func llmFieldString(llm any, name string) string {
	value := reflect.ValueOf(llm)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		if field := value.FieldByName(name); field.IsValid() && field.Kind() == reflect.String {
			return field.String()
		}
	}
	return ""
}

// llmMaxTokens 读取 completionOptions.maxTokens；未设置时返回 DEFAULT_MAX_TOKENS。
func llmMaxTokens(llmInst any) int {
	value := reflect.ValueOf(llmInst)
	if value.Kind() == reflect.Pointer && !value.IsNil() {
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		field := value.FieldByName("CompletionOptions")
		if field.IsValid() && field.Kind() == reflect.Struct {
			maxTokens := field.FieldByName("MaxTokens")
			if maxTokens.IsValid() && maxTokens.Kind() == reflect.Ptr && !maxTokens.IsNil() {
				return int(maxTokens.Elem().Int())
			}
		}
	}
	return llm.DefaultMaxTokens
}

// ShouldInjectApplyToken 判断模型是否需要追加 apply 唯一令牌。
func ShouldInjectApplyToken(llm RecursiveStreamLLM) bool {
	model := strings.ToLower(llmFieldString(llm, "Model"))
	return llm.UnderlyingProviderName() == "inception" && strings.Contains(model, "mercury")
}

func appendTokenToLastMessage(messages []core.ChatMessage, token string) []core.ChatMessage {
	if len(messages) == 0 {
		return messages
	}
	lastMessage := messages[len(messages)-1]
	content, ok := lastMessage.Content.(string)
	if !ok {
		return messages
	}
	if strings.HasSuffix(content, token) {
		return messages
	}
	updated := append([]core.ChatMessage(nil), messages...)
	lastMessage.Content = content + token
	updated[len(updated)-1] = lastMessage
	return updated
}

// RecursiveStream 流式产出编辑结果片段（string 或 core.ChatMessage）。
func RecursiveStream(
	ctx context.Context,
	llmInst RecursiveStreamLLM,
	abortController *AbortController,
	streamType string,
	prompt any,
	prediction *core.Prediction,
	currentBuffer string,
	isContinuation bool,
	emit func(any) error,
) error {
	maxTokens := llmMaxTokens(llmInst)
	safeTokens := float64(maxTokens) * infiniteStreamSafety
	totalTokens := 0
	buffer := currentBuffer
	_ = buffer
	_ = prediction
	_ = isContinuation

	injectApplyToken := streamType == "apply" && ShouldInjectApplyToken(llmInst)
	options := &core.LLMFullCompletionOptions{
		BaseCompletionOptions: core.BaseCompletionOptions{
			Raw:        boolPtr(true),
			Prediction: nil,
			Reasoning:  boolPtr(false),
		},
	}

	runCtx := ctx
	if abortController != nil {
		runCtx = abortController.Signal()
	}

	if text, ok := prompt.(string); ok {
		finalPrompt := text
		if injectApplyToken {
			finalPrompt += ApplyUniqueToken
		}
		_, returnErr := llmInst.StreamComplete(runCtx, finalPrompt, options, func(chunk string) error {
			if err := emit(chunk); err != nil {
				return err
			}
			buffer += chunk
			totalTokens += llmInst.CountTokens(chunk)
			if float64(totalTokens) >= safeTokens {
				return errors.New("Token limit reached. File/range likely too large for this edit")
			}
			return nil
		})
		return returnErr
	}

	messages, _ := prompt.([]core.ChatMessage)
	promptMessages := messages
	if injectApplyToken {
		promptMessages = appendTokenToLastMessage(messages, ApplyUniqueToken)
	}
	_, returnErr := llmInst.StreamChat(runCtx, promptMessages, options, nil, func(chunk core.ChatMessage) error {
		if err := emit(chunk); err != nil {
			return err
		}
		rendered := util.RenderChatMessage(chunk)
		buffer += rendered
		totalTokens += llmInst.CountTokens(rendered)
		if float64(totalTokens) >= safeTokens {
			return errors.New("Token limit reached. File/range likely too large for this edit")
		}
		return nil
	})
	return returnErr
}

func boolPtr(v bool) *bool { return &v }
