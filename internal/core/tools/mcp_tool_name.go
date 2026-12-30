// MCP 工具名前缀规则：把服务器名归一化后拼在工具名前。
// 来源：core/tools/mcpToolName.ts
package tools

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

var (
	mcpNonAlnum   = regexp.MustCompile(`[^a-z0-9]+`)
	mcpMultiUnder = regexp.MustCompile(`_+`)
	mcpEdgeUnder  = regexp.MustCompile(`^_+|_+$`)
)

// GetMCPToolName 返回某个 MCP 服务器下工具的带前缀名称。
func GetMCPToolName(server core.MCPServerStatus, tool core.MCPTool) string {
	return GetToolNameFromMCPServer(server.Name, tool.Name)
}

// GetToolNameFromMCPServer 把服务器名的非字母数字序列替换为下划线并裁剪首尾下划线，
// 若工具名已以该前缀开头则原样返回，否则拼成 `<prefix>_<toolName>`。
func GetToolNameFromMCPServer(serverName, toolName string) string {
	serverPrefix := strings.ToLower(serverName)
	serverPrefix = mcpNonAlnum.ReplaceAllString(serverPrefix, "_")
	serverPrefix = mcpEdgeUnder.ReplaceAllString(serverPrefix, "")
	serverPrefix = mcpMultiUnder.ReplaceAllString(serverPrefix, "_")

	if strings.HasPrefix(toolName, serverPrefix) {
		return toolName
	}
	return serverPrefix + "_" + toolName
}
