// 文件用途：BaseLLM 的等价测试（构造、能力判断、错误标注、chat 不泄漏 thinking）。
// 来源：core/llm/index.vitest.ts
package llm

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

// DummyLLM 复刻 TS 的 DummyLLM（静态默认参数用 LLMOptions 表达）。
func newDummyLLM(options LLMOptions) *BaseLLM {
	if options.Model == "" {
		options.Model = "dummy-model"
	}
	llm := NewBaseLLM("openai", options)
	return &llm
}

func TestBaseLLMConstructor(t *testing.T) {
	apiKey := "test-key"
	templatMessagesFunction := func(messages []core.ChatMessage) string {
		if len(messages) == 0 {
			return ""
		}
		text, _ := messages[0].Content.(string)
		return text
	}
	maxTokens := 150
	options := LLMOptions{
		Model:             "gpt-3.5-turbo",
		UniqueID:          "testId",
		ContextLength:     1024,
		CompletionOptions: &core.CompletionOptions{BaseCompletionOptions: core.BaseCompletionOptions{MaxTokens: &maxTokens}, Model: "some-model"},
		RequestOptions:    &core.RequestOptions{},
		PromptTemplates:   map[string]core.PromptTemplate{},
		TemplateMessages:  templatMessagesFunction,
		APIKey:            apiKey,
		AIGatewaySlug:     "testSlug",
		APIBase:           "https://api.example.com",
		AccountID:         "testAccountId",
		Deployment:        "davinci",
		APIVersion:        "v1",
		APIType:           "public",
		Region:            "us",
		ProjectID:         "testProjectId",
	}
	instance := newDummyLLM(options)

	if instance.Title == "" {
		t.Errorf("title should be defined")
	}
	if instance.UniqueID != "testId" {
		t.Errorf("uniqueId = %q", instance.UniqueID)
	}
	if instance.Model != "gpt-3.5-turbo" {
		t.Errorf("model = %q", instance.Model)
	}
	if got := instance.ContextLength(); got != 1024 {
		t.Errorf("contextLength = %d", got)
	}
	if instance.CompletionOptions.MaxTokens == nil || *instance.CompletionOptions.MaxTokens != 150 {
		t.Errorf("completionOptions.maxTokens = %v", instance.CompletionOptions.MaxTokens)
	}
	if instance.RequestOptions == nil {
		t.Errorf("requestOptions should be set")
	}
	if instance.PromptTemplates == nil {
		t.Errorf("promptTemplates should be set")
	}
	if instance.TemplateMessages == nil {
		t.Errorf("templateMessages should be set")
	}
	if instance.APIKey != apiKey {
		t.Errorf("apiKey = %q", instance.APIKey)
	}
	if instance.AIGatewaySlug != "testSlug" || instance.APIBase != "https://api.example.com/" || instance.AccountID != "testAccountId" ||
		instance.Deployment != "davinci" || instance.APIVersion != "v1" || instance.APIType != "public" ||
		instance.Region != "us" || instance.ProjectID != "testProjectId" {
		t.Errorf("option passthrough mismatch: %+v", instance)
	}
}

