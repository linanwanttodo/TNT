// 本文件：customFetch 的鉴权头覆盖逻辑测试。
// 来源：packages/openai-adapters/src/test/customFetch-auth-override.vitest.ts
package test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
)

func TestCustomFetchReturnsFunction(t *testing.T) {
	cases := []struct {
		name string
		opts *config_types.RequestOptions
	}{
		{"x-api-key", &config_types.RequestOptions{Headers: map[string]string{"x-api-key": "test"}}},
		{"Authorization", &config_types.RequestOptions{Headers: map[string]string{"Authorization": "Bearer custom-token"}}},
		{"x-api-key 自定义", &config_types.RequestOptions{Headers: map[string]string{"x-api-key": "custom-key"}}},
		{"同时两个鉴权头", &config_types.RequestOptions{Headers: map[string]string{
			"Authorization": "Bearer custom-token",
			"x-api-key":     "custom-key",
		}}},
		{"空 requestOptions", &config_types.RequestOptions{}},
		{"nil requestOptions", nil},
		{"小写 authorization", &config_types.RequestOptions{Headers: map[string]string{"authorization": "Bearer custom"}}},
		{"大写 X-Api-Key", &config_types.RequestOptions{Headers: map[string]string{"X-Api-Key": "custom"}}},
	}
	for _, tc := range cases {
		if openai_adapters.CustomFetch(tc.opts) == nil {
			t.Errorf("%s: CustomFetch 不应返回 nil", tc.name)
		}
	}
}

// 真实发一次请求，验证自定义 Authorization 会覆盖默认鉴权头而不是产生重复头。
func TestCustomFetchOverridesDefaultAuthHeader(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	fetch := openai_adapters.CustomFetch(&config_types.RequestOptions{
		Headers: map[string]string{"Authorization": "Bearer custom-token"},
	})
	req, err := http.NewRequest(http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatalf("构造请求失败：%v", err)
	}
	req.Header.Set("Authorization", "Bearer default-token")
	resp, err := fetch(req)
	if err != nil {
		t.Fatalf("请求失败：%v", err)
	}
	resp.Body.Close()
	if gotAuth != "Bearer custom-token" {
		t.Fatalf("Authorization = %q，期望自定义值", gotAuth)
	}
}
