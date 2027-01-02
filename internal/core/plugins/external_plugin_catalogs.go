// 读取本地 ~/.claude 插件缓存（官方市场、社区目录）生成插件目录列表；
// 不抓取网络，浏览器与 TUI 在离线时也能看到同一份目录。
//
// 来源：core/plugins/externalPluginCatalogs.ts
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	claudeOfficialMarketplace  = "claude-plugins-official"
	claudeDirectoryMarketplace = "claude-plugin-directory"
)

func readJSONTolerant(file string) any {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	return parsed
}

func claudePluginsRoot(override string) string {
	if override != "" {
		return override
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return filepath.Join(home, ".claude", "plugins")
}

func officialPluginSources(root string) []ExternalPluginSource {
	known := asMapRecord(readJSONTolerant(filepath.Join(root, "known_marketplaces.json")))
	cached := asMapRecord(readJSONTolerant(filepath.Join(root, "plugin-catalog-cache.json")))
	var catalog map[string]any
	if cached != nil {
		catalog = asMapRecord(cached["catalog"])
	}
	var pluginsValue any
	if catalog != nil {
		pluginsValue = catalog["plugins"]
	}
	rawEntries := make([]*MarketplacePluginEntry, 0)
	if pluginsMap := asMapRecord(pluginsValue); pluginsMap != nil {
		names := make([]string, 0, len(pluginsMap))
		for name := range pluginsMap {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			rawEntries = append(rawEntries, EntryFromCatalogPlugin(pluginsMap[name], name))
		}
	} else if pluginsList, ok := pluginsValue.([]any); ok {
		for _, raw := range pluginsList {
			rawEntries = append(rawEntries, EntryFromCatalogPlugin(raw, ""))
		}
	}
	entries := UniqueEntries(rawEntries)
	sources := make([]ExternalPluginSource, 0)
	if len(entries) > 0 {
		sources = append(sources, ExternalPluginSource{
			Name:          claudeOfficialMarketplace,
			Description:   i18n.T("plugin.externalOfficial", nil),
			Entries:       entries,
			PublisherType: "official",
		})
	}
	if known != nil {
		names := make([]string, 0, len(known))
		for name := range known {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if name == claudeOfficialMarketplace {
				continue
			}
			value := asMapRecord(known[name])
			location := ""
			if value != nil {
				location, _ = value["installLocation"].(string)
			}
			if location == "" {
				continue
			}
			manifestPath := filepath.Join(location, ".claude-plugin", "marketplace.json")
			manifest := asMapRecord(readJSONTolerant(manifestPath))
			listing := make([]*MarketplacePluginEntry, 0)
			if manifest != nil {
				if listed, ok := manifest["plugins"].([]any); ok {
					for _, raw := range listed {
						listing = append(listing, EntryFromCatalogPlugin(raw, ""))
					}
				}
			}
			extra := UniqueEntries(listing)
			if len(extra) > 0 {
				sources = append(sources, ExternalPluginSource{
					Name:          "claude-" + name,
					Description:   i18n.T("plugin.externalMarketplace", map[string]any{"name": name}),
					Entries:       extra,
					PublisherType: "community",
				})
			}
		}
	}
	return sources
}

func directoryPluginSource(root string) *ExternalPluginSource {
	cached := asMapRecord(readJSONTolerant(filepath.Join(root, "plugin-directory-cache-v2.json")))
	listing := make([]*MarketplacePluginEntry, 0)
	if cached != nil {
		if listings, ok := cached["listings"].([]any); ok {
			for _, raw := range listings {
				listing = append(listing, EntryFromDirectoryListing(raw))
			}
		}
	}
	entries := UniqueEntries(listing)
	if len(entries) == 0 {
		return nil
	}
	return &ExternalPluginSource{
		Name:          claudeDirectoryMarketplace,
		Description:   i18n.T("plugin.externalDirectory", nil),
		Entries:       entries,
		PublisherType: "community",
	}
}

// ReadExternalCatalogs 读取本地插件缓存里的目录，按名称合并。
// 显式传入 claudeDir 时总是读取（单测使用）；否则在设置了全局目录覆盖时直接返回空，
// 避免测试夹具与操作者真实的 ~/.claude 缓存混在一起。
func ReadExternalCatalogs(claudeDir string) []Catalog {
	if claudeDir == "" && util.GlobalDirOverride() != "" {
		return []Catalog{}
	}
	root := claudePluginsRoot(claudeDir)
	sources := officialPluginSources(root)
	if directory := directoryPluginSource(root); directory != nil {
		sources = append(sources, *directory)
	}
	catalogs := make([]Catalog, 0, len(sources))
	for _, source := range sources {
		if catalog := ExternalSourceToCatalog(source); catalog != nil {
			catalogs = append(catalogs, *catalog)
		}
	}
	return catalogs
}
