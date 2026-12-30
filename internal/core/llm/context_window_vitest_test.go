// 文件用途：contextWindow 的等价测试（全局覆盖与优先级解析，含 BaseLLM 窗口读取）。
// 来源：core/llm/contextWindow.vitest.ts
package llm

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestResolveContextWindowLength(t *testing.T) {
	defer SetGlobalContextWindow(nil)
	const catalogue = 128_000

	if got := ResolveContextWindowLength(ContextWindowLengthInput{CatalogueContextLength: catalogue, FallbackTokens: 200_000}); got != catalogue {
		t.Fatalf("catalogue should win: %d", got)
	}
	SetGlobalContextWindow(500_000)
	if got := ResolveContextWindowLength(ContextWindowLengthInput{CatalogueContextLength: catalogue, FallbackTokens: 200_000}); got != 500_000 {
		t.Fatalf("global setting should override catalogue: %d", got)
	}
	if got := ResolveContextWindowLength(ContextWindowLengthInput{DeclaredContextLength: 64_000, CatalogueContextLength: catalogue, FallbackTokens: 200_000}); got != 64_000 {
		t.Fatalf("per-model override should win: %d", got)
	}
	SetGlobalContextWindow(nil)
	if got := ResolveContextWindowLength(ContextWindowLengthInput{FallbackTokens: 200_000}); got != 200_000 {
		t.Fatalf("fallback expected: %d", got)
	}
}

func TestBaseLLMContextWindow(t *testing.T) {
	defer SetGlobalContextWindow(nil)
	dummy := func(options LLMOptions) *BaseLLM {
		llm := NewBaseLLM("openai", options)
		return &llm
	}

	llm := dummy(LLMOptions{Model: "dummy-model"})
	if got := llm.ContextLength(); got != 200_000 {
		t.Fatalf("unknown model should plan with the default window, got %d", got)
	}

	SetGlobalContextWindow(600_000)
	if got := GetGlobalContextWindow(); got != 600_000 {
		t.Fatalf("global = %d", got)
	}
	if got := dummy(LLMOptions{Model: "dummy-model"}).ContextLength(); got != 600_000 {
		t.Fatalf("global setting should apply, got %d", got)
	}
	if got := dummy(LLMOptions{Model: "dummy-model", ContextLength: 32_000}).ContextLength(); got != 32_000 {
		t.Fatalf("declared window should win, got %d", got)
	}
	_ = core.ChatMessage{}
}
