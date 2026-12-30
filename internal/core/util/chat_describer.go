// 会话标题描述器：把用户第一条消息交给模型，生成一句任务式短句当标题。
//
// 来源：core/util/chatDescriber.ts
package util

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
)

const defaultChatDescriberPrompt = "Given the following conversation start, reply with one short declarative sentence that states what the user wants to accomplish, phrased like a task (for example: 修复文档站侧边栏选中样式 or Fix the sidebar selected-item style). Use the same language as the message, at most 20 words, no ending punctuation, no quotes, no extra text.\n\n"

// ChatDescriber 用模型生成会话标题。
type ChatDescriber struct {
	MaxTokens int
	// Prompt 为 nil 时禁用描述器；设置后立即生效。
	Prompt *string
}

// Describer 是默认实例（TS 的 ChatDescriber 静态成员）。
var Describer = &ChatDescriber{
	MaxTokens: 48,
	Prompt:    stringPtr(defaultChatDescriberPrompt),
}

func stringPtr(value string) *string { return &value }

// Describe 用传入模型生成标题；prompt 缺失或清理后消息为空时返回空串。
func (c *ChatDescriber) Describe(ctx context.Context, model ChatModel, completionOptions *core.LLMFullCompletionOptions, message string) (string, error) {
	if c.Prompt == nil || *c.Prompt == "" {
		return "", nil
	}
	message = RemoveCodeBlocksAndTrim(message)
	if message == "" {
		return "", nil
	}
	if completionOptions == nil {
		completionOptions = &core.LLMFullCompletionOptions{}
	}
	maxTokens := c.MaxTokens
	completionOptions.MaxTokens = &maxTokens

	titleResponse, err := model.Chat(ctx, []core.ChatMessage{{
		Role:    "user",
		Content: *c.Prompt + message,
	}}, completionOptions)
	if err != nil {
		return "", err
	}
	return RemoveQuotesAndEscapes(renderChatMessageInline(titleResponse)), nil
}

// BaseLlmAPI 是 CLI 侧非流式补全接口（TS 用 any 以规避 import 依赖）。
// shortcut: 签名是按 TS 用法推断的，待 batch 05 的 BaseLlmApi 落盘后对齐。
type BaseLlmAPI interface {
	ChatCompletionNonStream(ctx context.Context, options map[string]any) (map[string]any, error)
}

// DescribeWithBaseLlmAPI 是 CLI 专用版本，直接调用 BaseLlmApi 的非流式补全。
func (c *ChatDescriber) DescribeWithBaseLlmAPI(ctx context.Context, llmAPI BaseLlmAPI, modelConfig map[string]any, message string) (string, error) {
	if c.Prompt == nil || *c.Prompt == "" {
		return "", nil
	}
	message = RemoveCodeBlocksAndTrim(message)
	if message == "" {
		return "", nil
	}

	// 单条 user 消息的 unified history 转 OpenAI 格式结果就是它本身。
	// shortcut: 内联 messageConversion.convertFromUnifiedHistory 的最简分支。
	openAI := []map[string]string{{"role": "user", "content": *c.Prompt + message}}
	options := map[string]any{
		"model":      modelConfig["model"],
		"messages":   openAI,
		"max_tokens": c.MaxTokens,
		"stream":     false,
	}
	response, err := llmAPI.ChatCompletionNonStream(ctx, options)
	if err != nil {
		return "", nil
	}
	choices, _ := response["choices"].([]any)
	if len(choices) == 0 {
		return "", nil
	}
	choice, _ := choices[0].(map[string]any)
	messageMap, _ := choice["message"].(map[string]any)
	content, _ := messageMap["content"].(string)
	if content == "" {
		return "", nil
	}
	return RemoveQuotesAndEscapes(content), nil
}
