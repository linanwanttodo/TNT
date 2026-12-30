// 文件用途：LLM 注册表与 openai-adapters 交换机的一致性契约测试。
// 来源：core/llm/llms/registryContract.vitest.ts
package llms

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
)

// adapterPathProvider 暴露实例的适配器代理路径（OpenAI 及其子类实现）。
type adapterPathProvider interface {
	OpenAIAdapterPaths() []string
}

func TestLLMRegistryVsAdapterSwitch(t *testing.T) {
	t.Run("every class with a non-empty delegation set has a constructLlmApi case", func(t *testing.T) {
		for _, cls := range LLMClasses {
			func() {
				defer func() { _ = recover() }()
				var delegated []string
				instance := cls.New(core.LLMOptions{Model: "x", APIKey: "k"})
				if provider, ok := instance.(adapterPathProvider); ok {
					delegated = provider.OpenAIAdapterPaths()
				}
				if len(delegated) == 0 {
					return
				}
				api := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
					Provider: cls.ProviderName,
					Model:    "x",
				})
				if api == nil {
					t.Errorf("%s declares a non-empty delegation set but constructLlmApi has no case for it", cls.ProviderName)
				}
			}()
		}
	})

	t.Run("every adapter case that returns an api maps back to a registered LLM class", func(t *testing.T) {
		providerNames := map[string]bool{}
		for _, cls := range LLMClasses {
			providerNames[cls.ProviderName] = true
		}
		handled := []string{
			"openai",
			"azure",
			"anthropic",
			"gemini",
			"deepseek",
			"moonshot",
			"relace",
			"inception",
			"mistral",
			"groq",
			"openrouter",
		}
		for _, provider := range handled {
			if !providerNames[provider] {
				t.Errorf("%s has a case but no LLM class", provider)
			}
		}
	})
}
