// 文件用途：Moonshot provider 契约测试（provider 名、adapter 委托、reasoning_content、FIM）。
// 来源：core/llm/llms/Moonshot.vitest.ts
package llms

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestMoonshot(t *testing.T) {
	t.Run("is the provider moonshot", func(t *testing.T) {
		// TS 里此用例校验 LLMClasses 注册表解析到 Moonshot；注册表（llms/index.go）
		// 由 06.4 落盘，这里先校验构造函数产出的 provider 标识。
		llm := NewMoonshot(core.LLMOptions{Model: "kimi-k2", APIKey: "anything"})
		if llm.ProviderName() != "moonshot" {
			t.Errorf("providerName = %s, want moonshot", llm.ProviderName())
		}
	})

	t.Run("owns no request logic of its own: every request path goes through the OpenAI adapter", func(t *testing.T) {
		llm := NewMoonshot(core.LLMOptions{Model: "kimi-k2", APIKey: "anything"})
		if !reflect.DeepEqual(llm.UseOpenAIAdapterFor, []string{"*"}) {
			t.Errorf("useOpenAIAdapterFor = %v, want [*]", llm.UseOpenAIAdapterFor)
		}
	})

	t.Run("reads reasoning_content only for kimi models", func(t *testing.T) {
		kimi := NewMoonshot(core.LLMOptions{Model: "kimi-k2", APIKey: "anything"})
		if !kimi.SupportsReasoningContentField {
			t.Error("expected kimi-k2 to enable supportsReasoningContentField")
		}
		legacy := NewMoonshot(core.LLMOptions{Model: "moonshot-v1-8k", APIKey: "anything"})
		if legacy.SupportsReasoningContentField {
			t.Error("expected moonshot-v1-8k to disable supportsReasoningContentField")
		}
	})

	t.Run("keeps the fill-in-the-middle capability the adapter implements", func(t *testing.T) {
		llm := NewMoonshot(core.LLMOptions{Model: "kimi-k2", APIKey: "anything"})
		if !llm.SupportsFim() {
			t.Error("expected SupportsFim to be true")
		}
	})
}
