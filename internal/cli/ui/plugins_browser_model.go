// 插件浏览器的数据模型：行数据、状态与目录读取。
//
// 本文件只做纯数据整形与磁盘读取；渲染在视图组件里。
// 类型名与 18.2 子批次（PluginDetailsView）共用：PluginInstalledEntry、
// PluginDetailTarget、PluginBrowserStatus。
//
// 来源：extensions/cli/src/ui/pluginsBrowserModel.ts
package ui

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coremcp "github.com/linanwanttodo/TNT/internal/core/mcp"
	coreplugins "github.com/linanwanttodo/TNT/internal/core/plugins"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// StatusKind 是插件详情页的状态类型。
type StatusKind string

const (
	StatusEnabled      StatusKind = "enabled"
	StatusDisabled     StatusKind = "disabled"
	StatusUpdate       StatusKind = "update"
	StatusPending      StatusKind = "pending"
	StatusError        StatusKind = "error"
	StatusNotInstalled StatusKind = "not-installed"
)

// PluginInstalledEntry 是一个已安装插件及其登记信息（TS 的 InstalledEntry）。
type PluginInstalledEntry struct {
	Plugin  coreplugins.LoadedPlugin
	Version string
	Enabled bool
}

// InstalledEntry 是 PluginInstalledEntry 的短别名。
type InstalledEntry = PluginInstalledEntry

// ListRow 是浏览器列表里的一行。
type ListRow struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Marketplace string `json:"marketplace"`
	Detail      string `json:"detail"`
	Installed   bool   `json:"installed"`
	Version     string `json:"version,omitempty"`
	// UpdateVersion 是市场有更新版本时的目标版本。
	UpdateVersion string `json:"updateVersion,omitempty"`
	Enabled       *bool  `json:"enabled,omitempty"`
	// Installs 是官方市场统计的安装数（已知时）。
	Installs       *float64 `json:"installs,omitempty"`
	ComponentTypes []string `json:"componentTypes,omitempty"`
	// SourceLine 是市场行的第二行：目录来源。
	SourceLine string `json:"sourceLine,omitempty"`
	// Kind 为 "add-marketplace" 时表示市场页顶部的合成“+ Add marketplace”行。
	Kind string `json:"kind,omitempty"`
	// Type 是聚合列表里条目的类型：Plugin / MCP / Skill。
	Type string `json:"type,omitempty"`
	// Scope 是来源（市场名或 user）。
	Scope string `json:"scope,omitempty"`
	// Tokens 是上下文开销估算，未知时为 nil。
	Tokens *int `json:"tokens,omitempty"`
	// LastUsed 是最近使用时间的可读文案。
	LastUsed string `json:"lastUsed,omitempty"`
	// Locked 表示仅用户可用的条目（显示锁图标）。
	Locked bool `json:"locked,omitempty"`
	// Header 为 true 时是分组标题行，不可选中也不触发操作。
	Header bool `json:"header,omitempty"`
}

// PluginDetailTarget 是详情页的目标插件（TS 的 DetailTarget）。
type PluginDetailTarget struct {
	Name        string `json:"name"`
	Marketplace string `json:"marketplace"`
}

// DetailTarget 是 PluginDetailTarget 的短别名。
type DetailTarget = PluginDetailTarget

// BrowserSnapshot 是一次插件快照。
type BrowserSnapshot struct {
	All            []PluginInstalledEntry
	UnknownEnabled []string
}

// SplitPluginID 把 "name@marketplace" 拆成名字与市场；没有 @ 时市场为空。
func SplitPluginID(id string) (name, marketplace string) {
	at := strings.LastIndex(id, "@")
	if at > 0 {
		return id[:at], id[at+1:]
	}
	return id, ""
}

// DescribeSource 返回插件来源的可读字符串。
func DescribeSource(source *coreplugins.PluginSource) string {
	if source == nil {
		return ""
	}
	if source.RawString != nil {
		return *source.RawString
	}
	switch source.Source {
	case "npm":
		return "npm:" + source.Package
	case "github":
		return "github:" + source.Repo
	case "url":
		return "url:" + source.URL
	case "git-subdir":
		return "git:" + source.URL + " (" + source.Path + ")"
	case "pip":
		return "pip:" + source.Package
	default:
		return ""
	}
}

