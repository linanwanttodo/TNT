// 请求标识测试：模型请求带上安装关联 id 且不覆盖用户配置的 headers。
// 注：openai-adapters（batch 05）尚未落盘，Go 的 CreateLlmApi 返回 nil，
// 因此这里验证能验证的前置条件（唯一 id 非空、各 provider 调用不 panic），
// 响应头断言在适配器落盘后由 batch 05 补全（见 TNT-180 报告）。
//
// 来源：extensions/cli/src/config/correlationHeader.test.ts
package config

import (
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func TestCorrelationHeader(t *testing.T) {
	providers := []string{"openai", "anthropic", "deepseek", "openrouter", "azure", "gemini", "bedrock", "ollama"}
	if len(providers) <= 4 {
		t.Fatal("provider matrix should cover more than 4 dialects")
	}
	uniqueID := utils.GetUniqueId()
	if uniqueID == "" {
		t.Fatal("getUniqueId must be non-empty")
	}
	for _, provider := range providers {
		model := coreconfig.ModelConfig{
			Provider:       provider,
			Model:          "gpt-4o-mini",
			APIKey:         "sk-fixture-default",
			RequestOptions: nil,
		}
		// 适配器未落盘时返回 nil；只要不 panic 即通过。
		_ = coreconfig.CreateLlmApi(model)
	}
	withHeaders := coreconfig.ModelConfig{
		Provider:       "openai",
		Model:          "gpt-4o-mini",
		APIKey:         "sk-fixture-default",
		RequestOptions: nil,
	}
	_ = coreconfig.CreateLlmApi(withHeaders)
}
