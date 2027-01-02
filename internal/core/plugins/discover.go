// 首次发现时的默认市场注册与目录读取/关键词搜索：
// 合并已注册市场、外部插件缓存和 TNT 内置目录，供 /plugins 搜索与商店使用。
//
// 来源：core/plugins/discover.ts
package plugins

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DefaultMarketplace 是首次发现时注册的市场种子。
type DefaultMarketplace struct {
	Name   string
	Source MarketplaceSource
}

// DefaultMarketplaces 是首次发现时注册的市场列表（官方仓库；两者都不是硬依赖）。
var DefaultMarketplaces = []DefaultMarketplace{
	{
		Name: "claude-plugins-official",
		Source: MarketplaceSource{
			Source: "github",
			Repo:   "anthropics/claude-plugins-official",
		},
	},
}

// EnsureDefaultResult 是默认市场注册结果。
type EnsureDefaultResult struct {
	Registered bool
	// Message 说明发生了什么：已添加、已存在或失败，用于状态行。
	Message string
}

// EnsureDefaultMarketplace 在没有已知市场时注册官方目录。网络失败只报告不抛出：
// 离线的 /plugins 仍然要能列出已安装插件。
func EnsureDefaultMarketplace() (EnsureDefaultResult, error) {
	known, err := LoadKnownMarketplaces()
	if err != nil {
		return EnsureDefaultResult{}, err
	}
	// 播种是首次运行的事；读者注册过市场后就已接管列表，不应每次打开面板都联网。
	if len(known) > 0 {
		return EnsureDefaultResult{Registered: false, Message: ""}, nil
	}
	added := make([]string, 0)
	failures := make([]string, 0)
	for _, entry := range DefaultMarketplaces {
		result, err := AddMarketplace(entry.Name, entry.Source, CreateDefaultDeps(), "")
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %s", entry.Name, err.Error()))
			continue
		}
		added = append(added, fmt.Sprintf("%s (%d plugins)", entry.Name, len(result.Manifest.Plugins)))
	}
	parts := make([]string, 0)
	if len(added) > 0 {
		parts = append(parts, i18n.T("plugin.discover.added", map[string]any{"names": strings.Join(added, ", ")}))
	}
	if len(failures) > 0 {
		parts = append(parts, i18n.T("plugin.discover.couldNotAdd", map[string]any{"names": strings.Join(failures, "; ")}))
	}
	return EnsureDefaultResult{Registered: len(added) > 0, Message: strings.Join(parts, " ")}, nil
}

// CatalogEntry 是一个目录：市场名加它的插件列表。
type CatalogEntry struct {
	Marketplace string                   `json:"marketplace"`
	Plugins     []MarketplacePluginEntry `json:"plugins"`
}

// LoadMarketplaceCatalogs 读取每个已注册市场在其记录位置的清单，
// 加上外部插件缓存，再加 TNT 内置目录，让 /plugins search 与商店永不打架。
func LoadMarketplaceCatalogs() ([]CatalogEntry, error) {
	known, err := LoadKnownMarketplaces()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(known))
	for name := range known {
		names = append(names, name)
	}
	sort.Strings(names)
	catalogs := make([]CatalogEntry, 0)
	for _, name := range names {
		raw, err := os.ReadFile(known[name].InstallLocation)
		if err != nil {
			continue
		}
		parsed, err := util.ParseJSONWithLimits[any](string(raw), util.JsonParseLimits{})
		if err != nil {
			continue
		}
		manifest, err := ParseMarketplaceManifest(parsed, "")
		if err != nil {
			continue
		}
		catalogs = append(catalogs, CatalogEntry{Marketplace: name, Plugins: manifest.Plugins})
	}

	// 外部插件缓存（~/.claude/plugins）与 VS Code webview 的插件页读的是同一份来源。
	for _, external := range ReadExternalCatalogs("") {
		if external.Manifest == nil {
			continue
		}
		exists := false
		for _, entry := range catalogs {
			if entry.Marketplace == external.Name {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		catalogs = append(catalogs, CatalogEntry{Marketplace: external.Name, Plugins: external.Manifest.Plugins})
	}

	hasBuiltin := false
	for _, entry := range catalogs {
		if entry.Marketplace == BuiltinMarketplaceName {
			hasBuiltin = true
			break
		}
	}
	if !hasBuiltin {
		catalogs = append(catalogs, GetBuiltinMarketplaceCatalog())
	}
	return catalogs, nil
}

// entryText 是插件条目可被关键词匹配的文本（合并后小写）。
func entryText(entry MarketplacePluginEntry) string {
	parts := []string{
		entry.Name,
		entry.Description,
		entry.Category,
		strings.Join(entry.Tags, " "),
	}
	return strings.ToLower(strings.Join(parts, " "))
}

// CatalogSearchResult 是一条搜索命中：所属目录加命中的插件。
type CatalogSearchResult struct {
	CatalogEntry
	Plugin MarketplacePluginEntry `json:"plugin"`
}

// SearchCatalogPlugins 是纯关键词过滤，让界面与文本命令对结果达成一致。
func SearchCatalogPlugins(catalogs []CatalogEntry, keyword string) []CatalogSearchResult {
	query := strings.ToLower(strings.TrimSpace(keyword))
	matches := make([]CatalogSearchResult, 0)
	for _, catalog := range catalogs {
		for _, plugin := range catalog.Plugins {
			if query == "" || strings.Contains(entryText(plugin), query) {
				matches = append(matches, CatalogSearchResult{CatalogEntry: catalog, Plugin: plugin})
			}
		}
	}
	return matches
}
