// quota providers 的 parity 测试。
// 来源：core/quota/providers.vitest.ts
package quota

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func jsonResponse(body any, status int) *http.Response {
	encoded, _ := json.Marshal(body)
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(string(encoded))),
	}
}

func findLine(lines []QuotaLine, provider string) *QuotaLine {
	for index := range lines {
		if lines[index].Provider == provider {
			return &lines[index]
		}
	}
	return nil
}

func TestResolveQuotaProvider(t *testing.T) {
	cases := []struct {
		provider string
		apiBase  string
		want     string
	}{
		{"openai", "https://api.moonshot.cn/v1", "moonshot"},
		{"openai", "https://api.siliconflow.cn/v1", "siliconflow"},
		{"openai", "https://api.deepseek.com/v1", "deepseek"},
		{"opencode", "https://opencode.ai/zen/v1", "opencode"},
		{"opencode", "https://opencode.ai/zen/go/v1", "opencode-go"},
	}
	for _, tc := range cases {
		if got := ResolveQuotaProvider(tc.provider, tc.apiBase); got != tc.want {
			t.Errorf("ResolveQuotaProvider(%q,%q) = %q, want %q", tc.provider, tc.apiBase, got, tc.want)
		}
	}
}

func TestFetchQuotasReadsBalanceEndpoints(t *testing.T) {
	fetchMock := func(req *http.Request) (*http.Response, error) {
		url := req.URL.String()
		switch {
		case strings.Contains(url, "deepseek.com/user/balance"):
			return jsonResponse(map[string]any{
				"balance_infos": []any{map[string]any{
					"total_balance":     "12.50",
					"currency":          "CNY",
					"topped_up_balance": "10.00",
					"granted_balance":   "2.50",
				}},
			}, 200), nil
		case strings.Contains(url, "openrouter.ai/api/v1/credits"):
			return jsonResponse(map[string]any{
				"data": map[string]any{"total_credits": 20, "total_usage": 4.5},
			}, 200), nil
		case strings.Contains(url, "api.moonshot.cn/v1/users/me/balance"):
			return jsonResponse(map[string]any{
				"data": map[string]any{"available_balance": 8, "voucher_balance": 2, "cash_balance": 6},
			}, 200), nil
		case strings.Contains(url, "api.siliconflow.cn/v1/user/info"):
			return jsonResponse(map[string]any{
				"data": map[string]any{"balance": "3.5", "chargeBalance": "10"},
			}, 200), nil
		default:
			return jsonResponse(map[string]any{}, 404), nil
		}
	}

	lines := FetchQuotas([]QuotaAccount{
		{Provider: "deepseek", APIKey: "k"},
		{Provider: "openrouter", APIKey: "k"},
		{Provider: "openai", APIKey: "k", APIBase: "https://api.moonshot.cn/v1"},
		{Provider: "openai", APIKey: "k", APIBase: "https://api.siliconflow.cn/v1"},
	}, FetchQuotasOptions{FetchImpl: fetchMock})

	deepseek := findLine(lines, "deepseek")
	if deepseek == nil || deepseek.Status != QuotaStatusOK || !strings.Contains(deepseek.Value, "12.50") {
		t.Fatalf("deepseek line = %+v", deepseek)
	}
	openrouter := findLine(lines, "openrouter")
	if openrouter == nil || openrouter.Value != "$15.50 left" {
		t.Fatalf("openrouter line = %+v", openrouter)
	}
	moonshot := findLine(lines, "moonshot")
	if moonshot == nil || !strings.Contains(moonshot.Value, "8 available") {
		t.Fatalf("moonshot line = %+v", moonshot)
	}
	siliconflow := findLine(lines, "siliconflow")
	if siliconflow == nil || !strings.Contains(siliconflow.Value, "3.5") {
		t.Fatalf("siliconflow line = %+v", siliconflow)
	}
}

