// 文件用途：插件声明的语言服务器与 CLI 之间的连接层：空闲超时、按扩展名/文件名
// 判断适用性、声明解析，以及 `/lsp` 展示用的状态快照。
// 来源：core/lsp/serverDeclarations.ts
package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DefaultIdleTimeoutMs 是服务器空闲回收的默认窗口。
const defaultIdleTimeoutMs = 5 * 60_000

// RunningServer 是已启动服务器的登记项。
type RunningServer struct {
	Name        string
	Client      LspClientHandle
	Declaration LspServerDeclaration
	LastUsedAt  int64
}

// ConfiguredIdleTimeoutMs 读取 TNT_LSP_IDLE_TIMEOUT_MS；非正数或非法值时用默认值。
func ConfiguredIdleTimeoutMs() int {
	raw := os.Getenv("TNT_LSP_IDLE_TIMEOUT_MS")
	if value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil && value > 0 {
		return int(value)
	}
	return defaultIdleTimeoutMs
}

// DeclarationSupportsFile 按扩展名或文件名判断声明是否服务该文件。
func DeclarationSupportsFile(declaration LspServerDeclaration, filePath string) bool {
	if len(declaration.ExtensionToLanguage) == 0 {
		return true
	}
	extension := strings.ToLower(filepath.Ext(filePath))
	base := strings.ToLower(filepath.Base(filePath))
	for key := range declaration.ExtensionToLanguage {
		normalized := strings.ToLower(key)
		if strings.HasPrefix(normalized, ".") {
			if normalized == extension {
				return true
			}
		} else if normalized == base || normalized == strings.TrimPrefix(extension, ".") {
			return true
		}
	}
	return false
}

// ResolvedDeclaration 是校验通过的声明（TS 侧同时携带 LspServerConfig，
// Go 侧由客户端直接从 Declaration 派生，避免两处字段重复）。
type ResolvedDeclaration struct {
	Declaration LspServerDeclaration
}

// ToResolvedDeclaration 校验插件清单里的 raw 声明；格式不对返回 nil。
func ToResolvedDeclaration(raw any) *ResolvedDeclaration {
	declaration := ParseLspServerDeclaration(raw)
	if declaration == nil {
		return nil
	}
	return &ResolvedDeclaration{Declaration: *declaration}
}

// LspServerStatus 是 `/lsp` 展示的一项服务器状态。
type LspServerStatus struct {
	Name        string   `json:"name"`
	Plugin      string   `json:"plugin"`
	Command     string   `json:"command"`
	Args        []string `json:"args"`
	RootMarkers []string `json:"rootMarkers"`
	Extensions  []string `json:"extensions"`
	// Applicable 表示工作区里存在该服务器的根标记（或它未声明根标记）。
	Applicable bool `json:"applicable"`
	// Installed 表示命令能从项目 bin 或 PATH 解析到。
	Installed bool `json:"installed"`
	Running   bool `json:"running"`
	// Reclaimed 表示曾为本工作区启动，并在空闲后被回收。
	Reclaimed   bool   `json:"reclaimed"`
	InstallHint string `json:"installHint,omitempty"`
}

// DescribeServerStatuses 汇报每个已声明服务器在本工作区会做什么，不启动任何进程。
func DescribeServerStatuses(rootPath string, running, reclaimed map[string]bool) []LspServerStatus {
	statuses := []LspServerStatus{}
	for _, server := range LoadDeclaredLspServers() {
		resolved := ToResolvedDeclaration(server.Config)
		if resolved == nil {
			continue
		}
		declaration := resolved.Declaration
		applicable := len(declaration.RootMarkers) == 0 || HasRootMarkers(rootPath, declaration.RootMarkers)
		extensions := make([]string, 0, len(declaration.ExtensionToLanguage))
		for key := range declaration.ExtensionToLanguage {
			extensions = append(extensions, key)
		}
		statuses = append(statuses, LspServerStatus{
			Name:        server.Name,
			Plugin:      server.Plugin,
			Command:     declaration.Command,
			Args:        declaration.Args,
			RootMarkers: declaration.RootMarkers,
			Extensions:  extensions,
			Applicable:  applicable,
			Installed:   ResolveLspCommand(declaration.Command, rootPath, os.Getenv("PATH"), "") != nil,
			Running:     running[server.Name],
			Reclaimed:   reclaimed[server.Name],
			InstallHint: declaration.InstallHint,
		})
	}
	return statuses
}

