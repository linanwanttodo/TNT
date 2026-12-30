// 本文件：ClawRouterApi 的 Go 端行为测试。
// 来源：packages/openai-adapters/src/apis/ClawRouter.test.ts
package apis

import "testing"

func TestClawRouterApiDefaults(t *testing.T) {
	api := NewClawRouterApi(LlmConfig{Provider: "clawrouter"})
	if api.Config.APIBase != "http://localhost:1337/v1/" {
		t.Fatalf("默认 apiBase 应为 http://localhost:1337/v1/，得到 %q", api.Config.APIBase)
	}
}

func TestClawRouterApiCustomBase(t *testing.T) {
	api := NewClawRouterApi(LlmConfig{Provider: "clawrouter", APIBase: "http://custom:8080/v1/"})
	if api.Config.APIBase != "http://custom:8080/v1/" {
		t.Fatalf("自定义 apiBase 未被保留：%q", api.Config.APIBase)
	}
}

func TestClawRouterApiHeaders(t *testing.T) {
	api := NewClawRouterApi(LlmConfig{Provider: "clawrouter"})
	headers := api.getHeaders()
	if headers["User-Agent"] != "TNT/IDE" {
		t.Errorf("User-Agent 应为 TNT/IDE，得到 %q", headers["User-Agent"])
	}
	if headers["X-TNT-Provider"] != "clawrouter" {
		t.Errorf("X-TNT-Provider 应为 clawrouter，得到 %q", headers["X-TNT-Provider"])
	}
}

func TestClawRouterApiStandardHeaders(t *testing.T) {
	api := NewClawRouterApi(LlmConfig{Provider: "clawrouter", APIKey: "test-key"})
	headers := api.getHeaders()
	if headers["Content-Type"] != "application/json" {
		t.Errorf("Content-Type 应为 application/json，得到 %q", headers["Content-Type"])
	}
	if headers["Accept"] != "application/json" {
		t.Errorf("Accept 应为 application/json，得到 %q", headers["Accept"])
	}
	if headers["Authorization"] != "Bearer test-key" {
		t.Errorf("Authorization 应为 Bearer test-key，得到 %q", headers["Authorization"])
	}
}