// LoadCatalogs 读取每个已注册市场，保留失败的市场名而不是丢弃：
// 单个不可读的缓存不能让其他目录从屏幕上消失。
func LoadCatalogs() (catalogs []coreplugins.CatalogEntry, failed []string) {
	known, _ := coreplugins.LoadKnownMarketplaces()
	catalogs = make([]coreplugins.CatalogEntry, 0, len(known))
	failed = make([]string, 0)
	names := make([]string, 0, len(known))
	for name := range known {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, marketplace := range names {
		raw, err := os.ReadFile(known[marketplace].InstallLocation)
		if err != nil {
			failed = append(failed, marketplace)
			continue
		}
		var parsed any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			failed = append(failed, marketplace)
			continue
		}
		manifest, err := coreplugins.ParseMarketplaceManifest(parsed, "")
		if err != nil {
			failed = append(failed, marketplace)
			continue
		}
		catalogs = append(catalogs, coreplugins.CatalogEntry{Marketplace: marketplace, Plugins: manifest.Plugins})
	}
	hasBuiltin := false
	for _, entry := range catalogs {
		if entry.Marketplace == coreplugins.BuiltinMarketplaceName {
			hasBuiltin = true
			break
		}
	}
	if !hasBuiltin {
		catalogs = append(catalogs, coreplugins.GetBuiltinMarketplaceCatalog())
	}
	return catalogs, failed
}

// UpdateVersionFor 返回可用更新版本；没有更新时 ok 为 false。
func UpdateVersionFor(installed *PluginInstalledEntry, entry *coreplugins.MarketplacePluginEntry) (string, bool) {
	if installed == nil || entry == nil || entry.Version == "" {
		return "", false
	}
	current := installed.Version
	if current == "" {
		current = "0.0.0"
	}
	if entry.Version == current {
		return "", false
	}
	return entry.Version, true
}

// LoadBrowserSnapshot 读取已安装插件与启用状态。
func LoadBrowserSnapshot() BrowserSnapshot {
	loaded := coreplugins.LoadAllPlugins()
	enabledIDs := make(map[string]struct{}, len(loaded.Plugins))
	for _, plugin := range loaded.Plugins {
		enabledIDs[plugin.ID] = struct{}{}
	}
	registry, _ := coreplugins.LoadInstalledPlugins()
	discovered := coreplugins.DiscoverInstalledPlugins(coreplugins.GetPluginSearchRoots())
	all := make([]PluginInstalledEntry, 0, len(discovered))
	for _, plugin := range discovered {
		version := plugin.Version
		if entries, ok := registry.Plugins[plugin.ID]; ok && len(entries) > 0 && entries[0].Version != "" {
			version = entries[0].Version
		}
		_, enabled := enabledIDs[plugin.ID]
		all = append(all, PluginInstalledEntry{Plugin: plugin, Version: version, Enabled: enabled})
	}
	return BrowserSnapshot{All: all, UnknownEnabled: loaded.UnknownEnabledPlugins}
}

// InstalledRowsFor 生成已安装页的行。
func InstalledRowsFor(snapshot BrowserSnapshot, catalogs []coreplugins.CatalogEntry) []ListRow {
	rows := make([]ListRow, 0, len(snapshot.All))
	for _, installed := range snapshot.All {
		name, marketplace := SplitPluginID(installed.Plugin.ID)
		var entry *coreplugins.MarketplacePluginEntry
		for ci := range catalogs {
			if catalogs[ci].Marketplace != marketplace {
				continue
			}
			for pi := range catalogs[ci].Plugins {
				if catalogs[ci].Plugins[pi].Name == name {
					entry = &catalogs[ci].Plugins[pi]
					break
				}
			}
			break
		}
		enabled := installed.Enabled
		row := ListRow{
			Key:         installed.Plugin.ID,
			Name:        name,
			Marketplace: marketplace,
			Detail:      installed.Plugin.Description,
			Installed:   true,
			Version:     installed.Version,
			Enabled:     &enabled,
		}
		if updateVersion, ok := UpdateVersionFor(&installed, entry); ok {
			row.UpdateVersion = updateVersion
		}
		rows = append(rows, row)
	}
	return rows
}

