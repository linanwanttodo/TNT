// 文件用途：zAI provider 测试（注册表解析、适配器代理集、GLM 思考字段、默认端点）。
// 来源：core/llm/llms/zAI.vitest.ts
package llms

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestZAI(t *testing.T) {
	t.Run("is the class LLMClasses resolves for the zAI provider", func(t *testing.T) {
		var found *LLMClass
		for i := range LLMClasses {
			if LLMClasses[i].ProviderName == "zAI" {
				found = &LLMClasses[i]
				break
			}
		}
		if found == nil {
			t.Fatal("zAI provider not registered")
		}
		instance := found.New(core.LLMOptions{Model: "glm-5", APIKey: "anything"})
		if _, ok := instance.(*ZAI); !ok {
			t.Fatalf("expected *ZAI, got %T", instance)
		}
	})

	t.Run("owns no request logic of its own: every request path goes through the OpenAI adapter", func(t *testing.T) {
		llm := NewZAI(core.LLMOptions{Model: "glm-5", APIKey: "anything"})
		if !reflect.DeepEqual(llm.UseOpenAIAdapterFor, []string{"*"}) {
			t.Fatalf("got %v", llm.UseOpenAIAdapterFor)
		}
	})

	t.Run("reads GLM's reasoning_content field only for the generations that think", func(t *testing.T) {
		thinking := NewZAI(core.LLMOptions{Model: "glm-5", APIKey: "anything"})
		if !thinking.SupportsReasoningContentField {
			t.Fatal("expected glm-5 to support reasoning_content")
		}
		older := NewZAI(core.LLMOptions{Model: "glm-4-plus", APIKey: "anything"})
		if older.SupportsReasoningContentField {
			t.Fatal("expected glm-4-plus not to support reasoning_content")
		}
	})

	t.Run("defaults to the paas v4 endpoint the docs name", func(t *testing.T) {
		instance := NewZAI(core.LLMOptions{Model: "glm-5", APIKey: "anything"})
		if instance.APIBase != "https://api.z.ai/api/paas/v4/" {
			t.Fatalf("got %q", instance.APIBase)
		}
		for _, cls := range LLMClasses {
			if cls.ProviderName == "zAI" {
				if cls.DefaultOptions == nil || cls.DefaultOptions.APIBase != "https://api.z.ai/api/paas/v4/" {
					t.Fatalf("registry defaultOptions wrong: %+v", cls.DefaultOptions)
				}
			}
		}
	})
}
