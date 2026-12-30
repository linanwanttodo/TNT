// YAML 配置块（规则、MCP server）到核心运行时类型的转换。
//
// 来源：core/config/yaml/yamlToTntConfig.ts
package yaml

import (
	"github.com/linanwanttodo/TNT/internal/core"
)

// MCPServer 是 config.yaml 里的 MCP server 定义。
type MCPServer struct {
	Name              string               `json:"name"`
	Type              string               `json:"type,omitempty"`
	Command           string               `json:"command,omitempty"`
	Args              []string             `json:"args,omitempty"`
	Cwd               string               `json:"cwd,omitempty"`
	Env               map[string]string    `json:"env,omitempty"`
	URL               string               `json:"url,omitempty"`
	APIKey            string               `json:"apiKey,omitempty"`
	RequestOptions    *core.RequestOptions `json:"requestOptions,omitempty"`
	FaviconURL        string               `json:"faviconUrl,omitempty"`
	ConnectionTimeout int                  `json:"connectionTimeout,omitempty"`
	SourceFile        string               `json:"sourceFile,omitempty"`
}

// InternalMcpOptions 是传给 MCP manager 的 server 连接选项。
type InternalMcpOptions struct {
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	FaviconURL     string               `json:"faviconUrl,omitempty"`
	Timeout        int                  `json:"timeout,omitempty"`
	SourceFile     string               `json:"sourceFile,omitempty"`
	Type           string               `json:"type,omitempty"`
	Command        string               `json:"command,omitempty"`
	Args           []string             `json:"args,omitempty"`
	Cwd            string               `json:"cwd,omitempty"`
	Env            map[string]string    `json:"env,omitempty"`
	URL            string               `json:"url,omitempty"`
	APIKey         string               `json:"apiKey,omitempty"`
	RequestOptions *core.RequestOptions `json:"requestOptions,omitempty"`
}

// ConvertYamlRuleToTntRule 把 YAML 规则（字符串或对象）转成带来源的规则。
func ConvertYamlRuleToTntRule(rule any) core.RuleWithSource {
	if str, ok := rule.(string); ok {
		return core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{Source: "rules-block"},
			Rule:         str,
		}
	}
	entry, _ := rule.(map[string]any)
	text, _ := entry["rule"].(string)
	result := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{Source: "rules-block"},
		Rule:         text,
	}
	if globs, ok := entry["globs"]; ok {
		result.Globs = globs
	}
	if name, ok := entry["name"].(string); ok {
		result.Name = name
	}
	if description, ok := entry["description"].(string); ok {
		result.Description = description
	}
	if sourceFile, ok := entry["sourceFile"].(string); ok {
		result.SourceFile = sourceFile
	}
	if alwaysApply, ok := entry["alwaysApply"].(bool); ok {
		result.AlwaysApply = &alwaysApply
	}
	invokable := false
	if rawInvokable, ok := entry["invokable"].(bool); ok {
		invokable = rawInvokable
	}
	result.Invokable = &invokable
	return result
}

// ConvertYamlMcpConfigToInternalMcpOptions 把 YAML MCP server 转成内部连接选项。
func ConvertYamlMcpConfigToInternalMcpOptions(config MCPServer, globalRequestOptions *core.RequestOptions) InternalMcpOptions {
	shared := InternalMcpOptions{
		ID:         config.Name,
		Name:       config.Name,
		FaviconURL: config.FaviconURL,
		Timeout:    config.ConnectionTimeout,
		SourceFile: config.SourceFile,
	}
	// Stdio
	if config.Command != "" {
		shared.Type = config.Type
		shared.Command = config.Command
		shared.Args = config.Args
		shared.Cwd = config.Cwd
		shared.Env = config.Env
		return shared
	}
	// HTTP/SSE
	shared.Type = config.Type
	shared.URL = config.URL
	shared.APIKey = config.APIKey
	shared.RequestOptions = mergeConfigYamlRequestOptions(config.RequestOptions, globalRequestOptions)
	return shared
}
