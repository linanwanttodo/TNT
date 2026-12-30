// MockApiClient：测试用的平台 API 客户端替身。
//
// # Mock API Client
//
// 来源：extensions/cli/test-utils/mocks/MockApiClient.ts
package mocks

// MockApiClient 返回固定结果的 API 客户端。
type MockApiClient struct{}

// ListAssistants 返回空列表。
func (c *MockApiClient) ListAssistants() ([]any, error) {
	return []any{}, nil
}

// GetAssistant 返回一份最小的 assistant 配置。
func (c *MockApiClient) GetAssistant() (map[string]any, error) {
	return map[string]any{
		"configResult": map[string]any{
			"config": map[string]any{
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
			},
		},
	}, nil
}

// SyncSecrets 返回空列表。
func (c *MockApiClient) SyncSecrets() ([]any, error) {
	return []any{}, nil
}
