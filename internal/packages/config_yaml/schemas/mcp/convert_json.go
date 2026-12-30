// Claude Desktop/Code 风格 MCP JSON 配置与 TNT YAML MCP 配置之间的相互转换，
// 包括环境变量模板 ${VAR} ↔ ${{ secrets.VAR }} / ${{ inputs.VAR }} 的互转与告警收集。
//
// 来源：packages/config-yaml/src/schemas/mcp/convertJson.ts
package mcp

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"
)

var (
	jsonEnvTemplateRe = regexp.MustCompile(`\$\{([^}]+)\}`)
	yamlEnvTemplateRe = regexp.MustCompile(`\$\{\{\s*(?:secrets|inputs)\.([^}\s]+)\s*\}\}`)
)

// ConvertJsonEnvToYamlEnv 把 JSON 写法的 ${VAR} 转为 YAML 写法 ${{ secrets.VAR }}。
func ConvertJsonEnvToYamlEnv(env map[string]string) map[string]string {
	if env == nil {
		return nil
	}
	out := make(map[string]string, len(env))
	for key, value := range env {
		out[key] = jsonEnvTemplateRe.ReplaceAllStringFunc(value, func(match string) string {
			name := jsonEnvTemplateRe.FindStringSubmatch(match)[1]
			return "${{ secrets." + name + " }}"
		})
	}
	return out
}

// ConvertYamlEnvToJsonEnv 把 YAML 写法的 ${{ secrets.VAR }} / ${{ inputs.VAR }} 转为 JSON 写法 ${VAR}。
func ConvertYamlEnvToJsonEnv(env map[string]string) map[string]string {
	if env == nil {
		return nil
	}
	out := make(map[string]string, len(env))
	for key, value := range env {
		out[key] = yamlEnvTemplateRe.ReplaceAllStringFunc(value, func(match string) string {
			name := yamlEnvTemplateRe.FindStringSubmatch(match)[1]
			return "${" + name + "}"
		})
	}
	return out
}

// JsonToYamlResult 是单个 JSON server 转 YAML 的结果。
type JsonToYamlResult struct {
	YamlConfig MCPServer
	Warnings   []string
}

// ConvertJsonMcpConfigToYamlMcpConfig 把 Claude 风格 JSON 配置转为 TNT YAML 配置。
func ConvertJsonMcpConfigToYamlMcpConfig(name string, jsonConfig McpJsonConfig) (JsonToYamlResult, error) {
	warnings := []string{}

	// STDIO
	if jsonConfig.Command != nil {
		if jsonConfig.EnvFile != nil {
			warnings = append(warnings, fmt.Sprintf(
				"envFile is not supported in TNT MCP configuration (server \"%s\"). Environment variables from file will not be used.",
				name,
			))
		}
		stdioType := "stdio"
		stdioConfig := MCPServer{
			Name:    name,
			Type:    &stdioType,
			Command: jsonConfig.Command,
			Args:    jsonConfig.Args,
			Env:     ConvertJsonEnvToYamlEnv(jsonConfig.Env),
		}
		return JsonToYamlResult{YamlConfig: stdioConfig, Warnings: warnings}, nil
	}

	// SSE/HTTP
	if jsonConfig.URL != nil {
		sseOrHTTPConfig := MCPServer{
			Name: name,
			URL:  jsonConfig.URL,
		}
		if jsonConfig.Type != nil {
			t := "sse"
			if *jsonConfig.Type == "http" {
				t = "streamable-http"
			}
			sseOrHTTPConfig.Type = &t
		}
		if jsonConfig.Headers != nil {
			sseOrHTTPConfig.RequestOptions = &data.RequestOptions{Headers: jsonConfig.Headers}
		}
		return JsonToYamlResult{YamlConfig: sseOrHTTPConfig, Warnings: warnings}, nil
	}

	return JsonToYamlResult{}, errors.New("Invalid MCP server configuration")
}

// YamlToJsonResult 是单个 YAML server 转 JSON 的结果。
type YamlToJsonResult struct {
	Name       string
	JSONConfig McpJsonConfig
	MCPTimeout *string
	Warnings   []string
}

