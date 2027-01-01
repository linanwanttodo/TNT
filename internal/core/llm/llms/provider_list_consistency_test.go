// provider 清单一致性检查：llm_info 模型目录里的 provider 必须都能在 LLMClasses 注册表里构造。
package llms

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/llm_info"
)

func TestProviderListMatchesLLMRegistry(t *testing.T) {
	registered := map[string]bool{}
	for _, cls := range LLMClasses {
		if registered[cls.ProviderName] {
			t.Errorf("LLMClasses 中 provider %q 重复注册", cls.ProviderName)
		}
		registered[cls.ProviderName] = true
	}
	if len(registered) < 20 {
		t.Fatalf("LLMClasses 只注册了 %d 个 provider，注册表读取可能有误", len(registered))
	}
	seen := map[string]bool{}
	for _, provider := range llm_info.AllModelProviders {
		if seen[provider.ID] {
			t.Errorf("llm_info 中 provider %q 重复", provider.ID)
		}
		seen[provider.ID] = true
		if !registered[provider.ID] {
			t.Errorf("llm_info provider %q 在 LLMClasses 中没有注册", provider.ID)
		}
	}
	if len(seen) < 10 {
		t.Fatalf("llm_info 只有 %d 个 provider，目录读取可能有误", len(seen))
	}
}

// TestProviderRegistryImplementsILLM 防止注册表返回的实例无法通过 core.ILLM 断言（配置加载会报 unknown LLM provider）。
func TestProviderRegistryImplementsILLM(t *testing.T) {
	for _, cls := range LLMClasses {
		inst := cls.New(core.LLMOptions{Model: "test-model", APIKey: "test-key"})
		if _, ok := inst.(core.ILLM); !ok {
			t.Errorf("provider %q 构造的实例 %T 未实现 core.ILLM", cls.ProviderName, inst)
		}
	}
}
