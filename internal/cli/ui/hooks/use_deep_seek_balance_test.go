// DeepSeek 余额查询测试：官方端点（含 Anthropic 兼容路由）、非 DeepSeek 主机不发密钥、
// 其他 provider 不查询。
//
// 来源：extensions/cli/src/ui/hooks/useDeepSeekBalance.test.ts
package hooks

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func fakeJSONResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func TestFetchDeepSeekBalanceQueriesOfficialEndpoint(t *testing.T) {
	var captured *http.Request
	fetcher := func(req *http.Request) (*http.Response, error) {
		captured = req
		return fakeJSONResponse(200, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"110.00","granted_balance":"10.00","topped_up_balance":"100.00"}]}`), nil
	}
	result := FetchDeepSeekBalance(BalanceModel{
		Provider: "deepseek",
		APIBase:  "https://api.deepseek.com",
		APIKey:   "secret-test-key",
	}, fetcher, nil)

	if captured == nil {
		t.Fatal("fetcher was not called")
	}
	if captured.URL.String() != "https://api.deepseek.com/user/balance" {
		t.Fatalf("url = %q", captured.URL.String())
	}
	if got := captured.Header.Get("Authorization"); got != "Bearer secret-test-key" {
		t.Fatalf("authorization = %q", got)
	}
	if len(result) != 1 || result[0].Currency != "CNY" || result[0].Total != "110.00" {
		t.Fatalf("result = %+v", result)
	}
}

func TestFetchDeepSeekBalanceQueriesAnthropicCompatibleRoute(t *testing.T) {
	var captured *http.Request
	fetcher := func(req *http.Request) (*http.Response, error) {
		captured = req
		return fakeJSONResponse(200, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"42.50"}]}`), nil
	}
	result := FetchDeepSeekBalance(BalanceModel{
		Provider: "anthropic",
		APIBase:  "https://api.deepseek.com/anthropic/v1",
		APIKey:   "secret-test-key",
	}, fetcher, nil)

	if captured == nil {
		t.Fatal("fetcher was not called")
	}
	if captured.URL.String() != "https://api.deepseek.com/user/balance" {
		t.Fatalf("url = %q", captured.URL.String())
	}
	if got := captured.Header.Get("Authorization"); got != "Bearer secret-test-key" {
		t.Fatalf("authorization = %q", got)
	}
	if len(result) != 1 || result[0].Currency != "CNY" || result[0].Total != "42.50" {
		t.Fatalf("result = %+v", result)
	}
}

func TestFetchDeepSeekBalanceSkipsNonDeepSeekHost(t *testing.T) {
	called := false
	fetcher := func(req *http.Request) (*http.Response, error) {
		called = true
		return fakeJSONResponse(200, `{}`), nil
	}
	result := FetchDeepSeekBalance(BalanceModel{
		Provider: "deepseek",
		APIBase:  "https://proxy.example.com/v1",
		APIKey:   "secret-test-key",
	}, fetcher, nil)
	if called {
		t.Fatal("fetcher should not be called for a non-DeepSeek host")
	}
	if len(result) != 0 {
		t.Fatalf("result = %+v, want empty", result)
	}
}

func TestFetchDeepSeekBalanceSkipsOtherProviders(t *testing.T) {
	called := false
	fetcher := func(req *http.Request) (*http.Response, error) {
		called = true
		return fakeJSONResponse(200, `{}`), nil
	}
	result := FetchDeepSeekBalance(BalanceModel{
		Provider: "openai",
		APIBase:  "https://api.openai.com/v1",
		APIKey:   "secret-test-key",
	}, fetcher, nil)
	if called {
		t.Fatal("fetcher should not be called for another provider")
	}
	if len(result) != 0 {
		t.Fatalf("result = %+v, want empty", result)
	}
}

func TestFetchDeepSeekBalanceNormalizesDrainedBalance(t *testing.T) {
	fetcher := func(req *http.Request) (*http.Response, error) {
		return fakeJSONResponse(200, `{"balance_infos":[{"currency":"CNY","total_balance":"-0.00"}]}`), nil
	}
	result := FetchDeepSeekBalance(BalanceModel{APIBase: "https://api.deepseek.com", APIKey: "k"}, fetcher, nil)
	if len(result) != 1 || result[0].Total != "0.00" {
		t.Fatalf("result = %+v, want total 0.00", result)
	}
}
