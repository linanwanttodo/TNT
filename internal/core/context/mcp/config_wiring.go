// 把 MCP 配置加载与连接管理接入 config 包的传统 JSON 配置加载路径。
package mcp

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	yaml "github.com/linanwanttodo/TNT/internal/core/config/yaml"
	mcpjson "github.com/linanwanttodo/TNT/internal/core/context/mcp/json"
)

func transportToOptions(options core.TransportOptions) yaml.InternalMcpOptions {
	return yaml.InternalMcpOptions{
		ID:             options.ID,
		Name:           options.Name,
		FaviconURL:     options.FaviconURL,
		Timeout:        options.Timeout,
		SourceFile:     options.SourceFile,
		Type:           options.Type,
		Command:        options.Command,
		Args:           options.Args,
		Cwd:            options.Cwd,
		Env:            options.Env,
		URL:            options.URL,
		APIKey:         options.APIKey,
		RequestOptions: options.RequestOptions,
	}
}

func optionsToTransport(options yaml.InternalMcpOptions) core.TransportOptions {
	return core.TransportOptions{
		ID:             options.ID,
		Name:           options.Name,
		FaviconURL:     options.FaviconURL,
		Timeout:        options.Timeout,
		SourceFile:     options.SourceFile,
		Type:           options.Type,
		Command:        options.Command,
		Args:           options.Args,
		Cwd:            options.Cwd,
		Env:            options.Env,
		URL:            options.URL,
		APIKey:         options.APIKey,
		RequestOptions: options.RequestOptions,
	}
}

func init() {
	config.SetLoadJsonMcpConfigsHook(func(ctx context.Context, ide core.IDE, silent bool, requestOptions *core.RequestOptions) ([]config.ConfigValidationError, []core.TransportOptions) {
		_ = silent
		servers, errs, err := mcpjson.LoadJsonMcpConfigs(ctx, ide, true, requestOptions)
		if err != nil {
			return errs, nil
		}
		out := make([]core.TransportOptions, 0, len(servers))
		for _, server := range servers {
			out = append(out, optionsToTransport(server))
		}
		return errs, out
	})
	config.SetMCPManagerSetConnectionsHook(func(options []core.TransportOptions, waitForConnections bool) {
		_ = waitForConnections
		servers := make([]yaml.InternalMcpOptions, 0, len(options))
		for _, option := range options {
			servers = append(servers, transportToOptions(option))
		}
		MCPManagerSingletonInstance().SetConnections(servers, false, nil)
	})
}
