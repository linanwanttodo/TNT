// Claude Desktop / Claude Code 风格 MCP JSON 配置的 schema 与类型。
//
// 来源：packages/config-yaml/src/schemas/mcp/json.ts
package mcp

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// McpJsonConfig 对应 TS 的 McpJsonConfig 联合（http/sse 或 stdio 条目）。
// 用单个结构体承载两种形态：stdio 条目带 Command，http/sse 条目带 URL。
type McpJsonConfig struct {
	Type    *string           `json:"type,omitempty"`
	URL     *string           `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Command *string           `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	EnvFile *string           `json:"envFile,omitempty"`
}

// HttpMcpJsonConfig / SseMcpJsonConfig / StdioMcpJsonConfig 是 TS 中各分支类型的别名。
type (
	HttpMcpJsonConfig  = McpJsonConfig
	SseMcpJsonConfig   = McpJsonConfig
	StdioMcpJsonConfig = McpJsonConfig
)

// HttpOrSseMcpJsonSchema 对应 TS 的 httpOrSseMcpJsonSchema。
var HttpOrSseMcpJsonSchema = data.Schema{
	"type":    data.Enum("sse", "http").Opt(),
	"url":     data.Str(),
	"headers": data.Record(data.Str()).Opt(),
}

// StdioMcpJsonSchema 对应 TS 的 stdioMcpJsonSchema。
var StdioMcpJsonSchema = data.Schema{
	"type":    data.Enum("stdio").Opt(),
	"command": data.Str(),
	"args":    data.Arr(data.Str()).Opt(),
	"env":     data.Record(data.Str()).Opt(),
	"envFile": data.Str().Opt(),
}

// McpServersJsonSchema 对应 TS 的 mcpServersJsonSchema（单个 server 的联合）。
var McpServersJsonSchema = data.Union(
	HttpOrSseMcpJsonSchema.AsField(),
	StdioMcpJsonSchema.AsField(),
)

// McpServersRecordSchema 对应 TS 的 mcpServersRecordSchema（名称 → server）。
var McpServersRecordSchema = data.Record(McpServersJsonSchema)

// McpServersJsonConfigRecord 是 server 名到配置的映射。
type McpServersJsonConfigRecord = map[string]McpJsonConfig

// McpServersJsonConfigFile 对应 TS 的 McpServersJsonConfigFile。
type McpServersJsonConfigFile struct {
	MCPServers map[string]McpJsonConfig `json:"mcpServers"`
}

// ClaudeDesktopLikeConfigFileSchema 对应 TS 的 claudeDesktopLikeConfigFileSchema。
var ClaudeDesktopLikeConfigFileSchema = data.Schema{
	"mcpServers": McpServersRecordSchema,
}

// ClaudeCodeProject 是 claudeCodeLikeConfigFileSchema 里 projects.* 的条目。
type ClaudeCodeProject struct {
	MCPServers map[string]McpJsonConfig `json:"mcpServers,omitempty"`
}

// ClaudeCodeLikeConfigFile 对应 TS 的 claudeCodeLikeConfigFileSchema 推断类型。
type ClaudeCodeLikeConfigFile struct {
	MCPServers map[string]McpJsonConfig     `json:"mcpServers,omitempty"`
	Projects   map[string]ClaudeCodeProject `json:"projects"`
}

// ClaudeCodeLikeConfigFileSchema 对应 TS 的 claudeCodeLikeConfigFileSchema。
var ClaudeCodeLikeConfigFileSchema = data.Schema{
	"mcpServers": McpServersRecordSchema.Opt(),
	"projects": data.Record(data.Obj(data.Schema{
		"mcpServers": McpServersRecordSchema.Opt(),
	})),
}

// ParseMcpJsonConfig 校验单个 server 的 JSON 配置。
func ParseMcpJsonConfig(input map[string]any) (McpJsonConfig, error) {
	parsed, err := McpServersJsonSchema.Parse(input)
	if err != nil {
		return McpJsonConfig{}, err
	}
	var out McpJsonConfig
	if err := data.Decode(parsed, &out); err != nil {
		return McpJsonConfig{}, err
	}
	return out, nil
}

// ParseMcpServersRecord 校验 mcpServers 映射。
func ParseMcpServersRecord(input map[string]any) (map[string]McpJsonConfig, error) {
	parsed, err := McpServersRecordSchema.Parse(input)
	if err != nil {
		return nil, err
	}
	var out map[string]McpJsonConfig
	if err := data.Decode(parsed, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ParseClaudeDesktopLikeConfigFile 校验 Claude Desktop 风格配置文件。
func ParseClaudeDesktopLikeConfigFile(input map[string]any) (McpServersJsonConfigFile, error) {
	parsed, err := ClaudeDesktopLikeConfigFileSchema.Parse(input)
	if err != nil {
		return McpServersJsonConfigFile{}, err
	}
	var out McpServersJsonConfigFile
	if err := data.Decode(parsed, &out); err != nil {
		return McpServersJsonConfigFile{}, err
	}
	return out, nil
}

// ParseClaudeCodeLikeConfigFile 校验 Claude Code 风格配置文件。
func ParseClaudeCodeLikeConfigFile(input map[string]any) (ClaudeCodeLikeConfigFile, error) {
	parsed, err := ClaudeCodeLikeConfigFileSchema.Parse(input)
	if err != nil {
		return ClaudeCodeLikeConfigFile{}, err
	}
	var out ClaudeCodeLikeConfigFile
	if err := data.Decode(parsed, &out); err != nil {
		return ClaudeCodeLikeConfigFile{}, err
	}
	return out, nil
}
