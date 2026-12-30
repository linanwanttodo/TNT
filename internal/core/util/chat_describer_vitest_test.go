// 会话标题描述器测试：prompt 缺失、空消息、maxTokens 写入、响应清理与错误传播。
// 来源：core/util/chatDescriber.vitest.ts
package util

import (
	"context"
	"errors"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type fakeDescriberModel struct {
	messages [][]core.ChatMessage
	content  string
	err      error
}

func (f *fakeDescriberModel) Chat(_ context.Context, messages []core.ChatMessage, _ *core.LLMFullCompletionOptions) (core.ChatMessage, error) {
	f.messages = append(f.messages, messages)
	if f.err != nil {
		return core.ChatMessage{}, f.err
	}
	return core.ChatMessage{Role: "assistant", Content: f.content}, nil
}

const testDescriberPrompt = "Given the following... please reply with a short summary that is 4-12 words in length, you should summarize what the user is asking for OR what the user is trying to accomplish. You should only respond with the summary, no additional text or explanation, you don't need ending punctuation.\n\n"

func withDescriberPrompt(prompt *string) func() {
	original := Describer.Prompt
	Describer.Prompt = prompt
	return func() { Describer.Prompt = original }
}

func TestChatDescriberDescribe(t *testing.T) {
	ctx := context.Background()

	t.Run("should return undefined if ChatDescriber.prompt is undefined", func(t *testing.T) {
		restore := withDescriberPrompt(nil)
		defer restore()
		model := &fakeDescriberModel{content: "should not be used"}
		result, err := Describer.Describe(ctx, model, &core.LLMFullCompletionOptions{}, "Test message")
		if err != nil || result != "" {
			t.Errorf("Describe = %q, %v; want empty, nil", result, err)
		}
		if len(model.messages) != 0 {
			t.Error("model should not be called when prompt is nil")
		}
	})

	t.Run("should return undefined if message is empty after cleaning", func(t *testing.T) {
		restore := withDescriberPrompt(stringPtr(testDescriberPrompt))
		defer restore()
		model := &fakeDescriberModel{content: "x"}
		result, err := Describer.Describe(ctx, model, &core.LLMFullCompletionOptions{}, "   ")
		if err != nil || result != "" {
			t.Errorf("Describe = %q, %v; want empty, nil", result, err)
		}
		if len(model.messages) != 0 {
			t.Error("model should not be called for empty message")
		}
	})

	t.Run("should set completionOptions.maxTokens to ChatDescriber.maxTokens", func(t *testing.T) {
		restore := withDescriberPrompt(stringPtr(testDescriberPrompt))
		defer restore()
		temperature := 0.7
		options := &core.LLMFullCompletionOptions{}
		options.Temperature = &temperature
		model := &fakeDescriberModel{content: "Test response"}
		if _, err := Describer.Describe(ctx, model, options, "Test message"); err != nil {
			t.Fatal(err)
		}
		if options.MaxTokens == nil || *options.MaxTokens != Describer.MaxTokens {
			t.Errorf("maxTokens = %v, want %d", options.MaxTokens, Describer.MaxTokens)
		}
	})

	t.Run("should return processed content from the model response", func(t *testing.T) {
		restore := withDescriberPrompt(stringPtr(testDescriberPrompt))
		defer restore()
		model := &fakeDescriberModel{content: `"Model response content"`}
		result, err := Describer.Describe(ctx, model, &core.LLMFullCompletionOptions{}, "Test message")
		if err != nil {
			t.Fatal(err)
		}
		if result != "Model response content" {
			t.Errorf("result = %q, want %q", result, "Model response content")
		}
	})

	t.Run("should propagate error if model.chat throws an error", func(t *testing.T) {
		restore := withDescriberPrompt(stringPtr(testDescriberPrompt))
		defer restore()
		model := &fakeDescriberModel{err: errors.New("model failed")}
		if _, err := Describer.Describe(ctx, model, &core.LLMFullCompletionOptions{}, "Test message"); err == nil {
			t.Error("expected error from model.Chat")
		}
	})
}
