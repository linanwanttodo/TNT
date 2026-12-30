// 文件用途：ClawRouter provider 测试（provider 名、默认选项、推理字段、客户端标识头、路由 profile）。
// 来源：core/llm/llms/ClawRouter.vitest.ts
package llms

import (
	"regexp"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestClawRouter(t *testing.T) {
	t.Run("provider 名正确", func(t *testing.T) {
		llm := NewClawRouter(core.LLMOptions{Model: "blockrun/auto"})
		if got := llm.ProviderName(); got != "clawrouter" {
			t.Fatalf("providerName = %q", got)
		}
	})

	t.Run("默认选项正确", func(t *testing.T) {
		llm := NewClawRouter(core.LLMOptions{Model: "blockrun/auto"})
		if llm.APIBase != "http://localhost:1337/v1/" {
			t.Fatalf("apiBase = %q", llm.APIBase)
		}
		if llm.UseLegacyCompletionsEndpoint == nil || *llm.UseLegacyCompletionsEndpoint {
			t.Fatalf("useLegacyCompletionsEndpoint = %v, want false", llm.UseLegacyCompletionsEndpoint)
		}
	})

	t.Run("支持推理字段", func(t *testing.T) {
		llm := NewClawRouter(core.LLMOptions{Model: "blockrun/auto"})
		if !llm.SupportsReasoningField || !llm.SupportsReasoningDetailsField {
			t.Fatalf("supportsReasoningField=%v details=%v, want true/true", llm.SupportsReasoningField, llm.SupportsReasoningDetailsField)
		}
	})

	t.Run("向路由标识客户端", func(t *testing.T) {
		llm := NewClawRouter(core.LLMOptions{Model: "blockrun/auto"})
		headers := llm.GetHeaders()
		if !regexp.MustCompile(`^TNT/`).MatchString(headers["User-Agent"]) {
			t.Fatalf("User-Agent = %q, want TNT/ prefix", headers["User-Agent"])
		}
		if headers["X-TNT-Provider"] != "clawrouter" {
			t.Fatalf("X-TNT-Provider = %q", headers["X-TNT-Provider"])
		}
	})

	t.Run("接受所有路由 profile", func(t *testing.T) {
		for _, profile := range []string{"blockrun/auto", "blockrun/eco", "blockrun/premium", "blockrun/free"} {
			llm := NewClawRouter(core.LLMOptions{Model: profile})
			if llm.Model != profile {
				t.Fatalf("model = %q, want %q", llm.Model, profile)
			}
		}
	})
}
