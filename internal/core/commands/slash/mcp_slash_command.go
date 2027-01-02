// MCP prompt 转斜杠命令，以及把 MCP prompt 结果格式化为带角色标签的文本。
//
// 来源：core/commands/slash/mcpSlashCommand.ts
package slash

import (
	"fmt"
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// MCPPromptContent 是 MCP prompt 消息内容（text 类型）。
type MCPPromptContent struct {
	Type string         `json:"type"`
	Text string         `json:"text,omitempty"`
	Role string         `json:"role,omitempty"`
	Meta map[string]any `json:"_meta,omitempty"`
}

// MCPPromptMessage 是 MCP prompt 结果里的一条消息。
type MCPPromptMessage struct {
	Role    string           `json:"role,omitempty"`
	Content MCPPromptContent `json:"content"`
}

// MCPPromptResult 是 MCP getPrompt 的返回结构。
type MCPPromptResult struct {
	Messages []MCPPromptMessage `json:"messages"`
}

// ConstructMcpSlashCommand 构造来自 MCP prompt 的斜杠命令。
// client 参数保留与 TS 对齐的签名，当前实现不使用。
func ConstructMcpSlashCommand(client any, name string, description string, args []string) core.SlashCommandWithSource {
	if description == "" {
		description = i18n.T("mcpSlash.promptDefault", nil)
	}
	return core.SlashCommandWithSource{
		SlashCommandDescription: core.SlashCommandDescription{
			Name:        name,
			Description: description,
			Params:      map[string]any{},
		},
		Source: "mcp-prompt",
	}
}

// StringifyMcpPrompt 把 MCP prompt 的各条消息拼成 `<role/>\ntext\n<role/>` 形式；
// 非 text 内容跳过并输出警告。
func StringifyMcpPrompt(prompt MCPPromptResult) string {
	stringified := ""
	for _, message := range prompt.Messages {
		if message.Content.Type != "text" {
			fmt.Fprintln(os.Stderr, i18n.T("mcpSlash.unsupportedWarning", map[string]any{"type": message.Content.Type}))
			continue
		}
		role := "assistant"
		if message.Content.Role != "" {
			role = message.Content.Role
		} else if rawRole, ok := message.Content.Meta["role"].(string); ok && rawRole != "" {
			role = rawRole
		}
		stringified += "<" + role + "/>\n" + message.Content.Text + "\n<" + role + "/>"
	}
	return stringified
}
