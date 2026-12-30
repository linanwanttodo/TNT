// 模型配置存储测试：useResponsesApi 持久化与向导写入。
//
// 来源：extensions/cli/src/services/modelConfigStore.test.ts
package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	cliConfig "github.com/linanwanttodo/TNT/internal/cli/config"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func modelConfigTestStrPtr(value string) *string { return &value }

func setupModelConfigTestFile(t *testing.T) string {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	previousPath := modelConfigPathHook
	previousReload := modelConfigReloadHook
	modelConfigPathHook = func() string { return configPath }
	// 测试宿主没有加载服务容器，重载是空操作。
	modelConfigReloadHook = func() error { return nil }
	t.Cleanup(func() {
		modelConfigPathHook = previousPath
		modelConfigReloadHook = previousReload
	})
	return configPath
}

func readConfigText(t *testing.T, configPath string) string {
	t.Helper()
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read %s: %v", configPath, err)
	}
	return string(raw)
}

func TestModelConfigStore(t *testing.T) {
	t.Run("persists useResponsesApi so a Responses model keeps its API type", func(t *testing.T) {
		configPath := setupModelConfigTestFile(t)
		apiBase := "https://api.openai.com/v1/"
		apiKey := "sk-test"
		contextLength := 200_000
		useResponsesAPI := true
		if _, err := AddDeclaredModel(ModelConfigInput{
			Name:            "gpt-5.2",
			Model:           "gpt-5.2",
			Provider:        "openai",
			APIBase:         &apiBase,
			APIKey:          &apiKey,
			Roles:           []string{"chat"},
			ContextLength:   &contextLength,
			UseResponsesAPI: &useResponsesAPI,
		}); err != nil {
			t.Fatalf("AddDeclaredModel: %v", err)
		}

		written := readConfigText(t, configPath)
		if !strings.Contains(written, "useResponsesApi: true") {
			t.Fatalf("config.yaml = %q, want useResponsesApi: true", written)
		}
		declared, err := ReadDeclaredModels(configPath)
		if err != nil || len(declared) == 0 {
			t.Fatalf("ReadDeclaredModels = %v, %v", declared, err)
		}
		if declared[0].UseResponsesAPI == nil || !*declared[0].UseResponsesAPI {
			t.Fatalf("useResponsesApi = %v, want true", declared[0].UseResponsesAPI)
		}
	})

	t.Run("persists useResponsesApi false for a Chat Completions model", func(t *testing.T) {
		configPath := setupModelConfigTestFile(t)
		apiBase := "https://api.openai.com/v1/"
		apiKey := "sk-test"
		useResponsesAPI := false
		if _, err := AddDeclaredModel(ModelConfigInput{
			Name:            "gpt-4.1",
			Model:           "gpt-4.1",
			Provider:        "openai",
			APIBase:         &apiBase,
			APIKey:          &apiKey,
			Roles:           []string{"chat"},
			UseResponsesAPI: &useResponsesAPI,
		}); err != nil {
			t.Fatalf("AddDeclaredModel: %v", err)
		}

		written := readConfigText(t, configPath)
		if !strings.Contains(written, "useResponsesApi: false") {
			t.Fatalf("config.yaml = %q, want useResponsesApi: false", written)
		}
		declared, err := ReadDeclaredModels(configPath)
		if err != nil || len(declared) == 0 {
			t.Fatalf("ReadDeclaredModels = %v, %v", declared, err)
		}
		if declared[0].UseResponsesAPI == nil || *declared[0].UseResponsesAPI {
			t.Fatalf("useResponsesApi = %v, want false", declared[0].UseResponsesAPI)
		}
	})

	t.Run("leaves the flag out for providers without a Responses route", func(t *testing.T) {
		configPath := setupModelConfigTestFile(t)
		apiBase := "https://api.anthropic.com/v1"
		apiKey := "sk-ant-test"
		if _, err := AddDeclaredModel(ModelConfigInput{
			Name:     "claude-sonnet-4-5",
			Model:    "claude-sonnet-4-5",
			Provider: "anthropic",
			APIBase:  &apiBase,
			APIKey:   &apiKey,
			Roles:    []string{"chat"},
		}); err != nil {
			t.Fatalf("AddDeclaredModel: %v", err)
		}

		written := readConfigText(t, configPath)
		if strings.Contains(written, "useResponsesApi") {
			t.Fatalf("config.yaml = %q, should not contain useResponsesApi", written)
		}
	})

	t.Run("writes the chosen API type when a model is added from the wizard", func(t *testing.T) {
		configPath := setupModelConfigTestFile(t)
		mocks := setupModelCatalogMocks(t)
		mocks.available = []coreservices.ChatModelInfo{{Name: "gpt-5.2", Provider: "openai", Index: 0}}
		if _, err := ApplyProviderSetup(cliConfig.ProviderSetup{
			Protocol: "openai-responses",
			APIBase:  "https://api.openai.com/v1/",
			APIKey:   "sk-test",
			Model:    "gpt-5.2",
		}); err != nil {
			t.Fatalf("ApplyProviderSetup: %v", err)
		}

		written := readConfigText(t, configPath)
		if !strings.Contains(written, "provider: openai") {
			t.Fatalf("config.yaml = %q, want provider: openai", written)
		}
		if !strings.Contains(written, "useResponsesApi: true") {
			t.Fatalf("config.yaml = %q, want useResponsesApi: true", written)
		}
	})

	t.Run("forces Chat Completions when that API type is chosen", func(t *testing.T) {
		configPath := setupModelConfigTestFile(t)
		mocks := setupModelCatalogMocks(t)
		mocks.available = []coreservices.ChatModelInfo{{Name: "gpt-4.1", Provider: "openai", Index: 0}}
		if _, err := ApplyProviderSetup(cliConfig.ProviderSetup{
			Protocol: "openai-chat-completions",
			APIBase:  "https://api.openai.com/v1/",
			APIKey:   "sk-test",
			Model:    "gpt-4.1",
		}); err != nil {
			t.Fatalf("ApplyProviderSetup: %v", err)
		}

		written := readConfigText(t, configPath)
		if !strings.Contains(written, "useResponsesApi: false") {
			t.Fatalf("config.yaml = %q, want useResponsesApi: false", written)
		}
	})

	t.Run("does not write an OpenAI switch for Anthropic", func(t *testing.T) {
		configPath := setupModelConfigTestFile(t)
		mocks := setupModelCatalogMocks(t)
		mocks.available = []coreservices.ChatModelInfo{{Name: "claude-sonnet-4-5", Provider: "anthropic", Index: 0}}
		if _, err := ApplyProviderSetup(cliConfig.ProviderSetup{
			Protocol: "anthropic-messages",
			APIBase:  "https://api.anthropic.com/v1",
			APIKey:   "sk-ant-test",
			Model:    "claude-sonnet-4-5",
		}); err != nil {
			t.Fatalf("ApplyProviderSetup: %v", err)
		}

		written := readConfigText(t, configPath)
		if !strings.Contains(written, "provider: anthropic") {
			t.Fatalf("config.yaml = %q, want provider: anthropic", written)
		}
		if strings.Contains(written, "useResponsesApi") {
			t.Fatalf("config.yaml = %q, should not contain useResponsesApi", written)
		}
	})
}

// 保持 modelConfigTestStrPtr 的用途，供后续补丁测试复用。
var _ = modelConfigTestStrPtr
