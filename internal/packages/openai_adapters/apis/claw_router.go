// Package apis 移植 openai-adapters 的各家 LLM 适配器与提示缓存策略。
//
// 本文件：ClawRouter 适配器——OpenAI 兼容的本地路由服务，附加客户端识别头。
// 来源：packages/openai-adapters/src/apis/ClawRouter.ts
package apis

import "github.com/linanwanttodo/TNT/internal/packages/config_types"

// ClawRouterConfig 与 OpenAIConfig 字段一致。
type ClawRouterConfig = LlmConfig

// ClawRouterApi 是 OpenAI 兼容的 ClawRouter 适配器。
type ClawRouterApi struct {
	*OpenAIApi
}

// NewClawRouterApi 构造 ClawRouter 适配器，默认指向本地 1337 端口。
func NewClawRouterApi(config ClawRouterConfig) *ClawRouterApi {
	if config.APIBase == "" {
		config.APIBase = "http://localhost:1337/v1/"
	}
	// Go 的方法调用是静态分派，父类请求不会调用子类的 headers 覆盖，
	// 因此把识别头写进 requestOptions.headers，让底层请求真正带上。
	base := config.RequestOptions
	if base == nil {
		base = &config_types.RequestOptions{}
	}
	copied := *base
	copied.Headers = make(map[string]string, len(base.Headers)+2)
	for k, v := range base.Headers {
		copied.Headers[k] = v
	}
	copied.Headers["User-Agent"] = "TNT/IDE"
	copied.Headers["X-TNT-Provider"] = "clawrouter"
	config.RequestOptions = &copied
	return &ClawRouterApi{OpenAIApi: NewOpenAIApi(config)}
}

// getHeaders 在标准 OpenAI 头基础上附加客户端识别头，供 ClawRouter 统计与优化路由。
func (a *ClawRouterApi) getHeaders() map[string]string {
	headers := a.OpenAIApi.getHeaders()
	headers["User-Agent"] = "TNT/IDE"
	headers["X-TNT-Provider"] = "clawrouter"
	return headers
}
