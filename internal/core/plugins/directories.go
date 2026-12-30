// 插件存储目录布局：镜像 Claude Code 的 ~/.claude/plugins 结构，
// 使已有的 ~/.claude/plugins 目录树可以不改路径直接迁移进 TNT。
//
// 来源：core/plugins/directories.ts
package plugins

import (
	"os"
	"path/filepath"
	"regexp"
)

var pluginIDUnsafePattern = regexp.MustCompile(`[^a-zA-Z0-9\-_]`)

// GetPluginsDirectory / ExpandTilde 由同包 16.2 线程的 plugin_install_source.go 定义，
// 这里直接复用（行为一致：TNT_PLUGINS_DIR 覆盖 + "~" 展开）。

// GetKnownMarketplacesPath 返回已知市场注册表文件路径。
func GetKnownMarketplacesPath() string {
	return filepath.Join(GetPluginsDirectory(), "known_marketplaces.json")
}

// GetInstalledPluginsPath 返回已安装插件注册表文件路径。
func GetInstalledPluginsPath() string {
	return filepath.Join(GetPluginsDirectory(), "installed_plugins.json")
}

// GetMarketplacesDirectory 返回市场检出目录。
func GetMarketplacesDirectory() string {
	return filepath.Join(GetPluginsDirectory(), "marketplaces")
}

func sanitizePluginID(pluginID string) string {
	return pluginIDUnsafePattern.ReplaceAllString(pluginID, "-")
}

// GetPluginDataDir 返回单个插件的数据目录，并确保目录存在。
func GetPluginDataDir(pluginID string) string {
	dir := filepath.Join(GetPluginsDirectory(), "data", sanitizePluginID(pluginID))
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// GetPluginSearchRoots 返回所有可能存放已安装插件的目录：TNT 自己的目录在前，
// Claude Code 的缓存目录作为迁移来源在后（可用 TNT_CLAUDE_PLUGINS_DIR 指到别处）。
func GetPluginSearchRoots() []string {
	roots := []string{GetPluginCacheDirectory()}
	claudePlugins := ""
	if value, ok := os.LookupEnv("TNT_CLAUDE_PLUGINS_DIR"); ok {
		claudePlugins = value
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			home = ""
		}
		claudePlugins = filepath.Join(home, ".claude", "plugins", "cache")
	}
	if _, err := os.Stat(claudePlugins); err == nil {
		roots = append(roots, claudePlugins)
	}
	return roots
}
