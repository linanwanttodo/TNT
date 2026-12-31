// 已安装插件声明的 MCP 服务器：名称已按插件名命名空间隔离，避免两个插件冲突。
//
// 来源：core/services/mcpPluginServers.ts
package services

import (
	"fmt"
	"os"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PluginMCPServersLoader 由插件加载器注册，返回 plugin id 命名空间下的服务器配置。
// shortcut: core/plugins/loader.ts（16.1）落盘后注册真实加载器；未注册时返回空表。
var PluginMCPServersLoader func() (map[string]map[string]any, error)

// init 把插件加载器接到 MCP 服务器来源上。
func init() {
	PluginMCPServersLoader = func() (map[string]map[string]any, error) {
		result := plugins.LoadAllPlugins()
		servers := map[string]map[string]any{}
		for name, config := range result.MCPServers {
			if m, ok := config.(map[string]any); ok {
				servers[name] = m
			}
		}
		return servers, nil
	}
}

// GetPluginMcpServers 返回插件声明的 MCP 服务器。
func GetPluginMcpServers() []MCPServerConfig {
	servers := []MCPServerConfig{}
	if PluginMCPServersLoader == nil {
		return servers
	}
	loaded, err := PluginMCPServersLoader()
	if err != nil {
		util.GetLogger().Warn("Failed to load plugin MCP servers:", map[string]any{"error": err.Error()})
		return servers
	}
	for name, config := range loaded {
		server := mcpServerConfigFromMap(config)
		server.Name = name
		servers = append(servers, server)
	}
	return servers
}

func mcpServerConfigFromMap(config map[string]any) MCPServerConfig {
	server := MCPServerConfig{Name: stringField(config, "name")}
	server.Command = stringField(config, "command")
	server.Cwd = stringField(config, "cwd")
	server.URL = stringField(config, "url")
	server.Type = stringField(config, "type")
	server.APIKey = stringField(config, "apiKey")
	server.SourceSlug = stringField(config, "sourceSlug")
	server.Concurrency = stringField(config, "concurrency")
	if rawArgs, ok := config["args"].([]any); ok {
		for _, item := range rawArgs {
			if text, ok := item.(string); ok {
				server.Args = append(server.Args, text)
			}
		}
	}
	if rawArgs, ok := config["args"].([]string); ok {
		server.Args = append([]string(nil), rawArgs...)
	}
	if rawEnv, ok := config["env"].(map[string]any); ok {
		server.Env = map[string]string{}
		for key, value := range rawEnv {
			if text, ok := value.(string); ok {
				server.Env[key] = text
			}
		}
	}
	if rawEnv, ok := config["env"].(map[string]string); ok {
		server.Env = map[string]string{}
		for key, value := range rawEnv {
			server.Env[key] = value
		}
	}
	if options, ok := config["requestOptions"].(map[string]any); ok {
		requestOptions := &MCPRequestOptions{}
		if verify, ok := options["verifySsl"].(bool); ok {
			requestOptions.VerifySsl = &verify
		}
		if headers, ok := options["headers"].(map[string]any); ok {
			requestOptions.Headers = map[string]string{}
			for key, value := range headers {
				if text, ok := value.(string); ok {
					requestOptions.Headers[key] = text
				}
			}
		}
		server.RequestOptions = requestOptions
	}
	return server
}

func stringField(config map[string]any, key string) string {
	if value, ok := config[key].(string); ok {
		return value
	}
	return ""
}

var warnedLegacyMcpConfig bool
var warnedLegacyMu sync.Mutex

// WarnLegacyMcpConfigOnce 仅提示一次遗留配置警告，而不是每次连接都提示。
func WarnLegacyMcpConfigOnce() {
	warnedLegacyMu.Lock()
	if warnedLegacyMcpConfig {
		warnedLegacyMu.Unlock()
		return
	}
	warnedLegacyMcpConfig = true
	warnedLegacyMu.Unlock()
	fmt.Fprintln(os.Stderr, i18n.T("mcp.legacyConfigServers", nil))
}
