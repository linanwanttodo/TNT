// 文件用途：Deepseek provider 的契约测试（provider 名、适配器委托标记、推理标志与 FIM 能力）。
// 来源：core/llm/llms/Deepseek.vitest.ts
package llms

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestDeepseekProviderContract(t *testing.T) {
	t.Run("provider 名正确", func(t *testing.T) {
		llm := NewDeepseek(core.LLMOptions{Model: "deepseek-coder", APIKey: "anything"})
		if got := llm.ProviderName(); got != "deepseek" {
			t.Fatalf("providerName = %q, want deepseek", got)
		}
	})

	t.Run("所有请求路径都走 OpenAI 适配器", func(t *testing.T) {
		llm := NewDeepseek(core.LLMOptions{Model: "deepseek-coder", APIKey: "anything"})
		if len(llm.UseOpenAIAdapterFor) != 1 || llm.UseOpenAIAdapterFor[0] != "*" {
			t.Fatalf("useOpenAIAdapterFor = %v, want [*]", llm.UseOpenAIAdapterFor)
		}
	})

	t.Run("保留推理字段与推理强度开关", func(t *testing.T) {
		llm := NewDeepseek(core.LLMOptions{Model: "deepseek-coder", APIKey: "anything"})
		if !llm.SupportsReasoningContentField {
			t.Fatal("supportsReasoningContentField = false, want true")
		}
		if !llm.SupportsReasoningEffort("deepseek-coder") {
			t.Fatal("supportsReasoningEffort(deepseek-coder) = false, want true")
		}
	})

	t.Run("保留适配器实现的 FIM 能力", func(t *testing.T) {
		llm := NewDeepseek(core.LLMOptions{Model: "deepseek-coder", APIKey: "anything"})
		if !llm.SupportsFim() {
			t.Fatal("supportsFim() = false, want true")
		}
	})
}
