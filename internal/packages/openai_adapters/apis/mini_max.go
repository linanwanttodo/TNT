// 本文件：MiniMax 适配器（OpenAI 兼容；温度钳制到 (0,1]，去掉 response_format）。
// 来源：packages/openai-adapters/src/apis/MiniMax.ts
package apis

const MiniMaxAPIBase = "https://api.minimax.io/v1/"

// MiniMaxApi 复用 OpenAI 适配器并修正 MiniMax 的请求约束。
type MiniMaxApi struct {
	*OpenAIApi
}

// NewMiniMaxApi 构造 MiniMax 适配器。
func NewMiniMaxApi(config LlmConfig) *MiniMaxApi {
	if config.APIBase == "" {
		config.APIBase = MiniMaxAPIBase
	}
	config.Provider = "openai"
	api := &MiniMaxApi{OpenAIApi: NewOpenAIApi(config)}
	api.ChatBodyModifier = func(body ChatCompletionCreateParams) ChatCompletionCreateParams {
		// MiniMax 要求 temperature 在 (0, 1] 内，0 会被拒绝。
		if body.Temperature != nil {
			if *body.Temperature <= 0 {
				v := 0.01
				body.Temperature = &v
			} else if *body.Temperature > 1 {
				v := 1.0
				body.Temperature = &v
			}
		}
		// MiniMax 不支持 response_format。
		if body.Extra != nil {
			delete(body.Extra, "response_format")
		}
		return body
	}
	return api
}

// ModifyChatBody 在基类修正后应用 MiniMax 约束。
func (a *MiniMaxApi) ModifyChatBody(body ChatCompletionCreateParams) ChatCompletionCreateParams {
	return a.OpenAIApi.ModifyChatBody(body)
}
