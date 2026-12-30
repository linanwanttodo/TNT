// 收集连接失败的 MCP 服务器名称：连接在启动横幅之后才结束，
// 所以由调用方把失败名单写进 transcript，而不是横幅。
// 来源：extensions/cli/src/ui/utils/mcpFailures.ts
package utils

import "github.com/linanwanttodo/TNT/internal/core/services"

// CollectFailedMcpServerNames 返回 status 为 error 的 MCP 服务器名称；
// 未配置名称时用 "unknown" 占位。
func CollectFailedMcpServerNames(connections []services.MCPConnectionInfo) []string {
	names := []string{}
	for _, connection := range connections {
		if connection.Status != services.MCPServerStatusError {
			continue
		}
		name := connection.Config.Name
		if name == "" {
			name = "unknown"
		}
		names = append(names, name)
	}
	return names
}
