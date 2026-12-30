// TNT YAML 配置中的 MCP server schema 与类型（stdio 或 sse/streamable-http）。
//
// 来源：packages/config-yaml/src/schemas/mcp/index.ts
package mcp

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// MCPServer 对应 TS 的 MCPServer 联合（stdio 或 sse/http）。
// 两种形态共用一个结构体：stdio 用 Command/Args/Env/Cwd，sse/http 用 URL/APIKey/RequestOptions。
type MCPServer struct {
	Name              string   `json:"name"`
	ServerName        *string  `json:"serverName,omitempty"`
	FaviconURL        *string  `json:"faviconUrl,omitempty"`
	SourceFile        *string  `json:"sourceFile,omitempty"`
	SourceSlug        *string  `json:"sourceSlug,omitempty"`
	ConnectionTimeout *float64 `json:"connectionTimeout,omitempty"`

	// stdio
	Command *string           `json:"command,omitempty"`
	Type    *string           `json:"type,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Cwd     *string           `json:"cwd,omitempty"`

	// sse / streamable-http
	URL            *string              `json:"url,omitempty"`
	APIKey         *string              `json:"apiKey,omitempty"`
	RequestOptions *data.RequestOptions `json:"requestOptions,omitempty"`
}

// StdioMcpServer / SseMcpServer / HttpMcpServer / PartialMCPServer 是 TS 中分支类型的别名。
type (
	StdioMcpServer   = MCPServer
	SseMcpServer     = MCPServer
	HttpMcpServer    = MCPServer
	PartialMCPServer = MCPServer
)

var baseMcpServerSchema = data.Schema{
	"name":              data.Str(),
	"serverName":        data.Str().Opt(),
	"faviconUrl":        data.Str().Opt(),
	"sourceFile":        data.Str().Opt(), // 加载时补充
	"sourceSlug":        data.Str().Opt(), // 加载时补充
	"connectionTimeout": data.PositiveNum().Opt(),
}

// StdioMcpServerSchema 对应 TS 的 stdioMcpServerSchema。
var StdioMcpServerSchema = baseMcpServerSchema.Extend(data.Schema{
	"command": data.Str(),
	"type":    data.Enum("stdio").Opt(),
	"args":    data.Arr(data.Str()).Opt(),
	"env":     data.Record(data.Str()).Opt(),
	"cwd":     data.Str().Opt(),
})

// SseOrHttpMcpServerSchema 对应 TS 的 sseOrHttpMcpServerSchema。
// url 故意不做 URL 格式校验：schema 注释说明 IP 地址会失败。
var SseOrHttpMcpServerSchema = baseMcpServerSchema.Extend(data.Schema{
	"url":            data.Str(),
	"type":           data.Enum("sse", "streamable-http").Opt(),
	"apiKey":         data.Str().Opt(),
	"requestOptions": data.Obj(data.RequestOptionsSchema).Opt(),
})

// McpServerSchema 对应 TS 的 mcpServerSchema。
var McpServerSchema = data.Union(
	StdioMcpServerSchema.AsField(),
	SseOrHttpMcpServerSchema.AsField(),
)

// PartialMcpServerSchema 对应 TS 的 partialMcpServerSchema。
var PartialMcpServerSchema = data.Union(
	StdioMcpServerSchema.Partial().AsField(),
	SseOrHttpMcpServerSchema.Partial().AsField(),
)

// ParseMCPServer 校验 MCP server 配置并解码为 MCPServer。
func ParseMCPServer(input map[string]any) (MCPServer, error) {
	parsed, err := McpServerSchema.Parse(input)
	if err != nil {
		return MCPServer{}, err
	}
	var out MCPServer
	if err := data.Decode(parsed, &out); err != nil {
		return MCPServer{}, err
	}
	return out, nil
}