// DiscoverRowsFor 生成发现页的行（搜索目录并按安装数、名称排序）。
func DiscoverRowsFor(catalogs []coreplugins.CatalogEntry, query string, snapshot BrowserSnapshot, installCounts *map[string]float64) []ListRow {
	if catalogs == nil {
		return []ListRow{}
	}
	matches := coreplugins.SearchCatalogPlugins(catalogs, query)
	rows := make([]ListRow, 0, len(matches))
	for _, match := range matches {
		key := match.Plugin.Name + "@" + match.Marketplace
		var installed *PluginInstalledEntry
		for i := range snapshot.All {
			if snapshot.All[i].Plugin.ID == key {
				installed = &snapshot.All[i]
				break
			}
		}
		row := ListRow{
			Key:            key,
			Name:           match.Plugin.Name,
			Marketplace:    match.Marketplace,
			Detail:         match.Plugin.Description,
			Installed:      installed != nil,
			Version:        match.Plugin.Version,
			ComponentTypes: match.Plugin.ComponentTypes,
		}
		if installed != nil {
			enabled := installed.Enabled
			row.Enabled = &enabled
		}
		if updateVersion, ok := UpdateVersionFor(installed, &match.Plugin); ok {
			row.UpdateVersion = updateVersion
		}
		if installCounts != nil {
			if count, ok := (*installCounts)[key]; ok {
				row.Installs = &count
			}
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		countA, countB := 0.0, 0.0
		if rows[i].Installs != nil {
			countA = *rows[i].Installs
		}
		if rows[j].Installs != nil {
			countB = *rows[j].Installs
		}
		if countA != countB {
			return countB < countA
		}
		return rows[i].Name < rows[j].Name
	})
	return rows
}

// ErrorRowsFor 生成错误页的行：加载失败的目录与已启用但缺失的插件。
func ErrorRowsFor(failed []string, unknownEnabled []string) []ListRow {
	rows := make([]ListRow, 0, len(failed)+len(unknownEnabled))
	for _, name := range failed {
		rows = append(rows, ListRow{
			Key:         "catalog:" + name,
			Name:        i18n.T("plugins.browser.marketplaceRow", map[string]any{"name": name}),
			Marketplace: name,
			Detail:      i18n.T("plugins.browser.catalogWarning", map[string]any{"names": name}),
			Installed:   false,
		})
	}
	for _, id := range unknownEnabled {
		rows = append(rows, ListRow{
			Key:         "enabled:" + id,
			Name:        id,
			Marketplace: "",
			Detail:      i18n.T("plugins.browser.unknownEnabledWarning", map[string]any{"names": id}),
			Installed:   false,
		})
	}
	return rows
}

// StatsRowsFor 生成统计页的行。
func StatsRowsFor(installed, marketplaces, catalog int) []ListRow {
	return []ListRow{{
		Key:    "stats:total",
		Name:   i18n.T("plugins.browser.statsSummary", map[string]any{"plugins": installed, "marketplaces": marketplaces, "catalog": catalog}),
		Detail: "",
	}}
}

// ServiceRowsFor 生成已安装服务页的行：插件提供的 MCP、技能与命令。
func ServiceRowsFor(snapshot BrowserSnapshot) []ListRow {
	rows := make([]ListRow, 0)
	type componentField struct {
		label  string
		values func(coreplugins.PluginComponents) []string
	}
	fields := []componentField{
		{"plugins.browser.servicesMcp", func(c coreplugins.PluginComponents) []string { return c.McpServers }},
		{"plugins.browser.servicesSkills", func(c coreplugins.PluginComponents) []string { return c.Skills }},
		{"plugins.browser.servicesCommands", func(c coreplugins.PluginComponents) []string { return c.Commands }},
		{"plugins.browser.servicesAgents", func(c coreplugins.PluginComponents) []string { return c.Agents }},
		{"plugins.browser.componentHooks", func(c coreplugins.PluginComponents) []string { return c.Hooks }},
	}
	fieldNames := []string{"mcpServers", "skills", "commands", "agents", "hooks"}
	for _, installed := range snapshot.All {
		components := coreplugins.ComponentsFor(installed.Plugin)
		if !coreplugins.HasComponents(components) {
			continue
		}
		for index, field := range fields {
			values := field.values(components)
			if len(values) == 0 {
				continue
			}
			rows = append(rows, ListRow{
				Key:       "service:" + installed.Plugin.ID + ":" + fieldNames[index],
				Name:      installed.Plugin.ID + " · " + i18n.T(""+field.label, map[string]any{"list": strings.Join(values, ", ")}),
				Installed: true,
			})
		}
	}
	return rows
}

