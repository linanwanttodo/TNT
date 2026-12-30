// TUIChat 测试的基础夹具：mock assistant 配置与默认 props。
//
// 来源：extensions/cli/test-utils/TUIChat.setup.ts
package test_utils

// 说明：TS 在本文件里重导出 mocks/ 下的三个类。Go 里只含 _test.go 的子包
// 不能被其它包导入，所以这里给出等价的本地替身；mocks/ 目录仍保留逐文件移植
// 的版本供该包自身测试编译。

// MockApiClient 返回固定结果的平台 API 客户端替身。
type MockApiClient struct{}

// ListAssistants 返回空列表。
func (c *MockApiClient) ListAssistants() ([]any, error) { return []any{}, nil }

// GetAssistant 返回最小 assistant 配置。
func (c *MockApiClient) GetAssistant() (map[string]any, error) {
	return map[string]any{
		"configResult": map[string]any{"config": MockAssistant},
	}, nil
}

// SyncSecrets 返回空列表。
func (c *MockApiClient) SyncSecrets() ([]any, error) { return []any{}, nil }

// MockLlmApi 是 LLM API 的替身。
type MockLlmApi struct{}

// ChatCompletionStream 返回一个只产出结束增量的流。
func (m *MockLlmApi) ChatCompletionStream() <-chan map[string]any {
	ch := make(chan map[string]any, 1)
	ch <- map[string]any{
		"choices": []any{
			map[string]any{"delta": map[string]any{}, "index": 0, "finish_reason": "stop"},
		},
	}
	close(ch)
	return ch
}

// MockMCPService 是 MCP 服务的替身。
type MockMCPService struct{}

// GetTools 返回空列表。
func (s *MockMCPService) GetTools() []any { return []any{} }

// GetPrompts 返回空列表。
func (s *MockMCPService) GetPrompts() []any { return []any{} }

// RunTool 返回空内容。
func (s *MockMCPService) RunTool() map[string]any { return map[string]any{"content": []any{}} }

// GetServerInfo 返回已连接服务器的最简信息。
func (s *MockMCPService) GetServerInfo() map[string]any {
	return map[string]any{
		"config":      map[string]any{"name": "example"},
		"toolNames":   []any{},
		"promptNames": []any{},
		"warnings":    []any{},
		"status":      "connected",
	}
}

// MockAssistant 是一份最小的 assistant 配置（对应 TS 的 AssistantUnrolled）。
var MockAssistant = map[string]any{
	"name": "test-assistant",
	"models": []any{
		map[string]any{
			"provider": "openai",
			"name":     "test-model",
			"model":    "test-model",
		},
	},
	"systemMessage": "You are a helpful assistant",
	"tools":         []any{},
	"mcpServers":    []any{},
}

// MockGlobFiles 是 TS 里 vi.mock("glob") 返回的仓库文件列表（Go 侧不改全局模块）。
var MockGlobFiles = []string{
	".env.example",
	".gitignore",
	"AGENTS.md",
	"CHANGELOG.md",
	"README.md",
	"package.json",
	"src/index.ts",
	"src/types.ts",
	"LICENSE",
	"test-file.txt",
}

// CreateProps 返回 TUIChat 测试的默认 props，并用 overrides 覆盖。
func CreateProps(overrides map[string]any) map[string]any {
	props := map[string]any{
		"config":          MockAssistant,
		"model":           "test-model",
		"llmApi":          &MockLlmApi{},
		"mcpService":      &MockMCPService{},
		"apiClient":       &MockApiClient{},
		"configPath":      nil,
		"initialPrompt":   nil,
		"resume":          false,
		"additionalRules": []any{},
	}
	for key, value := range overrides {
		props[key] = value
	}
	return props
}
