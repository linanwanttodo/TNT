// 本文件：适配器配置构造测试与 live API 集成测试表。
// 来源：packages/openai-adapters/src/test/main.test.ts
package test

import (
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestConfigurationDeepSeekBaseURL(t *testing.T) {
	deepseek := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{Provider: "deepseek", APIKey: "sk-xxx"})
	api, ok := deepseek.(*apis.DeepSeekApi)
	if !ok {
		t.Fatalf("类型 = %T，期望 *apis.DeepSeekApi", deepseek)
	}
	if api.APIBase != apis.DeepSeekAPIBase {
		t.Errorf("baseURL = %q，期望 %q", api.APIBase, apis.DeepSeekAPIBase)
	}
	if api.Config.APIKey != "sk-xxx" {
		t.Errorf("apiKey = %q", api.Config.APIKey)
	}

	deepseek2 := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
		Provider: "deepseek", APIKey: "sk-xxx", APIBase: "https://api.example.com",
	})
	if api2, ok := deepseek2.(*apis.DeepSeekApi); !ok || api2.APIBase != "https://api.example.com" {
		t.Errorf("自定义 apiBase 未保留：%#v", deepseek2)
	}
}

func TestConfigurationInceptionBaseURL(t *testing.T) {
	inception := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{Provider: "inception", APIKey: "sk-xxx"})
	api, ok := inception.(*apis.InceptionApi)
	if !ok {
		t.Fatalf("类型 = %T，期望 *apis.InceptionApi", inception)
	}
	if api.APIBase != apis.InceptionAPIBase {
		t.Errorf("baseURL = %q，期望 %q", api.APIBase, apis.InceptionAPIBase)
	}
	if api.Config.APIKey != "sk-xxx" {
		t.Errorf("apiKey = %q", api.Config.APIKey)
	}

	inception2 := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
		Provider: "inception", APIKey: "sk-xxx", APIBase: "https://api.example.com",
	})
	if api2, ok := inception2.(*apis.InceptionApi); !ok || api2.APIBase != "https://api.example.com" {
		t.Errorf("自定义 apiBase 未保留：%#v", inception2)
	}
}

func TestConfigurationAzureBaseURL(t *testing.T) {
	cases := []struct {
		name    string
		apiBase string
		want    string
	}{
		{"根 URL 带斜杠", "https://test-azure-openai.azure.com/", "https://test-azure-openai.azure.com/openai/deployments/gpt-4.1"},
		{"带路径与斜杠", "https://test-azure-openai.azure.com/v1/", "https://test-azure-openai.azure.com/v1/openai/deployments/gpt-4.1"},
		{"根 URL 无斜杠", "https://test-azure-openai.azure.com", "https://test-azure-openai.azure.com/openai/deployments/gpt-4.1"},
		{"带路径无斜杠", "https://test-azure-openai.azure.com/v1", "https://test-azure-openai.azure.com/v1/openai/deployments/gpt-4.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
				Provider: "azure",
				APIKey:   "sk-xxx",
				APIBase:  tc.apiBase,
				Env: map[string]string{
					"deployment": "gpt-4.1",
					"apiType":    "azure-openai",
					"apiVersion": "2023-05-15",
				},
			})
			azure, ok := api.(*apis.AzureApi)
			if !ok {
				t.Fatalf("类型 = %T，期望 *apis.AzureApi", api)
			}
			if azure.APIBase != tc.want {
				t.Errorf("baseURL = %q，期望 %q", azure.APIBase, tc.want)
			}
			if azure.Config.APIKey != "sk-xxx" {
				t.Errorf("apiKey = %q", azure.Config.APIKey)
			}
		})
	}
}

func TestConfigurationOllamaAPIBase(t *testing.T) {
	cases := []struct {
		name    string
		apiBase string
		want    string
	}{
		{"默认", "", "http://localhost:11434/v1/"},
		{"追加 /v1", "http://localhost:123", "http://localhost:123/v1/"},
		{"已有 /v1 不重复", "http://localhost:123/v1/", "http://localhost:123/v1/"},
		{"类似 myhostv1/ 仍追加", "https://myhostv1/", "https://myhostv1/v1/"},
		{"保留查询参数", "https://test.com:123/ollama-server?x=1", "https://test.com:123/ollama-server/v1/?x=1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{Provider: "ollama", APIBase: tc.apiBase})
			ollama, ok := api.(*apis.OllamaApi)
			if !ok {
				t.Fatalf("类型 = %T，期望 *apis.OllamaApi", api)
			}
			if ollama.APIBase != tc.want {
				t.Errorf("baseURL = %q，期望 %q", ollama.APIBase, tc.want)
			}
		})
	}
}