// DescribeMarketplaceSource 返回已注册市场来源的可读出处。
func DescribeMarketplaceSource(source coreplugins.MarketplaceSource) string {
	switch source.Source {
	case "github":
		return source.Repo
	case "git", "url":
		return source.URL
	case "npm":
		return "npm:" + source.Package
	case "file", "directory":
		return source.Path
	default:
		return ""
	}
}

// RelativeUpdated 把记录的时间戳格式化成 "2h ago" 这样的相对时间；没有时间时 ok=false。
func RelativeUpdated(lastUpdated string, nowMs ...int64) (string, bool) {
	if lastUpdated == "" {
		return "", false
	}
	then, err := time.Parse(time.RFC3339, lastUpdated)
	if err != nil {
		// TS 的 new Date() 也接受无时区的日期时间等宽松格式，这里补一轮解析。
		then, err = time.Parse("2006-01-02T15:04:05.000Z", lastUpdated)
		if err != nil {
			then, err = time.Parse(time.RFC3339Nano, lastUpdated)
			if err != nil {
				return "", false
			}
		}
	}
	now := time.Now().UnixMilli()
	if len(nowMs) > 0 {
		now = nowMs[0]
	}
	minutes := int64((now - then.UnixMilli()) / 60000)
	if minutes < 1 {
		return i18n.T("plugins.browser.updatedJustNow", nil), true
	}
	if minutes < 60 {
		return i18n.T("plugins.browser.updatedMinutes", map[string]any{"count": minutes}), true
	}
	hours := minutes / 60
	if hours < 24 {
		return i18n.T("plugins.browser.updatedHours", map[string]any{"count": hours}), true
	}
	return i18n.T("plugins.browser.updatedDays", map[string]any{"count": hours / 24}), true
}

// MarketplaceRowsFor 生成市场页的行：先是添加行，然后每个已注册来源一行。
func MarketplaceRowsFor(catalogs []coreplugins.CatalogEntry, installedIDs ...string) []ListRow {
	known, _ := coreplugins.LoadKnownMarketplaces()
	rows := []ListRow{{
		Key:       "marketplace:add",
		Name:      i18n.T("plugins.browser.addMarketplace", nil),
		Detail:    i18n.T("plugins.browser.addMarketplaceHint", nil),
		Installed: false,
		Kind:      "add-marketplace",
	}}
	names := make([]string, 0, len(known))
	for name := range known {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		record := known[name]
		available := -1
		for _, catalog := range catalogs {
			if catalog.Marketplace == name {
				available = len(catalog.Plugins)
				break
			}
		}
		installed := 0
		for _, id := range installedIDs {
			if strings.HasSuffix(id, "@"+name) {
				installed++
			}
		}
		updated, hasUpdated := RelativeUpdated(record.LastUpdated)
		var detail string
		switch {
		case available < 0 && hasUpdated:
			detail = i18n.T("plugins.browser.marketplaceStatsUnknown", map[string]any{"installed": installed, "updated": updated})
		case available < 0:
			detail = i18n.T("plugins.browser.marketplaceUnknownCount", nil)
		case hasUpdated:
			detail = i18n.T("plugins.browser.marketplaceStats", map[string]any{"available": available, "installed": installed, "updated": updated})
		default:
			detail = i18n.T("plugins.browser.marketplaceStatsNoUpdate", map[string]any{"available": available, "installed": installed})
		}
		rows = append(rows, ListRow{
			Key:         name,
			Name:        name,
			Marketplace: "",
			Detail:      detail,
			Installed:   installed > 0,
			SourceLine:  DescribeMarketplaceSource(record.Source),
		})
	}
	return rows
}

// DetailStatusKind 计算详情页展示的状态种类。
func DetailStatusKind(installed *PluginInstalledEntry, id string, busy string, errText string, updateTo *string) StatusKind {
	if installed == nil {
		return StatusNotInstalled
	}
	if busy == id {
		return StatusPending
	}
	if errText != "" {
		return StatusError
	}
	if !installed.Enabled {
		return StatusDisabled
	}
	if updateTo != nil {
		return StatusUpdate
	}
	return StatusEnabled
}