func TestBaseLLMCapabilities(t *testing.T) {
	base := newDummyLLM(LLMOptions{Model: "dummy-model"})
	if base.Model != "dummy-model" {
		t.Errorf("model = %q", base.Model)
	}
	if base.SupportsFim() {
		t.Errorf("supportsFim should be false by default")
	}

	t.Run("supportsImages", func(t *testing.T) {
		for _, model := range []string{"gpt-4-vision", "fancy-vision-model", "gemma3:4b", "google/gemma-3-270m", "gemma4:31b", "google/gemma-4-31b-it", "foo/paligemma-custom-100", "foo/medgemma_4b_it_16Q", "qwen2.5vl"} {
			base.Model = model
			if !base.SupportsImages() {
				t.Errorf("%s should support images", model)
			}
		}
		base.Model = "dummy-model"
		if base.SupportsImages() {
			t.Errorf("dummy-model should not support images")
		}
		base.Model = "gemma3n"
		if base.SupportsImages() {
			t.Errorf("gemma3n should not support images")
		}
	})

	t.Run("supportsCompletions", func(t *testing.T) {
		for _, apiBase := range []string{"api.groq.com", "integrate.api.nvidia.com", "api.mistral.ai", ":1337"} {
			base.APIBase = apiBase
			if base.SupportsCompletions() {
				t.Errorf("%s should not support completions", apiBase)
			}
		}
		base.APIBase = "something:3000"
		if !base.SupportsCompletions() {
			t.Errorf("something:3000 should support completions")
		}
	})

	t.Run("supportsPrefill", func(t *testing.T) {
		if base.SupportsPrefill() {
			t.Errorf("openai should not support prefill")
		}
		prefill := NewBaseLLM("ollama", LLMOptions{Model: "some-model"})
		if !prefill.SupportsPrefill() {
			t.Errorf("ollama should support prefill")
		}
	})
}

func TestBaseLLMErrorAnnotation(t *testing.T) {
	base := newDummyLLM(LLMOptions{Model: "dummy-model"})
	newResp := func(status int, headers map[string]string) *http.Response {
		resp := &http.Response{
			StatusCode: status,
			Status:     "429 Too Many Requests",
			Header:     http.Header{},
			Request:    &http.Request{},
		}
		for name, value := range headers {
			resp.Header.Set(name, value)
		}
		return resp
	}

	err := base.ParseError(newResp(429, map[string]string{"Retry-After": "17"}), "rate limited")
	if HTTPStatus(err) != 429 {
		t.Errorf("status = %d", HTTPStatus(err))
	}
	if got := HTTPHeaders(err)["retry-after"]; got != "17" {
		t.Errorf("retry-after = %q", got)
	}

	err = base.ParseError(newResp(429, map[string]string{"X-RateLimit-Reset": "1789621158", "X-RateLimit-Remaining": "0"}), "rate limited")
	headers := HTTPHeaders(err)
	if headers["x-ratelimit-reset"] != "1789621158" || headers["x-ratelimit-remaining"] != "0" {
		t.Errorf("headers = %+v", headers)
	}

	err = base.ParseError(newResp(500, nil), "boom")
	if HTTPHeaders(err) != nil {
		t.Errorf("headers should stay unset: %+v", HTTPHeaders(err))
	}
	if HTTPStatus(err) != 500 {
		t.Errorf("status = %d", HTTPStatus(err))
	}
	if !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("message = %q", err.Error())
	}
}

func TestBaseLLMChatSkipsThinking(t *testing.T) {
	base := NewBaseLLM("openai", LLMOptions{Model: "dummy-model", ContextLength: 200_000})
	base.StreamChatHook = func(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
		if err := emit(core.ChatMessage{Role: "thinking", Content: "private reasoning "}); err != nil {
			return core.PromptLog{}, err
		}
		return core.PromptLog{}, emit(core.ChatMessage{Role: "assistant", Content: "feat: add thing"})
	}
	response, err := base.Chat(context.Background(), []core.ChatMessage{{Role: "user", Content: "Write a commit message"}}, &core.LLMFullCompletionOptions{})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if response.Role != "assistant" || response.Content != "feat: add thing" {
		t.Fatalf("response = %+v", response)
	}
	if msg, ok := response.Content.(string); !ok || strings.Contains(msg, "private reasoning") {
		t.Fatalf("thinking leaked into the answer")
	}
}

func TestBaseLLMChatPropagatesError(t *testing.T) {
	base := newDummyLLM(LLMOptions{Model: "dummy-model"})
	base.StreamChatHook = func(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
		return core.PromptLog{}, errors.New("boom")
	}
	if _, err := base.Chat(context.Background(), []core.ChatMessage{{Role: "user", Content: "hi"}}, &core.LLMFullCompletionOptions{}); err == nil {
		t.Fatalf("expected an error")
	}
}