func TestConfigurationBedrockAuthentication(t *testing.T) {
	t.Run("API key", func(t *testing.T) {
		api := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
			Provider: "bedrock", APIKey: "test-api-key", Env: map[string]string{"region": "us-east-1"},
		})
		if _, ok := api.(*apis.BedrockApi); !ok {
			t.Fatalf("类型 = %T，期望 *apis.BedrockApi", api)
		}
	})
	t.Run("IAM 凭据", func(t *testing.T) {
		api := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
			Provider: "bedrock",
			Env: map[string]string{
				"region": "us-west-2", "accessKeyId": "test-access-key", "secretAccessKey": "test-secret-key",
			},
		})
		if _, ok := api.(*apis.BedrockApi); !ok {
			t.Fatalf("类型 = %T，期望 *apis.BedrockApi", api)
		}
	})
	t.Run("AWS profile", func(t *testing.T) {
		api := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
			Provider: "bedrock",
			Env:      map[string]string{"region": "eu-west-1", "profile": "my-profile"},
		})
		if _, ok := api.(*apis.BedrockApi); !ok {
			t.Fatalf("类型 = %T，期望 *apis.BedrockApi", api)
		}
	})
	t.Run("只给 accessKeyId 报错", func(t *testing.T) {
		_, err := apis.NewBedrockApi(apis.LlmConfig{
			Provider: "bedrock",
			Env:      map[string]string{"region": "us-east-1", "accessKeyId": "test-access-key"},
		})
		if err == nil || !strings.Contains(err.Error(), "secretAccessKey is required") {
			t.Fatalf("err = %v，期望包含 secretAccessKey is required", err)
		}
	})
	t.Run("只给 secretAccessKey 报错", func(t *testing.T) {
		_, err := apis.NewBedrockApi(apis.LlmConfig{
			Provider: "bedrock",
			Env:      map[string]string{"region": "us-east-1", "secretAccessKey": "test-secret-key"},
		})
		if err == nil || !strings.Contains(err.Error(), "accessKeyId is required") {
			t.Fatalf("err = %v，期望包含 accessKeyId is required", err)
		}
	})
}

// liveTestConfig 是 live 集成测试表的一项。
type liveTestConfig struct {
	provider string
	model    string
	envKey   string
	apiBase  string
	env      map[string]string
	roles    []string
	options  *TestConfigOptions
}

func TestLiveAPIKeyProviders(t *testing.T) {
	if os.Getenv("IGNORE_API_KEY_TESTS") == "true" {
		t.Skip("IGNORE_API_KEY_TESTS 已设置，跳过 API key 测试")
	}
	tests := []liveTestConfig{
		{provider: "openai", model: "gpt-4o", envKey: "OPENAI_API_KEY", roles: []string{"chat"}, options: &TestConfigOptions{ExpectUsage: true}},
		{provider: "openai", model: "gpt-4o-mini", envKey: "OPENAI_API_KEY", roles: []string{"chat"}, options: &TestConfigOptions{ExpectUsage: true}},
		{provider: "anthropic", model: "claude-haiku-4-5", envKey: "ANTHROPIC_API_KEY", roles: []string{"chat"}, options: &TestConfigOptions{ExpectUsage: true}},
		{provider: "gemini", model: "gemini-2.5-pro", envKey: "GEMINI_API_KEY", roles: []string{"chat"}, options: &TestConfigOptions{ExpectUsage: true}},
		{provider: "gemini", model: "gemini-2.5-flash", envKey: "GEMINI_API_KEY", roles: []string{"chat"}, options: &TestConfigOptions{ExpectUsage: true}},
		{provider: "mistral", model: "codestral-latest", envKey: "MISTRAL_API_KEY", roles: []string{"chat", "autocomplete"}, options: &TestConfigOptions{ExpectUsage: true}},
		{provider: "openai", model: "text-embedding-3-small", envKey: "OPENAI_API_KEY", roles: []string{"embed"}},
		{provider: "voyage", model: "voyage-code-3", envKey: "VOYAGE_API_KEY", roles: []string{"embed"}},
		{provider: "voyage", model: "rerank-lite-1", envKey: "VOYAGE_API_KEY", roles: []string{"rerank"}},
		{provider: "relace", model: "instant-apply", envKey: "RELACE_API_KEY", roles: []string{"chat"}, options: &TestConfigOptions{SkipTools: true, ExpectUsage: true, SkipSystemMessage: true}},
		{provider: "inception", model: "mercury-coder", envKey: "INCEPTION_API_KEY", roles: []string{"chat"}, options: &TestConfigOptions{ExpectUsage: true}},
		{
			provider: "azure", model: "gpt-4.1", envKey: "AZURE_OPENAI_GPT41_API_KEY",
			apiBase: "https://continue-openai.openai.azure.com", roles: []string{"chat"},
			env: map[string]string{"deployment": "gpt-4.1", "apiVersion": "2024-02-15-preview", "apiType": "azure-openai"},
		},
	}

	for _, config := range tests {
		apiKey := os.Getenv(config.envKey)
		if apiKey == "" {
			continue
		}
		config := config
		t.Run(config.provider+"/"+config.model, func(t *testing.T) {
			api := GetLlmAPI(t, openai_adapters.LLMConfig{
				Provider: config.provider,
				Model:    config.model,
				APIKey:   apiKey,
				APIBase:  config.apiBase,
				Env:      config.env,
			})
			for _, role := range config.roles {
				switch role {
				case "chat", "summarize", "edit", "apply":
					TestChat(t, api, config.model, config.options)
				case "embed":
					TestEmbed(t, api, config.model)
				case "rerank":
					TestRerank(t, api, config.model)
				case "autocomplete":
					TestFim(t, api, config.model)
				}
			}
		})
	}
}