// StatusLabel 返回状态种类的本地化文案。
func StatusLabel(kind StatusKind) string {
	switch kind {
	case StatusEnabled:
		return i18n.T("plugins.browser.statusEnabled", nil)
	case StatusDisabled:
		return i18n.T("plugins.browser.statusDisabled", nil)
	case StatusUpdate:
		return i18n.T("plugins.browser.statusUpdate", nil)
	case StatusPending:
		return i18n.T("plugins.browser.statusPending", nil)
	case StatusError:
		return i18n.T("plugins.browser.statusError", nil)
	case StatusNotInstalled:
		return i18n.T("plugins.browser.statusNotInstalled", nil)
	}
	return ""
}

// StatusColor 返回状态对应的颜色。
// TS 从 useTheme() 取 theme.status.idle；Go 侧主题包未落盘，直接传入解析后的 idle 颜色。
func StatusColor(kind StatusKind, idleColor string) string {
	switch kind {
	case StatusEnabled:
		return "green"
	case StatusDisabled:
		return idleColor
	case StatusUpdate:
		return "cyan"
	case StatusPending:
		return idleColor
	case StatusError:
		return "red"
	case StatusNotInstalled:
		return "gray"
	}
	return ""
}

// 以下为 18.2 子批次（plugin_details_view.go）调用时的兼容别名。
func lo18DetailStatusKind(installed *PluginInstalledEntry, id string, busy string, errText string, updateTo *string) StatusKind {
	return DetailStatusKind(installed, id, busy, errText, updateTo)
}

func lo18DescribeSource(source *coreplugins.PluginSource) string {
	return DescribeSource(source)
}

func lo18StatusLabel(kind StatusKind) string {
	return StatusLabel(kind)
}

// AggregatedInstalledRows 把已安装的 Plugin、MCP 与 Skill 合并成带分组标题的列表。
func AggregatedInstalledRows(snapshot BrowserSnapshot, catalogs []coreplugins.CatalogEntry) []ListRow {
	rows := make([]ListRow, 0, len(snapshot.All)+8)
	appendGroup := func(title string, items []ListRow) {
		if len(items) == 0 {
			return
		}
		rows = append(rows, ListRow{Key: "group:" + title, Name: title, Header: true})
		rows = append(rows, items...)
	}
	never := i18n.T("plugins.browser.neverUsed", nil)

	var plugins []ListRow
	for _, row := range InstalledRowsFor(snapshot, catalogs) {
		row.Type = "Plugin"
		row.Scope = row.Marketplace
		if row.Scope == "" {
			row.Scope = "user"
		}
		row.LastUsed = never
		for i := range snapshot.All {
			if snapshot.All[i].Plugin.ID == row.Key {
				if estimate := coreplugins.EstimatePluginTokens(snapshot.All[i].Plugin); estimate != nil {
					tokens := estimate.Tokens
					row.Tokens = &tokens
				}
				break
			}
		}
		plugins = append(plugins, row)
	}
	appendGroup("Plugins", plugins)

	var mcps []ListRow
	for _, server := range coremcp.LoadMcpJSONServers("", true) {
		name, _ := server["name"].(string)
		if name == "" {
			continue
		}
		disabled, _ := server["disabled"].(bool)
		enabled := !disabled
		mcps = append(mcps, ListRow{
			Key:      "mcp:" + name,
			Name:     name,
			Type:     "MCP",
			Scope:    "user",
			Enabled:  &enabled,
			LastUsed: never,
		})
	}
	appendGroup("MCP", mcps)

	var skills []ListRow
	for _, skill := range coreutils.LoadMarkdownSkills().Skills {
		enabled := skill.Enabled == nil || *skill.Enabled
		scope := skill.Group
		if scope == "" {
			scope = "user"
		}
		var tokens *int
		if chars := utf16Length(skill.Content); chars > 0 {
			count := (chars + 3) / 4
			tokens = &count
		}
		skills = append(skills, ListRow{
			Key:      "skill:" + skill.AbsolutePath,
			Name:     skill.Name,
			Type:     "Skill",
			Scope:    scope,
			Enabled:  &enabled,
			Tokens:   tokens,
			LastUsed: never,
			Locked:   scope == "user-only",
		})
	}
	appendGroup("Skills", skills)
	return rows
}