func TestFetchQuotasUnsupportedVendor(t *testing.T) {
	called := false
	fetchMock := func(req *http.Request) (*http.Response, error) {
		called = true
		return jsonResponse(map[string]any{}, 404), nil
	}
	lines := FetchQuotas([]QuotaAccount{{Provider: "anthropic", APIKey: "k"}}, FetchQuotasOptions{FetchImpl: fetchMock})
	if len(lines) != 1 {
		t.Fatalf("lines = %+v", lines)
	}
	if lines[0].Provider != "anthropic" || lines[0].Status != QuotaStatusUnsupported {
		t.Fatalf("line = %+v", lines[0])
	}
	if !strings.Contains(lines[0].Detail, "console.anthropic.com") {
		t.Fatalf("detail = %q", lines[0].Detail)
	}
	if called {
		t.Fatal("fetch should not be called for unsupported vendor")
	}
}

func TestFetchQuotasOpenCodeGoUsage(t *testing.T) {
	fetchMock := func(req *http.Request) (*http.Response, error) {
		return jsonResponse(map[string]any{
			"usage": map[string]any{
				"rolling": map[string]any{"percent": 25},
				"weekly":  map[string]any{"percent": 40},
				"monthly": map[string]any{"percent": 10},
			},
		}, 200), nil
	}
	lines := FetchQuotas([]QuotaAccount{
		{Provider: "opencode", APIKey: "token", APIBase: "https://opencode.ai/zen/go/v1"},
		{Provider: "opencode", APIBase: "https://opencode.ai/zen/v1"},
	}, FetchQuotasOptions{FetchImpl: fetchMock})
	goLine := findLine(lines, "opencode-go")
	if goLine == nil || !strings.Contains(goLine.Value, "rolling 75% left") {
		t.Fatalf("opencode-go line = %+v", goLine)
	}
	zenLine := findLine(lines, "opencode")
	if zenLine == nil || zenLine.Status != QuotaStatusUnsupported || zenLine.Detail == "" {
		t.Fatalf("opencode line = %+v", zenLine)
	}

	noKey := FetchQuotas([]QuotaAccount{
		{Provider: "opencode", APIBase: "https://opencode.ai/zen/go/v1"},
	}, FetchQuotasOptions{FetchImpl: fetchMock})
	if noKey[0].Status != QuotaStatusNoKey || noKey[0].Detail == "" {
		t.Fatalf("noKey line = %+v", noKey[0])
	}
}

func TestSortQuotaLines(t *testing.T) {
	five := 5.0
	twenty := 20.0
	lines := []QuotaLine{
		{Provider: "openai", Label: "OpenAI", Value: "n/a", Status: QuotaStatusUnsupported},
		{Provider: "openrouter", Label: "OpenRouter", Value: "$5.00 left", Status: QuotaStatusOK, Remaining: &five},
		{Provider: "deepseek", Label: "DeepSeek", Value: "20 CNY", Status: QuotaStatusOK, Remaining: &twenty},
	}

	providers := func(sorted []QuotaLine) []string {
		result := make([]string, len(sorted))
		for i, line := range sorted {
			result[i] = line.Provider
		}
		return result
	}
	labels := func(sorted []QuotaLine) []string {
		result := make([]string, len(sorted))
		for i, line := range sorted {
			result[i] = line.Label
		}
		return result
	}

	if got := providers(SortQuotaLines(lines, QuotaSortDefault)); strings.Join(got, ",") != "deepseek,openrouter,openai" {
		t.Errorf("default order = %v", got)
	}
	if got := labels(SortQuotaLines(lines, QuotaSortName)); strings.Join(got, ",") != "DeepSeek,OpenAI,OpenRouter" {
		t.Errorf("name order = %v", got)
	}
	if got := providers(SortQuotaLines(lines, QuotaSortBalance)); strings.Join(got, ",") != "deepseek,openrouter,openai" {
		t.Errorf("balance order = %v", got)
	}
}
