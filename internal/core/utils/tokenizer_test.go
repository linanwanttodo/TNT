// tokenizer 自检：窗口解析、历史/工具计数与上下文校验的边界行为。
// 来源：core/utils/tokenizer.ts（对应 TS 测试分属 extensions/cli，另行移植）
package utils

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestTokenizerModelWindowSelection(t *testing.T) {
	nested := func(context, maxTokens float64) *ModelCompletionOptions {
		return &ModelCompletionOptions{ContextLength: &context, MaxTokens: &maxTokens}
	}
	ptr := func(v float64) *float64 { return &v }

	cases := []struct {
		name    string
		model   ModelConfig
		wantCtx int
		wantMax int
	}{
		{
			name:    "default nested context",
			model:   ModelConfig{Provider: "openai", Model: "test", DefaultCompletionOptions: nested(8192, 0)},
			wantCtx: 8192,
			wantMax: 4096,
		},
		{
			name:    "model-level context wins",
			model:   ModelConfig{Provider: "openai", Model: "test", ContextLength: ptr(1_000_000), DefaultCompletionOptions: nested(8192, 0)},
			wantCtx: 1_000_000,
			wantMax: 128_000,
		},
		{
			name:    "unknown model uses default window",
			model:   ModelConfig{Provider: "openai", Model: "test"},
			wantCtx: DefaultContextLength,
			wantMax: 100_000,
		},
		{
			name:    "ollama uses ollama default window",
			model:   ModelConfig{Provider: "ollama", Model: "llama3"},
			wantCtx: DefaultOllamaContextLength,
			wantMax: 4096,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := GetModelContextLimit(tc.model, nil); got != tc.wantCtx {
				t.Fatalf("context limit = %d, want %d", got, tc.wantCtx)
			}
			if got := GetModelMaxTokens(tc.model, nil); got != tc.wantMax {
				t.Fatalf("max tokens = %d, want %d", got, tc.wantMax)
			}
		})
	}
}

func TestCountChatHistoryItemTokens(t *testing.T) {
	model := ModelConfig{Provider: "openai", Model: "test"}

	stringItem := core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "user", Content: "Hello world"},
	}
	if got := CountChatHistoryItemTokens(stringItem, model); got != 5 {
		t.Fatalf("string content tokens = %d, want 5", got)
	}

	imageItem := core.ChatHistoryItem{
		Message: core.ChatMessage{
			Role: "user",
			Content: []core.MessagePart{
				{Type: "text", Text: "Hello"},
				{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "test.jpg"}},
			},
		},
	}
	if got := CountChatHistoryItemTokens(imageItem, model); got != 1028 {
		t.Fatalf("image content tokens = %d, want 1028", got)
	}
}

func TestValidateContextLength(t *testing.T) {
	window := 1000.0
	model := ModelConfig{Provider: "openai", Model: "test", ContextLength: &window}

	ok := ValidateContextLength(ValidateContextLengthParams{ChatHistory: nil, Model: model})
	if !ok.IsValid {
		t.Fatalf("空历史应有效，得到错误：%s", ok.Error)
	}
	if ok.ContextLimit != 1000 || ok.MaxTokens != 936 {
		t.Fatalf("窗口/输出预算 = %d/%d, want 1000/936", ok.ContextLimit, ok.MaxTokens)
	}

	tooLong := ValidateContextLength(ValidateContextLengthParams{
		ChatHistory: []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: strings.Repeat("a", 8000)}},
		},
		Model: model,
	})
	if tooLong.IsValid {
		t.Fatalf("超长历史应校验失败")
	}
	if !strings.Contains(tooLong.Error, "No output capacity remains") {
		t.Fatalf("错误文案不符：%q", tooLong.Error)
	}
	if tooLong.MaxTokens != 0 {
		t.Fatalf("剩余输出预算应为 0，得到 %d", tooLong.MaxTokens)
	}
}
