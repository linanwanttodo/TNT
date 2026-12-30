// 文件用途：Relace provider 契约测试（provider 名、adapter 委托、prediction 支持）。
// 来源：core/llm/llms/Relace.vitest.ts
package llms

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corellm "github.com/linanwanttodo/TNT/internal/core/llm"
)

func TestRelace(t *testing.T) {
	t.Run("is the provider relace", func(t *testing.T) {
		llm := NewRelace(core.LLMOptions{Model: "instant-apply", APIKey: "anything"})
		if llm.ProviderName() != "relace" {
			t.Errorf("providerName = %s, want relace", llm.ProviderName())
		}
	})

	t.Run("owns no request logic of its own: every request path goes through the OpenAI adapter", func(t *testing.T) {
		llm := NewRelace(core.LLMOptions{Model: "instant-apply", APIKey: "anything"})
		if !reflect.DeepEqual(llm.UseOpenAIAdapterFor, []string{"*"}) {
			t.Errorf("useOpenAIAdapterFor = %v, want [*]", llm.UseOpenAIAdapterFor)
		}
	})

	t.Run("keeps the prediction flag the apply path needs", func(t *testing.T) {
		llm := NewRelace(core.LLMOptions{Model: "instant-apply", APIKey: "anything"})
		if !llm.SupportsPrediction("instant-apply") {
			t.Error("expected SupportsPrediction to be true")
		}
	})

	t.Run("reports missing api key", func(t *testing.T) {
		llm := NewRelace(core.LLMOptions{Model: "instant-apply"})
		if llm.GetConfigurationStatus() != corellm.LLMConfigurationStatusMissingAPIKey {
			t.Errorf("status = %s, want missing api key", llm.GetConfigurationStatus())
		}
		withKey := NewRelace(core.LLMOptions{Model: "instant-apply", APIKey: "anything"})
		if withKey.GetConfigurationStatus() != corellm.LLMConfigurationStatusValid {
			t.Errorf("status = %s, want valid", withKey.GetConfigurationStatus())
		}
	})
}