// getPluginsDirectory 返回插件树根目录：TNT_PLUGINS_DIR 优先，否则 ~/.tnt/plugins。
func getPluginsDirectory() string {
	override := os.Getenv("TNT_PLUGINS_DIR")
	if override != "" {
		if override == "~" || strings.HasPrefix(override, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				return filepath.Join(home, strings.TrimPrefix(override, "~"))
			}
		}
		return override
	}
	return filepath.Join(util.Env.ContinueHome(), "plugins")
}

// loadDeclaredLspServersFromCache 扫描 <plugins>/cache/<marketplace>/<plugin>/<version>
// 的 .claude-plugin/plugin.json，读出 lspServers；服务器名是 "<plugin>-<key>"。
// shortcut: 只做 LSP 需要的最小子集（不处理插件启用开关与 marketplace 校验）。
func loadDeclaredLspServersFromCache() []DeclaredLspServer {
	cacheRoot := filepath.Join(getPluginsDirectory(), "cache")
	marketplaces, err := os.ReadDir(cacheRoot)
	if err != nil {
		return nil
	}
	servers := []DeclaredLspServer{}
	seen := map[string]bool{}
	for _, marketplace := range marketplaces {
		if !marketplace.IsDir() {
			continue
		}
		marketplaceDir := filepath.Join(cacheRoot, marketplace.Name())
		pluginEntries, err := os.ReadDir(marketplaceDir)
		if err != nil {
			continue
		}
		for _, pluginEntry := range pluginEntries {
			if !pluginEntry.IsDir() {
				continue
			}
			pluginDir := filepath.Join(marketplaceDir, pluginEntry.Name())
			versions, err := os.ReadDir(pluginDir)
			if err != nil {
				continue
			}
			versionNames := []string{}
			for _, version := range versions {
				if version.IsDir() {
					versionNames = append(versionNames, version.Name())
				}
			}
			if len(versionNames) == 0 {
				continue
			}
			sort.Strings(versionNames)
			pluginRoot := filepath.Join(pluginDir, versionNames[len(versionNames)-1])
			manifest := readPluginManifest(filepath.Join(pluginRoot, ".claude-plugin", "plugin.json"))
			if manifest == nil {
				continue
			}
			pluginName, _ := manifest["name"].(string)
			if pluginName == "" {
				pluginName = pluginEntry.Name()
			}
			if seen[pluginName] {
				continue
			}
			seen[pluginName] = true
			for _, entry := range pluginLspEntries(manifest["lspServers"], pluginRoot) {
				keys := make([]string, 0, len(entry))
				for key := range entry {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				for _, key := range keys {
					config, ok := entry[key].(map[string]any)
					if !ok {
						continue
					}
					servers = append(servers, DeclaredLspServer{
						Name:   pluginName + "-" + key,
						Plugin: pluginName,
						Config: substitutePluginVariables(config, pluginRoot),
					})
				}
			}
		}
	}
	return servers
}

func readPluginManifest(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil
	}
	return manifest
}

// pluginLspEntries 展开 lspServers 字段：对象或数组，数组里的字符串是插件内 JSON 路径。
func pluginLspEntries(declared any, pluginRoot string) []map[string]any {
	if declared == nil {
		return nil
	}
	rawEntries := []any{}
	if slice, ok := declared.([]any); ok {
		rawEntries = slice
	} else {
		rawEntries = []any{declared}
	}
	entries := []map[string]any{}
	for _, raw := range rawEntries {
		var resolved map[string]any
		switch typed := raw.(type) {
		case string:
			resolved = readPluginManifest(filepath.Join(pluginRoot, typed))
		case map[string]any:
			resolved = typed
		}
		if resolved != nil {
			entries = append(entries, resolved)
		}
	}
	return entries
}

// substitutePluginVariables 递归替换字符串里的 ${CLAUDE_PLUGIN_ROOT} / ${TNT_PLUGIN_ROOT}。
func substitutePluginVariables(value any, pluginRoot string) any {
	switch typed := value.(type) {
	case string:
		replaced := strings.ReplaceAll(typed, "${CLAUDE_PLUGIN_ROOT}", pluginRoot)
		return strings.ReplaceAll(replaced, "${TNT_PLUGIN_ROOT}", pluginRoot)
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, entry := range typed {
			out[key] = substitutePluginVariables(entry, pluginRoot)
		}
		return out
	case []any:
		out := make([]any, 0, len(typed))
		for _, entry := range typed {
			out = append(out, substitutePluginVariables(entry, pluginRoot))
		}
		return out
	default:
		return value
	}
}