// ConvertYamlMcpConfigToJsonMcpConfig 把 TNT YAML 配置转为 Claude 风格 JSON 配置。
func ConvertYamlMcpConfigToJsonMcpConfig(yamlConfig MCPServer) (YamlToJsonResult, error) {
	warnings := []string{}
	if yamlConfig.FaviconURL != nil {
		warnings = append(warnings, fmt.Sprintf(
			"`faviconUrl` from YAML MCP config not supported in Claude-style JSON, will be removed from server %s",
			yamlConfig.Name,
		))
	}

	// Claude 用 MCP_TIMEOUT 环境变量而不是 stdio 配置项。
	var mcpTimeout *string
	if yamlConfig.ConnectionTimeout != nil {
		s := strconv.FormatFloat(*yamlConfig.ConnectionTimeout, 'f', -1, 64)
		mcpTimeout = &s
	}

	// STDIO
	if yamlConfig.Command != nil {
		if yamlConfig.Cwd != nil {
			warnings = append(warnings, fmt.Sprintf(
				"`cwd` from YAML MCP config not supported in Claude-style JSON, will be removed from server %s",
				yamlConfig.Name,
			))
		}
		stdioType := "stdio"
		return YamlToJsonResult{
			Name: yamlConfig.Name,
			JSONConfig: McpJsonConfig{
				Type:    &stdioType,
				Command: yamlConfig.Command,
				Args:    yamlConfig.Args,
				Env:     ConvertYamlEnvToJsonEnv(yamlConfig.Env),
			},
			MCPTimeout: mcpTimeout,
			Warnings:   warnings,
		}, nil
	}

	// SSE/HTTP
	if yamlConfig.URL != nil {
		var headers map[string]string
		if yamlConfig.RequestOptions != nil {
			headers = yamlConfig.RequestOptions.Headers
			for _, key := range unsupportedRequestOptionKeys(yamlConfig.RequestOptions) {
				warnings = append(warnings, fmt.Sprintf(
					"%s requestOption from YAML MCP config not supported in Claude-style JSON, will be ignored in server %s",
					key, yamlConfig.Name,
				))
			}
		}
		httpOrSseConfig := McpJsonConfig{
			URL:     yamlConfig.URL,
			Headers: headers,
		}
		if yamlConfig.Type != nil {
			t := "sse"
			if *yamlConfig.Type == "streamable-http" {
				t = "http"
			}
			httpOrSseConfig.Type = &t
		}
		return YamlToJsonResult{
			Name:       yamlConfig.Name,
			JSONConfig: httpOrSseConfig,
			MCPTimeout: mcpTimeout,
			Warnings:   warnings,
		}, nil
	}

	return YamlToJsonResult{}, errors.New("Invalid MCP server configuration")
}

// unsupportedRequestOptionKeys 返回除 headers 外已设置的 requestOptions 字段名。
func unsupportedRequestOptionKeys(options *data.RequestOptions) []string {
	var keys []string
	if options.Timeout != nil {
		keys = append(keys, "timeout")
	}
	if options.VerifySsl != nil {
		keys = append(keys, "verifySsl")
	}
	if options.CABundlePath != nil {
		keys = append(keys, "caBundlePath")
	}
	if options.Proxy != nil {
		keys = append(keys, "proxy")
	}
	if options.ExtraBodyProperties != nil {
		keys = append(keys, "extraBodyProperties")
	}
	if options.NoProxy != nil {
		keys = append(keys, "noProxy")
	}
	if options.ClientCertificate != nil {
		keys = append(keys, "clientCertificate")
	}
	return keys
}

// McpServersConversionResult 是一次文件级 JSON → YAML server 转换的结果。
type McpServersConversionResult struct {
	YamlConfigs []MCPServer
	Warnings    []string
}

// ConverMcpServersJsonConfigFileToYamlBlocks 把整个 mcpServers 文件转为 YAML 块列表。
// 函数名保留 TS 的 "Conver" 拼写以方便对照。
func ConverMcpServersJsonConfigFileToYamlBlocks(jsonFile McpServersJsonConfigFile) (McpServersConversionResult, error) {
	allWarnings := []string{}
	yamlConfigs := make([]MCPServer, 0, len(jsonFile.MCPServers))
	for name, config := range jsonFile.MCPServers {
		result, err := ConvertJsonMcpConfigToYamlMcpConfig(name, config)
		if err != nil {
			return McpServersConversionResult{}, err
		}
		allWarnings = append(allWarnings, result.Warnings...)
		yamlConfigs = append(yamlConfigs, result.YamlConfig)
	}
	return McpServersConversionResult{Warnings: allWarnings, YamlConfigs: yamlConfigs}, nil
}
