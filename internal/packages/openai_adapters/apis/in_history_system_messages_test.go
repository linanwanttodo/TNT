// 本文件：carriesInHistorySystemMessages 的声明测试（哪些适配器声明历史 system 仍可达）。
// 来源：packages/openai-adapters/src/apis/inHistorySystemMessages.test.ts
package apis

import "testing"

func TestCarriesInHistorySystemMessagesOpenAI(t *testing.T) {
	openai := NewOpenAIApi(LlmConfig{
		Provider: "openai",
		APIKey:   "test",
		APIBase:  "https://api.openai.com/v1/",
		Model:    "gpt-4o",
	})
	if !openai.CarriesInHistorySystemMessages("gpt-4o") {
		t.Fatalf("官方端点 gpt-4o 应声明转发全部消息")
	}
	if openai.CarriesInHistorySystemMessages("gpt-5") {
		t.Fatalf("官方端点 gpt-5 走 Responses 路由，不应声明")
	}

	// 网关永远不走 Responses 路由，同一个 chat body 转发全部消息。
	gateway := NewOpenAIApi(LlmConfig{
		Provider: "openai",
		APIKey:   "test",
		APIBase:  "https://gateway.example/v1/",
		Model:    "gpt-5",
	})
	if !gateway.CarriesInHistorySystemMessages("gpt-5") {
		t.Fatalf("网关 gpt-5 应声明转发全部消息")
	}
}

func TestCarriesInHistorySystemMessagesNotDeclaredByLiftingAdapters(t *testing.T) {
	anthropic := NewAnthropicApi(AnthropicConfig{LlmConfig: LlmConfig{
		Provider: "anthropic", APIKey: "test", Model: "claude-sonnet-4-5",
	}})
	cohere := NewCohereApi(LlmConfig{Provider: "cohere", APIKey: "test", Model: "command-r"})

	for name, api := range map[string]any{"anthropic": anthropic, "cohere": cohere} {
		if _, ok := api.(CarriesInHistorySystemMessagesProvider); ok {
			t.Errorf("%s: 把 system 提到顶层的适配器不应声明该能力", name)
		}
	}
}
