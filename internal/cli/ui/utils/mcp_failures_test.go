// 失败 MCP 服务器名单收集测试。
// 来源：extensions/cli/src/ui/utils/mcpFailures.test.ts
package utils

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/services"
)

func mcpConnection(name string, status services.MCPServerStatus) services.MCPConnectionInfo {
	return services.MCPConnectionInfo{
		Config:   services.MCPServerConfig{Name: name},
		Status:   status,
		Tools:    []services.MCPTool{},
		Prompts:  []services.MCPPrompt{},
		Warnings: []string{},
	}
}

func TestCollectFailedMcpServerNames(t *testing.T) {
	t.Run("returns nothing when no connection is defined", func(t *testing.T) {
		if got := CollectFailedMcpServerNames(nil); len(got) != 0 {
			t.Fatalf("got %v, want []", got)
		}
	})

	t.Run("returns nothing when every server connected", func(t *testing.T) {
		connections := []services.MCPConnectionInfo{
			mcpConnection("alpha", services.MCPServerStatusConnected),
			mcpConnection("beta", services.MCPServerStatusConnecting),
		}
		if got := CollectFailedMcpServerNames(connections); len(got) != 0 {
			t.Fatalf("got %v, want []", got)
		}
	})

	t.Run("returns the names of servers that failed", func(t *testing.T) {
		connections := []services.MCPConnectionInfo{
			mcpConnection("alpha", services.MCPServerStatusConnected),
			mcpConnection("beta", services.MCPServerStatusError),
			mcpConnection("gamma", services.MCPServerStatusError),
		}
		want := []string{"beta", "gamma"}
		if got := CollectFailedMcpServerNames(connections); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("falls back to a placeholder when a failed server has no name", func(t *testing.T) {
		connections := []services.MCPConnectionInfo{
			{
				Config:   services.MCPServerConfig{},
				Status:   services.MCPServerStatusError,
				Tools:    []services.MCPTool{},
				Prompts:  []services.MCPPrompt{},
				Warnings: []string{},
			},
		}
		want := []string{"unknown"}
		if got := CollectFailedMcpServerNames(connections); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
}
