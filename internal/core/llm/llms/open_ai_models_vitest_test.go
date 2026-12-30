// 文件用途：OpenAI 模型族判断测试（o 系列与 gpt-5+）。
// 来源：core/llm/llms/OpenAIModels.vitest.ts
package llms

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestOpenAIModelFamilies(t *testing.T) {
	llm := NewOpenAI(core.LLMOptions{Model: "o3-mini"})

	t.Run("identifies correct o-series and gpt-5+ models", func(t *testing.T) {
		cases := []string{
			"o4-mini", "o3-mini", "o1-mini", "o1", "o3",
			"o5-mini", "o6", "o77", "o54-mini",
			"gpt-5", "gpt-5.4", "gpt-5.4-mini", "gpt-5.4-pro",
			"gpt-6", "gpt-7-turbo",
		}
		for _, model := range cases {
			if !llm.IsOSeriesOrGpt5PlusModel(model) {
				t.Errorf("expected %q to be an o-series / gpt-5+ model", model)
			}
		}
	})

	t.Run("identifies incorrect o-series models", func(t *testing.T) {
		cases := []string{
			"gpt-o4-mini", "gpt-4.5", "gpt-4.1",
			"os1", "so1", "ao31", "1os",
		}
		for _, model := range cases {
			if llm.IsOSeriesOrGpt5PlusModel(model) {
				t.Errorf("expected %q not to be an o-series / gpt-5+ model", model)
			}
		}
	})
}
