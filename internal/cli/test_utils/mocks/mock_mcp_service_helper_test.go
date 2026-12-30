// MockMCPService：测试用的 MCP 服务替身。
//
// # Mock MCP Service
//
// 来源：extensions/cli/test-utils/mocks/MockMCPService.ts
package mocks

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core/services"
)

// MockMCPService 继承真实的 MCPService 并覆写所有会碰网络的入口。
type MockMCPService struct {
	*services.MCPService
}

// NewMockMCPService 创建替身。
func NewMockMCPService() *MockMCPService {
	return &MockMCPService{MCPService: services.NewMCPService()}
}

// GetTools 返回空列表。
func (s *MockMCPService) GetTools() []services.MCPTool {
	return []services.MCPTool{}
}

// GetPrompts 返回空列表。
func (s *MockMCPService) GetPrompts() []services.MCPPrompt {
	return []services.MCPPrompt{}
}

// RestartAllServers 空操作。
func (s *MockMCPService) RestartAllServers() error { return nil }

// RunTool 返回空内容。
func (s *MockMCPService) RunTool(name string, args map[string]any, serverName string, ctx context.Context) (any, error) {
	return map[string]any{"content": []any{}}, nil
}

// GetServerInfo 返回一个已连接服务器的最简信息。
func (s *MockMCPService) GetServerInfo(serverName string) map[string]any {
	if serverName != "" {
		return nil
	}
	return map[string]any{
		"config":      map[string]any{"name": "example"},
		"toolNames":   []any{},
		"promptNames": []any{},
		"warnings":    []any{},
		"status":      "connected",
	}
}

// DoInitialize 返回空的 MCP 状态。
func (s *MockMCPService) DoInitialize(assistant map[string]any, hasAgentFile bool, isHeadless *bool) (services.MCPServiceState, error) {
	return services.EmptyMCPState(), nil
}

// StopServer 空操作。
func (s *MockMCPService) StopServer(serverName string) error { return nil }

// RestartServer 空操作。
func (s *MockMCPService) RestartServer(serverName string) error { return nil }

// Cleanup 空操作。
func (s *MockMCPService) Cleanup() error { return nil }
