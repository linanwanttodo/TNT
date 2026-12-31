// 插件加载器：发现已安装插件、按启用状态过滤、汇总 hooks/命令/agents/skills/
// MCP/输出风格/LSP 贡献；结果按插件目录树指纹做记忆化，并含保留市场名校验。
//
// 来源：core/plugins/loader.ts
package plugins

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// PluginLoadResult 是加载全部插件后的聚合结果。
type PluginLoadResult struct {
	Plugins               []LoadedPlugin      `json:"plugins"`
	Hooks                 PluginHooks         `json:"hooks"`
	Commands              []PluginCommands    `json:"commands"`
	Agents                []PluginAgents      `json:"agents"`
	Skills                []PluginSkills      `json:"skills"`
	MCPServers            map[string]any      `json:"mcpServers"`
	OutputStyles          []PluginOutputStyle `json:"outputStyles"`
	LSPServers            []PluginLspServer   `json:"lspServers"`
	Providers             []PluginProvider    `json:"providers"`
	DisabledPlugins       []string            `json:"disabledPlugins"`
	UnknownEnabledPlugins []string            `json:"unknownEnabledPlugins"`
}

// reservedMarketplaceNames 是保留的市场名：第三方市场不能注册这些名字，
// 防止插件作者冒充官方目录。
var reservedMarketplaceNames = map[string]struct{}{
	"claude-code-marketplace": {},
	"claude-code-plugins":     {},
	"claude-plugins-official": {},
	"anthropic-marketplace":   {},
	"anthropic-plugins":       {},
	"agent-skills":            {},
	"life-sciences":           {},
	"knowledge-work-plugins":  {},
}

var (
	reservedNamePattern   = regexp.MustCompile(`(?i)(?:official[^a-z0-9]*(anthropic|claude)|(?:anthropic|claude)[^a-z0-9]*official|^(?:anthropic|claude)[^a-z0-9]*(marketplace|plugins|official))`)
	nonASCIIPrintableName = regexp.MustCompile(`[^ -~]`)
)

// IsReservedMarketplaceName 报告 name 是否是仅官方来源可用的保留市场名。
func IsReservedMarketplaceName(name string) bool {
	_, ok := reservedMarketplaceNames[strings.ToLower(name)]
	return ok
}

// IsBlockedMarketplaceName 报告 name 是否冒充官方目录或含非 ASCII 同形字。
func IsBlockedMarketplaceName(name string) bool {
	if IsReservedMarketplaceName(name) {
		return false
	}
	if nonASCIIPrintableName.MatchString(name) {
		return true
	}
	return reservedNamePattern.MatchString(name)
}

type pluginCacheEntry struct {
	fingerprint string
	result      PluginLoadResult
}

var (
	pluginCacheMu sync.Mutex
	pluginCache   *pluginCacheEntry
)

func addFileStat(hash hash.Hash, label, filePath string) {
	info, err := os.Stat(filePath)
	if err != nil {
		fmt.Fprintf(hash, "%s:missing\n", label)
		return
	}
	fmt.Fprintf(hash, "%s:%d:%d\n", label, info.ModTime().UnixNano(), info.Size())
}

func walkPluginTree(hash hash.Hash, dir, prefix string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		fmt.Fprintf(hash, "%s:unreadable\n", prefix)
		return
	}
	for _, entry := range entries {
		relative := entry.Name()
		if prefix != "" {
			relative = prefix + "/" + entry.Name()
		}
		full := filepath.Join(dir, entry.Name())
		mode := entry.Type()
		if mode&fs.ModeSymlink != 0 {
			target, err := os.Readlink(full)
			if err != nil {
				fmt.Fprintf(hash, "%s:link:missing\n", relative)
				continue
			}
			// 仅记录链接文本无法发现被链接文件就地修改，必须再看目标自身的 stat。
			fmt.Fprintf(hash, "%s:link:%s\n", relative, target)
			addFileStat(hash, relative+":target", full)
			continue
		}
		if entry.IsDir() {
			fmt.Fprintf(hash, "%s:dir\n", relative)
			walkPluginTree(hash, full, relative)
			continue
		}
		addFileStat(hash, relative, full)
	}
}

