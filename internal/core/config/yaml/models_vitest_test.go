// llmsFromModelConfig 的 requestOptions 合并测试。
//
// 来源：core/config/yaml/models.vitest.ts
package yaml

import (
	"context"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func installMockLLMClasses(t *testing.T) {
	t.Helper()
	originalClasses := LLMClasses
	defer func() { LLMClasses = originalClasses }()
	// 注意：defer 在 installMockLLMClasses 返回时立即恢复，因此这里改为调用方保存恢复。
	_ = originalClasses
}

func mockClasses() []LLMClass {
	return []LLMClass{
		{
			ProviderName:   "openai",
			DefaultOptions: &BaseLLM{CompletionOptions: map[string]any{"maxTokens": 2048}},
			New: func(options *BaseLLM) *BaseLLM {
				options.ListModels = func(ctx context.Context) ([]string, error) {
					return []string{"gpt-4", "gpt-3.5-turbo"}, nil
				}
				return options
			},
		},
		{
			ProviderName:   "anthropic",
			DefaultOptions: &BaseLLM{CompletionOptions: map[string]any{"maxTokens": 4096}},
			New: func(options *BaseLLM) *BaseLLM {
				options.ListModels = func(ctx context.Context) ([]string, error) {
					return []string{"claude-3-5-sonnet-20241022", "claude-3-haiku-20240307"}, nil
				}
				return options
			},
		},
	}
}

func mockRuntimeConfig() *TntRuntimeConfig {
	return &TntRuntimeConfig{
		TntConfig: &core.TntConfig{
			RequestOptions: &core.RequestOptions{
				Timeout: 30000,
				Headers: map[string]string{"user-agent": "TNT/1.0.0"},
				Proxy:   "global-proxy",
			},
		},
	}
}

func TestMergesModelRequestOptionsWithConfig(t *testing.T) {
	original := LLMClasses
	defer func() { LLMClasses = original }()
	LLMClasses = mockClasses()

	model := ModelConfig{
		Name: "test-openai", Provider: "openai", Model: "gpt-4",
		RequestOptions: &core.RequestOptions{
			Timeout: 60000,
			Headers: map[string]string{"Authorization": "Bearer token123"},
			Proxy:   "model-proxy",
		},
	}
	result := LLMsFromModelConfig(context.Background(), model, "test-id", nil, mockRuntimeConfig())
	if len(result) != 1 {
		t.Fatalf("expected 1 llm, got %d", len(result))
	}
	want := &core.RequestOptions{
		Timeout: 60000,
		Headers: map[string]string{"user-agent": "TNT/1.0.0", "Authorization": "Bearer token123"},
		Proxy:   "model-proxy",
	}
	if !reflect.DeepEqual(result[0].RequestOptions, want) {
		t.Fatalf("requestOptions=%+v want %+v", result[0].RequestOptions, want)
	}
}

func TestUsesConfigRequestOptionsWhenModelHasNone(t *testing.T) {
	original := LLMClasses
	defer func() { LLMClasses = original }()
	LLMClasses = mockClasses()

	model := ModelConfig{Name: "test-openai", Provider: "openai", Model: "gpt-4"}
	config := mockRuntimeConfig()
	result := LLMsFromModelConfig(context.Background(), model, "test-id", nil, config)
	if len(result) != 1 || !reflect.DeepEqual(result[0].RequestOptions, config.RequestOptions) {
		t.Fatalf("unexpected request options: %+v", result[0].RequestOptions)
	}
}

func TestUsesModelRequestOptionsWhenConfigHasNone(t *testing.T) {
	original := LLMClasses
	defer func() { LLMClasses = original }()
	LLMClasses = mockClasses()

	model := ModelConfig{
		Name: "test-openai", Provider: "openai", Model: "gpt-4",
		RequestOptions: &core.RequestOptions{Timeout: 45000, Headers: map[string]string{"API-Key": "secret"}},
	}
	config := mockRuntimeConfig()
	config.RequestOptions = nil
	result := LLMsFromModelConfig(context.Background(), model, "test-id", nil, config)
	if len(result) != 1 || !reflect.DeepEqual(result[0].RequestOptions, model.RequestOptions) {
		t.Fatalf("unexpected request options: %+v", result[0].RequestOptions)
	}
}

func TestHandlesEmptyHeadersInMerge(t *testing.T) {
	original := LLMClasses
	defer func() { LLMClasses = original }()
	LLMClasses = mockClasses()

	model := ModelConfig{
		Name: "test-openai", Provider: "openai", Model: "gpt-4",
		RequestOptions: &core.RequestOptions{Timeout: 60000, Headers: map[string]string{}},
	}
	config := mockRuntimeConfig()
	config.RequestOptions = &core.RequestOptions{
		Timeout: 30000,
		Headers: map[string]string{},
		Proxy:   "global-proxy",
	}
	result := LLMsFromModelConfig(context.Background(), model, "test-id", nil, config)
	want := &core.RequestOptions{Timeout: 60000, Proxy: "global-proxy", Headers: nil}
	if len(result) != 1 || !reflect.DeepEqual(result[0].RequestOptions, want) {
		t.Fatalf("requestOptions=%+v want %+v", result[0].RequestOptions, want)
	}
}

func TestAutodetectModelsWithMergedRequestOptions(t *testing.T) {
	original := LLMClasses
	defer func() { LLMClasses = original }()
	LLMClasses = mockClasses()

	model := ModelConfig{
		Name: "autodetect-openai", Provider: "openai", Model: "AUTODETECT",
		RequestOptions: &core.RequestOptions{
			Timeout: 120000,
			Headers: map[string]string{"X-Custom": "autodetect"},
		},
	}
	result := LLMsFromModelConfig(context.Background(), model, "test-id", nil, mockRuntimeConfig())
	if len(result) == 0 {
		t.Fatalf("expected detected models")
	}
	want := &core.RequestOptions{
		Timeout: 120000,
		Headers: map[string]string{"user-agent": "TNT/1.0.0", "X-Custom": "autodetect"},
		Proxy:   "global-proxy",
	}
	for _, llm := range result {
		if !reflect.DeepEqual(llm.RequestOptions, want) {
			t.Fatalf("detected model options=%+v want %+v", llm.RequestOptions, want)
		}
	}
}

func TestUnknownProviderYieldsEmpty(t *testing.T) {
	original := LLMClasses
	defer func() { LLMClasses = original }()
	LLMClasses = mockClasses()

	model := ModelConfig{
		Name: "unknown-provider", Provider: "unknown", Model: "unknown-model",
		RequestOptions: &core.RequestOptions{Timeout: 60000},
	}
	result := LLMsFromModelConfig(context.Background(), model, "test-id", nil, mockRuntimeConfig())
	if len(result) != 0 {
		t.Fatalf("expected no llms, got %d", len(result))
	}
}

func TestPreservesOtherModelPropertiesWhileMerging(t *testing.T) {
	original := LLMClasses
	defer func() { LLMClasses = original }()
	LLMClasses = mockClasses()

	model := ModelConfig{
		Name: "test-anthropic", Provider: "anthropic", Model: "claude-3-5-sonnet-20241022",
		Roles:                    []string{"chat", "summarize"},
		Capabilities:             []string{"tool_use", "image_input"},
		DefaultCompletionOptions: map[string]any{"temperature": 0.7, "maxTokens": 1000},
		RequestOptions:           &core.RequestOptions{Timeout: 90000},
	}
	result := LLMsFromModelConfig(context.Background(), model, "test-id", nil, mockRuntimeConfig())
	if len(result) != 1 {
		t.Fatalf("expected 1 llm, got %d", len(result))
	}
	llm := result[0]
	if llm.Title != "test-anthropic" {
		t.Fatalf("title=%q", llm.Title)
	}
	if llm.CompletionOptions["temperature"] != 0.7 || llm.CompletionOptions["maxTokens"] != 1000 {
		t.Fatalf("completionOptions=%+v", llm.CompletionOptions)
	}
	if llm.Capabilities == nil || !llm.Capabilities.Tools || !llm.Capabilities.UploadImage {
		t.Fatalf("capabilities=%+v", llm.Capabilities)
	}
	want := &core.RequestOptions{
		Timeout: 90000,
		Headers: map[string]string{"user-agent": "TNT/1.0.0"},
		Proxy:   "global-proxy",
	}
	if !reflect.DeepEqual(llm.RequestOptions, want) {
		t.Fatalf("requestOptions=%+v want %+v", llm.RequestOptions, want)
	}
}

func TestComplexHeaderMerging(t *testing.T) {
	original := LLMClasses
	defer func() { LLMClasses = original }()
	LLMClasses = mockClasses()

	model := ModelConfig{
		Name: "complex-headers", Provider: "openai", Model: "gpt-4",
		RequestOptions: &core.RequestOptions{
			Headers: map[string]string{
				"Authorization":    "Bearer model-token",
				"Accept":           "application/json",
				"X-Model-Specific": "true",
			},
		},
	}
	config := mockRuntimeConfig()
	config.RequestOptions = &core.RequestOptions{
		Timeout: 30000,
		Proxy:   "global-proxy",
		Headers: map[string]string{
			"user-agent":    "TNT/1.0.0",
			"Accept":        "text/plain",
			"Cache-Control": "no-cache",
		},
	}
	result := LLMsFromModelConfig(context.Background(), model, "test-id", nil, config)
	if len(result) != 1 {
		t.Fatalf("expected 1 llm, got %d", len(result))
	}
	want := map[string]string{
		"user-agent":       "TNT/1.0.0",
		"Cache-Control":    "no-cache",
		"Authorization":    "Bearer model-token",
		"Accept":           "application/json",
		"X-Model-Specific": "true",
	}
	if !reflect.DeepEqual(result[0].RequestOptions.Headers, want) {
		t.Fatalf("headers=%+v want %+v", result[0].RequestOptions.Headers, want)
	}
}
