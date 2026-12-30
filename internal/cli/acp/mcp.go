// ACP 会话级 MCP 服务器描述到 TNT 配置形状的映射：仅重命名 headers 与 env
// 的 name/value 数组为传输构造器读取的 map 形式。
//
// 来源：extensions/cli/src/acp/mcp.ts
package acp

// ACPNameValue 是 ACP 的 {name, value} 条目（env / headers 共用）。
type ACPNameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ACPMcpServer 是 ACP 的 McpServer 联合类型（stdio 或 HTTP/SSE 的扁平表示）。
type ACPMcpServer struct {
	Name    string         `json:"name"`
	Command string         `json:"command,omitempty"`
	Args    []string       `json:"args,omitempty"`
	Env     []ACPNameValue `json:"env,omitempty"`
	Type    string         `json:"type,omitempty"`
	URL     string         `json:"url,omitempty"`
	Headers []ACPNameValue `json:"headers,omitempty"`
}

// ACPMcpRequestOptions 是 HTTP/SSE 服务器的请求选项。
type ACPMcpRequestOptions struct {
	Headers map[string]string `json:"headers"`
}

// ACPMcpServerConfig 对应 TNT 的 MCPServerConfig（需要的最小字段集）。
type ACPMcpServerConfig struct {
	Name           string                `json:"name"`
	Command        string                `json:"command,omitempty"`
	Args           []string              `json:"args,omitempty"`
	Env            map[string]string     `json:"env,omitempty"`
	URL            string                `json:"url,omitempty"`
	Type           string                `json:"type,omitempty"`
	RequestOptions *ACPMcpRequestOptions `json:"requestOptions,omitempty"`
}

// ToMcpServerConfig 把 ACP 服务器描述转换为 TNT 配置。
func ToMcpServerConfig(server ACPMcpServer) ACPMcpServerConfig {
	if server.URL == "" && server.Type == "" {
		env := map[string]string{}
		for _, entry := range server.Env {
			env[entry.Name] = entry.Value
		}
		return ACPMcpServerConfig{
			Name:    server.Name,
			Command: server.Command,
			Args:    server.Args,
			Env:     env,
		}
	}
	headers := map[string]string{}
	for _, header := range server.Headers {
		headers[header.Name] = header.Value
	}
	kind := "streamable-http"
	if server.Type == "sse" {
		kind = "sse"
	}
	return ACPMcpServerConfig{
		Name:           server.Name,
		URL:            server.URL,
		Type:           kind,
		RequestOptions: &ACPMcpRequestOptions{Headers: headers},
	}
}
