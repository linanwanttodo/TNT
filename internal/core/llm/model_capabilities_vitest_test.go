// 文件用途：未知模型默认窗口、目录能力、用户配置优先级与 reasoning_effort 透传测试。
// 来源：core/llm/modelCapabilities.vitest.ts
package llm

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/llm_info"
)

func TestUnknownModelDefaults(t *testing.T) {
	t.Run("uses one shared window for core, pruning and the CLI", func(t *testing.T) {
		if DefaultContextLength != 200_000 {
			t.Fatalf("DefaultContextLength = %d", DefaultContextLength)
		}
		if DefaultPruningLength != DefaultContextLength {
			t.Fatalf("DefaultPruningLength = %d", DefaultPruningLength)
		}
		if DefaultOllamaContextLength != 8192 {
			t.Fatalf("DefaultOllamaContextLength = %d", DefaultOllamaContextLength)
		}
	})

	t.Run("gives an unknown model a usable window and output, not an error", func(t *testing.T) {
		got := ResolveModelCapabilities(llm_info.ModelCapabilityInput{Provider: "acme", Model: "acme-ultra-1"})
		if got.ContextLength != 200_000 || got.MaxOutputTokens != 100_000 || got.ContextLengthKnown || got.MaxOutputTokensKnown {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("scales the unknown output default with the window, capped at 128k", func(t *testing.T) {
		cases := []struct {
			window int
			want   int
		}{
			{200_000, 100_000},
			{1_000_000, 128_000},
			{8192, 4096},
			{0, 128_000},
		}
		for _, tc := range cases {
			if got := DefaultMaxOutputTokens(tc.window); got != tc.want {
				t.Fatalf("DefaultMaxOutputTokens(%d) = %d, want %d", tc.window, got, tc.want)
			}
		}
	})

	t.Run("keeps the Ollama floor, configurable in settings", func(t *testing.T) {
		if got := ResolveModelCapabilities(llm_info.ModelCapabilityInput{Provider: "ollama", Model: "qwen3:8b"}).ContextLength; got != 8192 {
			t.Fatalf("got %d", got)
		}
		got := ResolveModelCapabilities(llm_info.ModelCapabilityInput{Provider: "ollama", Model: "qwen3:8b", OllamaContextLength: 32_768}).ContextLength
		if got != 32_768 {
			t.Fatalf("got %d", got)
		}
	})

	t.Run("honors a settings default window for unknown models", func(t *testing.T) {
		got := ResolveModelCapabilities(llm_info.ModelCapabilityInput{Provider: "acme", Model: "acme-ultra-1", DefaultContextLength: 500_000}).ContextLength
		if got != 500_000 {
			t.Fatalf("got %d", got)
		}
	})
}

func TestCatalogueCapabilities(t *testing.T) {
	t.Run("declares DeepSeek at 1M context and 384K output", func(t *testing.T) {
		for _, model := range []string{"deepseek-chat", "deepseek-reasoner"} {
			got := ResolveModelCapabilities(llm_info.ModelCapabilityInput{Provider: "deepseek", Model: model})
			if got.ContextLength != 1_000_000 || got.MaxOutputTokens != 393_216 || !got.ContextLengthKnown || !got.MaxOutputTokensKnown {
				t.Fatalf("%s: got %+v", model, got)
			}
		}
	})

	t.Run("does not invent numbers for an unknown Kimi model", func(t *testing.T) {
		known := ResolveModelCapabilities(llm_info.ModelCapabilityInput{Provider: "moonshot", Model: "kimi-k2.5"})
		if known.ContextLength != 200_000 || known.MaxOutputTokensKnown {
			t.Fatalf("known: got %+v", known)
		}
		unknown := ResolveModelCapabilities(llm_info.ModelCapabilityInput{Provider: "moonshot", Model: "kimi-k9-ultra"})
		if unknown.ContextLength != DefaultContextLength || unknown.ContextLengthKnown {
			t.Fatalf("unknown: got %+v", unknown)
		}
	})

	t.Run("lets the user's model config win over the catalogue", func(t *testing.T) {
		got := ResolveModelCapabilities(llm_info.ModelCapabilityInput{
			Provider:      "deepseek",
			Model:         "deepseek-chat",
			ContextLength: 128_000,
			MaxTokens:     8192,
		})
		if got.ContextLength != 128_000 || got.MaxOutputTokens != 8192 {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("ignores non-positive configured values instead of wedging", func(t *testing.T) {
		got := ResolveModelCapabilities(llm_info.ModelCapabilityInput{
			Provider:      "acme",
			Model:         "acme-ultra-1",
			ContextLength: 0,
			MaxTokens:     -1,
		})
		if got.ContextLength != 200_000 || got.MaxOutputTokens != 100_000 {
			t.Fatalf("got %+v", got)
		}
	})
}

func TestReasoningEffortPassthrough(t *testing.T) {
	body := func(effort string) ChatCompletionBody {
		return ToChatBody(
			[]core.ChatMessage{{Role: "user", Content: "hi"}},
			core.CompletionOptions{Model: "acme-ultra-1", BaseCompletionOptions: core.BaseCompletionOptions{ReasoningEffort: effort}},
			&ProviderFlags{IncludeReasoningEffortField: true},
		)
	}

	t.Run("passes known and unknown levels verbatim", func(t *testing.T) {
		for _, effort := range []string{"minimal", "off", "xhigh", "max", "ultra-deep"} {
			if got := body(effort).ReasoningEffort; got != effort {
				t.Fatalf("effort %q: got %q", effort, got)
			}
		}
	})

	t.Run("omits the field when the caller does not opt in", func(t *testing.T) {
		params := ToChatBody(
			[]core.ChatMessage{{Role: "user", Content: "hi"}},
			core.CompletionOptions{Model: "acme-ultra-1", BaseCompletionOptions: core.BaseCompletionOptions{ReasoningEffort: "high"}},
			&ProviderFlags{},
		)
		if params.ReasoningEffort != "" {
			t.Fatalf("expected no reasoning_effort, got %q", params.ReasoningEffort)
		}
	})
}
