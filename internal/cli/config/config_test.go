// config 入口测试：模型选择、chat 角色检查与 provider/模型不匹配拦截。
//
// 来源：extensions/cli/src/config/index.test.ts
package config

import (
	"strings"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestGetLlmAPI(t *testing.T) {
	t.Run("throws when models array is empty", func(t *testing.T) {
		assistant := coreconfig.AssistantUnrolled{Name: "test-assistant", Version: "1.0.0"}
		_, _, err := coreconfig.GetLlmApi(assistant)
		if err == nil || err.Error() != i18n.T("config.noModels", nil) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("throws when no chat models available", func(t *testing.T) {
		assistant := coreconfig.AssistantUnrolled{
			Name:    "test-assistant",
			Version: "1.0.0",
			Models: []coreconfig.ModelConfig{{
				Provider: "openai",
				Model:    "text-embedding-ada-002",
				Name:     "Ada Embeddings",
				Roles:    []string{"embed"},
			}},
		}
		_, _, err := coreconfig.GetLlmApi(assistant)
		if err == nil || err.Error() != i18n.T("config.noChatModels", nil) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("refuses a chat model its provider cannot answer, before a request exists", func(t *testing.T) {
		assistant := coreconfig.AssistantUnrolled{
			Name:    "test-assistant",
			Version: "1.0.0",
			Models: []coreconfig.ModelConfig{{
				Provider: "openai",
				Model:    "claude-sonnet-4-5",
				Name:     "Mismatch",
				Roles:    []string{"chat"},
			}},
		}
		_, _, err := coreconfig.GetLlmApi(assistant)
		if err == nil || !strings.Contains(err.Error(), "Claude model, but it is configured with provider: openai") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("accepts a gateway and a provider that match the model", func(t *testing.T) {
		assistant := coreconfig.AssistantUnrolled{
			Name:    "test-assistant",
			Version: "1.0.0",
			Models: []coreconfig.ModelConfig{{
				Provider: "openai",
				Model:    "gpt-4o",
				Name:     "Fine",
				Roles:    []string{"chat"},
			}},
		}
		_, _, err := coreconfig.GetLlmApi(assistant)
		if err != nil && strings.Contains(err.Error(), "Claude model") {
			t.Fatalf("mismatch check should have let it through: %v", err)
		}
	})
}