func fingerprintSearchRoots(roots []string) string {
	hash := sha1.New()
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil {
			fmt.Fprintf(hash, "root:%s:missing\n", root)
			continue
		}
		fmt.Fprintf(hash, "root:%s:%d:%d\n", root, info.ModTime().UnixNano(), info.Size())
		if info.IsDir() {
			walkPluginTree(hash, root, "")
		}
	}
	// 启用状态来自用户设置文件，编辑该列表必须让记忆化结果失效，即使没有插件文件变化。
	addFileStat(hash, "settings", settings.GetUserSettingsPath(""))
	return hex.EncodeToString(hash.Sum(nil))
}

// LoadAllPlugins 加载所有已安装插件并投影到 TNT 已有子系统。
// 失败被隔离：坏插件被跳过并记日志，而不是拖垮启动。
// 调用点位于每轮关键路径上，因此结果按插件目录树指纹记忆化；安装/卸载会改变指纹，
// 其余就地修改插件文件的情况用 InvalidatePluginCache 处理。
func LoadAllPlugins() PluginLoadResult {
	roots := GetPluginSearchRoots()
	fingerprint := fingerprintSearchRoots(roots)
	pluginCacheMu.Lock()
	if pluginCache != nil && pluginCache.fingerprint == fingerprint {
		result := pluginCache.result
		pluginCacheMu.Unlock()
		return applyPluginTransforms(result)
	}
	pluginCacheMu.Unlock()

	installed := DiscoverInstalledPlugins(roots)
	// 安装不是启用：设置列表决定其中哪些可以加载。
	enablement := ApplyPluginEnablement(installed)
	plugins := enablement.Plugins
	// 为同步读取设置的调用方缓存插件层：插件提供最低优先级的默认值。
	contributors := make([]SettingsContributor, 0, len(plugins))
	for _, plugin := range plugins {
		manifest := map[string]any{}
		if plugin.Manifest.Settings != nil {
			manifest["settings"] = plugin.Manifest.Settings
		}
		contributors = append(contributors, SettingsContributor{Name: plugin.Name, Manifest: manifest})
	}
	SetPluginSettingsBase(MergePluginSettings(contributors))

	result := PluginLoadResult{
		Plugins:               plugins,
		Hooks:                 LoadPluginHooks(plugins),
		Commands:              LoadPluginCommands(plugins),
		Agents:                LoadPluginAgents(plugins),
		Skills:                LoadPluginSkills(plugins),
		MCPServers:            LoadPluginMcpServers(plugins),
		OutputStyles:          LoadPluginOutputStyles(plugins),
		LSPServers:            LoadPluginLspServers(plugins),
		DisabledPlugins:       enablement.DisabledPlugins,
		UnknownEnabledPlugins: enablement.UnknownEnabledPlugins,
	}
	pluginCacheMu.Lock()
	pluginCache = &pluginCacheEntry{fingerprint: fingerprint, result: result}
	pluginCacheMu.Unlock()
	return applyPluginTransforms(result)
}

// applyPluginTransforms 让插件 transform 模块与本次加载结果对齐，并把命令、agent、
// provider 三个域交给已注册的 transform；工具域由工具注册表的 transform 管道应用。
func applyPluginTransforms(result PluginLoadResult) PluginLoadResult {
	reconcileTransformModules(result.Plugins)
	ctx := TransformContext{}
	result.Commands = ApplyPluginCommandTransforms(result.Commands, ctx)
	result.Agents = ApplyPluginAgentTransforms(result.Agents, ctx)
	result.Providers = ApplyPluginProviderTransforms(result.Providers, ctx)
	return result
}

// InvalidatePluginCache 丢弃记忆化的插件加载结果，供就地修改了插件文件的调用方使用。
func InvalidatePluginCache() {
	pluginCacheMu.Lock()
	pluginCache = nil
	pluginCacheMu.Unlock()
}

// init 把缓存失效回调注册给同包 16.2 的安装器，安装/卸载后立刻重载插件列表；
// 同时把插件层 hooks 接到 core/hooks 的配置合并里（hooks 不能反向 import plugins）。
func init() {
	SetPluginCacheInvalidatorHook(InvalidatePluginCache)
	hooks.SetPluginHooksLoader(func() (hooks.PluginHooks, error) {
		pluginHooks := LoadAllPlugins().Hooks
		return hooks.PluginHooks{Disabled: pluginHooks.Disabled, Config: pluginHooks.Config}, nil
	})
}
