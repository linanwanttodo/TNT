// 本文件：open_ai.go 的单元测试（原 OpenAI.test.ts 1:1 移植，校验超时换算）。
package apis

import (
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

func TestOpenAIApiRequestOptionsTimeout(t *testing.T) {
	timeout := 300.0
	api := NewOpenAIApi(LlmConfig{
		Provider:       "openai",
		APIKey:         "test-key",
		RequestOptions: &config_types.RequestOptions{Timeout: &timeout},
	})
	client, err := httpClientFor(api.Config.RequestOptions)
	if err != nil {
		t.Fatal(err)
	}
	// requestOptions.timeout 以秒计，http.Client 用 300s。
	if client.Timeout != 300*time.Second {
		t.Errorf("timeout = %v, want 300s", client.Timeout)
	}
}

func TestOpenAIApiPreservesZeroTimeout(t *testing.T) {
	zero := 0.0
	api := NewOpenAIApi(LlmConfig{
		Provider:       "openai",
		APIKey:         "test-key",
		RequestOptions: &config_types.RequestOptions{Timeout: &zero},
	})
	client, err := httpClientFor(api.Config.RequestOptions)
	if err != nil {
		t.Fatal(err)
	}
	if client.Timeout != 0 {
		t.Errorf("timeout = %v, want 0", client.Timeout)
	}
}

func TestOpenAIApiLeavesDefaultWhenNoTimeout(t *testing.T) {
	api := NewOpenAIApi(LlmConfig{Provider: "openai", APIKey: "test-key"})
	client, err := httpClientFor(api.Config.RequestOptions)
	if err != nil {
		t.Fatal(err)
	}
	if client.Timeout != 0 {
		t.Errorf("timeout = %v, want 0 (无默认超时)", client.Timeout)
	}
	if api.APIBase != defaultOpenAIAPIBase {
		t.Errorf("apiBase = %q", api.APIBase)
	}
}

func TestNormalizeUsageAcceptsTypedUsage(t *testing.T) {
	got := NormalizeUsage(&CompletionUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15})
	if got == nil || got.PromptTokens != 10 || got.CompletionTokens != 5 || got.TotalTokens != 15 {
		t.Fatalf("NormalizeUsage(*CompletionUsage) = %+v", got)
	}
}
