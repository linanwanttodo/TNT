// 从 ~/.tnt/mcpServers 与工作区 .tnt/mcpServers 的 JSON 文件加载 MCP 配置：
// 支持 ~/.claude 风格文件（mcpServers 映射）与单 server JSON，去重后转为内部连接选项。
//
// 来源：core/context/mcp/json/loadJsonMcpConfigs.ts
package json

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	yaml "github.com/linanwanttodo/TNT/internal/core/config/yaml"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"
	schemamcp "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/mcp"
)

// LoadJsonMcpConfigs 加载 JSON 形式的 MCP 配置。返回连接选项与校验错误（非致命）。
func LoadJsonMcpConfigs(
	ctx context.Context,
	ide core.IDE,
	includeGlobal bool,
	globalRequestOptions *core.RequestOptions,
) ([]yaml.InternalMcpOptions, []coreconfig.ConfigValidationError, error) {
	errs := []coreconfig.ConfigValidationError{}

	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, errs, nil
	}
	mcpDirs := make([]string, 0, len(workspaceDirs)+1)
	for _, dir := range workspaceDirs {
		mcpDirs = append(mcpDirs, util.JoinPathsToURI(dir, ".tnt", "mcpServers"))
	}
	if includeGlobal {
		mcpDirs = append(mcpDirs, util.LocalPathToUri(util.GetGlobalFolderWithName("mcpServers")))
	}

	files := []jsonFile{}
	for _, dir := range mcpDirs {
		exists, err := ide.FileExists(ctx, dir)
		if err != nil || !exists {
			continue
		}
		uris, err := walkJSONFiles(dir)
		if err != nil {
			errs = append(errs, coreconfig.ConfigValidationError{
				Fatal:   false,
				Message: "Failed to check for MCP JSON files in " + dir + ": " + err.Error(),
			})
			continue
		}
		for _, uri := range uris {
			if !strings.HasSuffix(uri, ".json") {
				continue
			}
			content, err := ide.ReadFile(ctx, uri)
			if err != nil {
				errs = append(errs, coreconfig.ConfigValidationError{
					Fatal:   false,
					Message: "Failed to read MCP server JSON file at " + uri + ": " + err.Error(),
				})
				continue
			}
			files = append(files, jsonFile{uri: uri, content: content})
		}
	}

	type validConfig struct {
		name    string
		mcpJSON schemamcp.McpJsonConfig
		uri     string
	}
	valid := []validConfig{}

	for _, file := range files {
		stripped := stripJSONComments(file.content)
		var decoded map[string]any
		if err := json.Unmarshal([]byte(stripped), &decoded); err != nil {
			errs = append(errs, coreconfig.ConfigValidationError{
				Fatal:   false,
				Message: "Error parsing MCP JSON file at " + file.uri + ": " + err.Error(),
			})
			continue
		}
		if codeConfig, err := schemamcp.ParseClaudeCodeLikeConfigFile(decoded); err == nil {
			for name, mcpJSON := range codeConfig.MCPServers {
				valid = append(valid, validConfig{name: name, mcpJSON: mcpJSON, uri: file.uri})
			}
			for _, project := range codeConfig.Projects {
				for name, mcpJSON := range project.MCPServers {
					valid = append(valid, validConfig{name: name, mcpJSON: mcpJSON, uri: file.uri})
				}
			}
			continue
		}
		if desktopConfig, err := schemamcp.ParseClaudeDesktopLikeConfigFile(decoded); err == nil {
			for name, mcpJSON := range desktopConfig.MCPServers {
				valid = append(valid, validConfig{name: name, mcpJSON: mcpJSON, uri: file.uri})
			}
			continue
		}
		if single, err := schemamcp.ParseMcpJsonConfig(decoded); err == nil {
			base := util.GetURIPathBasename(file.uri)
			name := strings.TrimSuffix(base, ".json")
			valid = append(valid, validConfig{name: name, mcpJSON: single, uri: file.uri})
			continue
		}
		errs = append(errs, coreconfig.ConfigValidationError{
			Fatal:   false,
			Message: "MCP JSON file at " + file.uri + " doesn't match a supported MCP JSON configuration format",
		})
	}

	deduplicated := util.DeduplicateArray(valid, func(a, b validConfig) bool {
		return a.name == b.name
	})

	servers := make([]yaml.InternalMcpOptions, 0, len(deduplicated))
	for _, item := range deduplicated {
		converted, err := schemamcp.ConvertJsonMcpConfigToYamlMcpConfig(item.name, item.mcpJSON)
		if err != nil {
			errs = append(errs, coreconfig.ConfigValidationError{
				Fatal:   false,
				Message: "MCP JSON file at " + item.uri + ": " + err.Error(),
			})
			continue
		}
		for _, warning := range converted.Warnings {
			errs = append(errs, coreconfig.ConfigValidationError{
				Fatal:   false,
				Message: warning,
			})
		}
		yamlServer := toYamlMCPServer(converted.YamlConfig, item.uri)
		servers = append(servers, yaml.ConvertYamlMcpConfigToInternalMcpOptions(yamlServer, globalRequestOptions))
	}
	return servers, errs, nil
}

type jsonFile struct {
	uri     string
	content string
}

func toYamlMCPServer(source schemamcp.MCPServer, uri string) yaml.MCPServer {
	server := yaml.MCPServer{
		Name:       source.Name,
		SourceFile: uri,
	}
	if source.Type != nil {
		server.Type = *source.Type
	}
	if source.Command != nil {
		server.Command = *source.Command
	}
	server.Args = source.Args
	if source.Cwd != nil {
		server.Cwd = *source.Cwd
	}
	server.Env = source.Env
	if source.URL != nil {
		server.URL = *source.URL
	}
	if source.APIKey != nil {
		server.APIKey = *source.APIKey
	}
	if source.FaviconURL != nil {
		server.FaviconURL = *source.FaviconURL
	}
	if source.ConnectionTimeout != nil {
		server.ConnectionTimeout = int(*source.ConnectionTimeout)
	}
	if source.RequestOptions != nil {
		server.RequestOptions = convertRequestOptions(source.RequestOptions)
	}
	return server
}

func convertRequestOptions(options *data.RequestOptions) *core.RequestOptions {
	if options == nil {
		return nil
	}
	converted := &core.RequestOptions{
		Headers:             options.Headers,
		Proxy:               "",
		ExtraBodyProperties: options.ExtraBodyProperties,
		NoProxy:             options.NoProxy,
	}
	if options.Timeout != nil {
		converted.Timeout = int(*options.Timeout)
	}
	if options.VerifySsl != nil {
		v := *options.VerifySsl
		converted.VerifySSL = &v
	}
	if options.Proxy != nil {
		converted.Proxy = *options.Proxy
	}
	if options.CABundlePath != nil {
		converted.CABundlePath = options.CABundlePath
	}
	if options.ClientCertificate != nil {
		converted.ClientCertificate = &core.ClientCertificateOptions{
			Cert: options.ClientCertificate.Cert,
			Key:  options.ClientCertificate.Key,
		}
	}
	return converted
}

// ---------------------------------------------------------------
// JSONC 解析与目录遍历（替代 comment-json 与 ignore/walkDir）
// ---------------------------------------------------------------

var trailingCommaRe = regexp.MustCompile(`,(\s*[}\]])`)

// stripJSONComments 去掉 // 与 /* */ 注释以及尾随逗号（字符串内内容不动）。
func stripJSONComments(input string) string {
	var builder strings.Builder
	builder.Grow(len(input))
	inString := false
	escaped := false
	for i := 0; i < len(input); i++ {
		ch := input[i]
		if inString {
			builder.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			builder.WriteByte(ch)
			continue
		}
		if ch == '/' && i+1 < len(input) {
			next := input[i+1]
			if next == '/' {
				for i < len(input) && input[i] != '\n' {
					i++
				}
				if i < len(input) {
					builder.WriteByte('\n')
				}
				continue
			}
			if next == '*' {
				i += 2
				for i+1 < len(input) && !(input[i] == '*' && input[i+1] == '/') {
					i++
				}
				i++
				continue
			}
		}
		builder.WriteByte(ch)
	}
	return trailingCommaRe.ReplaceAllString(builder.String(), "$1")
}

// shortcut: 非本地 URI（远程工作区）暂不遍历，只处理本地文件系统目录。
func walkJSONFiles(dirURI string) ([]string, error) {
	root := util.LocalPathOrUriToPath(dirURI)
	if root == "" {
		return nil, errors.New("unsupported remote URI")
	}
	var out []string
	walkErrs := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if isIgnoredDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if isIgnoredFile(name) {
			return nil
		}
		if strings.HasSuffix(name, ".json") {
			out = append(out, util.LocalPathToUri(path))
		}
		return nil
	})
	return out, walkErrs
}

func isIgnoredDir(name string) bool {
	switch name {
	case ".git", ".svn", "node_modules", "dist", "build", "Build", "target", "out", "bin",
		".pytest_cache", ".vscode-test", "__pycache__", "site-packages", ".gradle", ".mvn",
		".cache", "gems", "vendor", ".venv", "venv", ".vscode", ".idea", ".vs",
		".env", "env", ".aws", ".gcp", ".azure", ".kube", ".docker", "secrets", ".secrets",
		"private", ".private", "certs", "certificates", "keys", ".ssh", ".gnupg", ".gpg",
		".tnt", ".tmp":
		return true
	}
	return false
}

func isIgnoredFile(name string) bool {
	// config.json / settings.json 是 MCP 配置的合法文件名，不受默认忽略影响。
	if name == "config.json" || name == "settings.json" {
		return false
	}
	if name == "go.sum" || strings.HasSuffix(name, "-lock.json") || strings.HasSuffix(name, ".lock") ||
		strings.HasSuffix(name, ".log") || strings.HasSuffix(name, ".bak") || strings.HasSuffix(name, ".backup") {
		return true
	}
	switch filepath.Ext(name) {
	case ".png", ".jpg", ".jpeg", ".gif", ".mp4", ".svg", ".ico", ".pdf", ".zip", ".gz",
		".tar", ".tgz", ".rar", ".7z", ".exe", ".dll", ".so", ".dylib", ".jar", ".onnx",
		".parquet", ".wav", ".webp", ".wasm", ".csv", ".bin", ".db", ".sqlite", ".sqlite3",
		".key", ".pem", ".crt", ".cer", ".p12", ".pfx", ".ppk", ".gpg", ".plist":
		return true
	}
	return false
}
