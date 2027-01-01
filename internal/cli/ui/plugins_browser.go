// 插件浏览器（/plugins）：发现/已安装/市场/错误/服务/统计六个标签页，
// 支持输入过滤、详情页与就地安装/更新/启停/卸载、添加/移除市场。
// TS 版依赖 Ink 与模型/动作模块；Go 版组合同包的 plugins_browser_model.go、
// plugins_browser_actions.go 与 plugins_browser_keys.go，渲染成纯文本行。
//
// 来源：extensions/cli/src/ui/PluginsBrowser.tsx
package ui

import (
	"sort"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreplugins "github.com/linanwanttodo/TNT/internal/core/plugins"
)

const pluginsMaxVisibleRows = 10

// PluginsBrowserProps 是插件浏览器的属性。
type PluginsBrowserProps struct {
	OnCancel func()
	// Columns 是终端列宽，全屏边框按它铺满。
	Columns int
}

// PluginsBrowser 是插件浏览器状态。
type PluginsBrowser struct {
	Props             PluginsBrowserProps
	installCounts     map[string]float64
	detail            *DetailTarget
	actions           *PluginActions
	tab               BrowserTab
	query             string
	catalogNote       string
	marketplaceSource string
	catalogs          []coreplugins.CatalogEntry
	catalogFailures   []string
	selected          int
	installedVersion  int
	installCountsMu   sync.Mutex
	catalogLoaded     bool
	addingMarketplace bool
}

// NewPluginsBrowser 创建浏览器并加载目录/快照（TS 在挂载后异步加载，行为一致）。
func NewPluginsBrowser(props PluginsBrowserProps) *PluginsBrowser {
	b := &PluginsBrowser{
		Props:       props,
		tab:         TabDiscover,
		catalogNote: i18n.T("plugins.browser.loadingCatalog", nil),
	}
	b.actions = NewPluginActions(b.reloadCatalogs, b.bumpInstalled)
	ensured, _ := coreplugins.EnsureDefaultMarketplace()
	if ensured.Message != "" {
		b.catalogNote = ensured.Message
	}
	b.reloadCatalogs()
	b.startInstallCountsLoad()
	return b
}

func (b *PluginsBrowser) startInstallCountsLoad() {
	// TS 异步加载安装次数；这里也在后台取一次，失败得到空表且不阻塞界面。
	go func() {
		counts := coreplugins.GetInstallCounts()
		b.installCountsMu.Lock()
		b.installCounts = counts
		b.installCountsMu.Unlock()
	}()
}

func (b *PluginsBrowser) getInstallCounts() map[string]float64 {
	b.installCountsMu.Lock()
	defer b.installCountsMu.Unlock()
	return b.installCounts
}

func (b *PluginsBrowser) reloadCatalogs() {
	b.catalogs, b.catalogFailures = LoadCatalogs()
	b.catalogLoaded = true
}

func (b *PluginsBrowser) bumpInstalled() { b.installedVersion++ }

func (b *PluginsBrowser) snapshot() BrowserSnapshot {
	_ = b.installedVersion
	return LoadBrowserSnapshot()
}

func (b *PluginsBrowser) installedRows(snapshot BrowserSnapshot) []ListRow {
	return InstalledRowsFor(snapshot, b.catalogs)
}

func (b *PluginsBrowser) errorRows(snapshot BrowserSnapshot) []ListRow {
	rows := ErrorRowsFor(b.catalogFailures, snapshot.UnknownEnabled)
	ids := make([]string, 0, len(b.actions.Errors))
	for id := range b.actions.Errors {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		rows = append(rows, ListRow{
			Key:    "action:" + id,
			Name:   id,
			Detail: b.actions.Errors[id],
		})
	}
	return rows
}

func (b *PluginsBrowser) allRows(snapshot BrowserSnapshot) []ListRow {
	var source []ListRow
	switch b.tab {
	case TabInstalled:
		source = b.installedRows(snapshot)
	case TabDiscover:
		counts := b.getInstallCounts()
		source = DiscoverRowsFor(b.catalogs, b.query, snapshot, &counts)
	case TabMarketplaces:
		ids := make([]string, 0, len(snapshot.All))
		for _, entry := range snapshot.All {
			ids = append(ids, entry.Plugin.ID)
		}
		source = MarketplaceRowsFor(b.catalogs, ids...)
	case TabServices:
		source = ServiceRowsFor(snapshot)
	case TabErrors:
		source = b.errorRows(snapshot)
	default:
		catalogCount := 0
		for _, catalog := range b.catalogs {
			catalogCount += len(catalog.Plugins)
		}
		known, _ := coreplugins.LoadKnownMarketplaces()
		source = StatsRowsFor(len(snapshot.All), len(known), catalogCount)
	}
	needle := strings.ToLower(strings.TrimSpace(b.query))
	if needle == "" || b.tab == TabDiscover {
		return source
	}
	filtered := make([]ListRow, 0, len(source))
	for _, row := range source {
		sourceLine := row.SourceLine
		if row.Kind == "add-marketplace" ||
			strings.Contains(strings.ToLower(row.Name), needle) ||
			strings.Contains(strings.ToLower(row.Detail), needle) ||
			strings.Contains(strings.ToLower(sourceLine), needle) {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

func (b *PluginsBrowser) tabLabel(id BrowserTab, errorCount int) string {
	switch id {
	case TabInstalled:
		return i18n.T("plugins.browser.tabInstalled", nil)
	case TabDiscover:
		return i18n.T("plugins.browser.tabDiscover", nil)
	case TabMarketplaces:
		return i18n.T("plugins.browser.tabMarketplaces", nil)
	case TabServices:
		return i18n.T("plugins.browser.tabServices", nil)
	case TabErrors:
		if errorCount > 0 {
			return i18n.T("plugins.browser.tabErrors", nil) + " (" + itoa(errorCount) + ")"
		}
		return i18n.T("plugins.browser.tabErrors", nil)
	case TabStats:
		return i18n.T("plugins.browser.tabStats", nil)
	}
	return ""
}

func (b *PluginsBrowser) cycleTab(delta int) {
	index := 0
	for i, id := range BrowserTabs {
		if BrowserTab(id) == b.tab {
			index = i
			break
		}
	}
	length := len(BrowserTabs)
	b.tab = BrowserTab(BrowserTabs[(index+delta+length)%length])
	b.selected = 0
}

func pluginRowStatus(row ListRow, busy string, errors map[string]string) StatusKind {
	if busy == row.Key {
		return StatusPending
	}
	if _, ok := errors[row.Key]; ok {
		return StatusError
	}
	if row.Enabled != nil && !*row.Enabled {
		return StatusDisabled
	}
	if row.UpdateVersion != "" {
		return StatusUpdate
	}
	return StatusEnabled
}

func (b *PluginsBrowser) details(snapshot BrowserSnapshot) (*PluginInstalledEntry, *coreplugins.MarketplacePluginEntry, *string) {
	if b.detail == nil {
		return nil, nil, nil
	}
	id := b.detail.Name + "@" + b.detail.Marketplace
	var installed *PluginInstalledEntry
	for i := range snapshot.All {
		if snapshot.All[i].Plugin.ID == id {
			installed = &snapshot.All[i]
			break
		}
	}
	if installed == nil && b.detail.Marketplace == "" {
		for i := range snapshot.All {
			if snapshot.All[i].Plugin.Name == b.detail.Name {
				installed = &snapshot.All[i]
				break
			}
		}
	}
	var entry *coreplugins.MarketplacePluginEntry
	for ci := range b.catalogs {
		if b.catalogs[ci].Marketplace != b.detail.Marketplace {
			continue
		}
		for pi := range b.catalogs[ci].Plugins {
			if b.catalogs[ci].Plugins[pi].Name == b.detail.Name {
				entry = &b.catalogs[ci].Plugins[pi]
				break
			}
		}
		break
	}
	var updateTo *string
	if version, ok := UpdateVersionFor(installed, entry); ok {
		value := version
		updateTo = &value
	}
	return installed, entry, updateTo
}

func (b *PluginsBrowser) handleDetailKey(input string, key lo18Key) {
	if b.detail == nil {
		return
	}
	if key.Escape || input == "b" {
		b.detail = nil
		return
	}
	if key.Ctrl && input == "c" {
		if b.Props.OnCancel != nil {
			b.Props.OnCancel()
		}
		return
	}
	if b.actions.Busy != "" {
		return
	}
	snapshot := b.snapshot()
	installed, _, updateTo := b.details(snapshot)
	id := b.detail.Name + "@" + b.detail.Marketplace
	if installed != nil {
		id = installed.Plugin.ID
	}
	if input == "i" && installed == nil {
		b.actions.InstallAt(b.detail.Name, b.detail.Marketplace)
		return
	}
	if input == "u" && installed != nil && updateTo != nil {
		b.actions.UpdateAt(b.detail.Name, b.detail.Marketplace)
		return
	}
	if input == "e" && installed != nil {
		b.actions.ToggleAt(id, installed.Enabled)
		return
	}
	if (input == "d" || input == "x") && installed != nil {
		b.actions.UninstallAt(id)
		return
	}
	if key.Return {
		if installed == nil {
			b.actions.InstallAt(b.detail.Name, b.detail.Marketplace)
		} else if updateTo != nil {
			b.actions.UpdateAt(b.detail.Name, b.detail.Marketplace)
		}
	}
}

func (b *PluginsBrowser) browserKey(key lo18Key) BrowserKey {
	return BrowserKey{
		Return:     key.Return,
		Escape:     key.Escape,
		Backspace:  key.Backspace,
		Delete:     key.Delete,
		Tab:        key.Tab,
		UpArrow:    key.UpArrow,
		DownArrow:  key.DownArrow,
		LeftArrow:  key.LeftArrow,
		RightArrow: key.RightArrow,
		Ctrl:       key.Ctrl,
		Meta:       key.Meta,
	}
}

func (b *PluginsBrowser) listKeyContext(snapshot BrowserSnapshot, detail **DetailTarget) *ListKeyContext {
	rows := b.allRows(snapshot)
	return &ListKeyContext{
		AddingMarketplace:     b.addingMarketplace,
		MarketplaceSource:     b.marketplaceSource,
		Query:                 b.query,
		Rows:                  rows,
		Selected:              b.selected,
		Tab:                   b.tab,
		OnCancel:              b.Props.OnCancel,
		CycleTab:              b.cycleTab,
		SetAddingMarketplace:  func(update func(bool) bool) { b.addingMarketplace = update(b.addingMarketplace) },
		SetMarketplaceSource:  func(update func(string) string) { b.marketplaceSource = update(b.marketplaceSource) },
		AddMarketplaceSource:  b.actions.AddMarketplaceSource,
		SetSelected:           func(update func(int) int) { b.selected = update(b.selected) },
		SetQuery:              func(update func(string) string) { b.query = update(b.query) },
		SetDetail:             func(update func(*DetailTarget) *DetailTarget) { *detail = update(*detail) },
		RefreshMarketplaceRow: b.actions.RefreshMarketplaceRow,
		RemoveMarketplaceRow:  b.actions.RemoveMarketplaceRow,
	}
}

// HandleKey 处理一次按键：详情页与列表页的按键分发。
func (b *PluginsBrowser) HandleKey(input string, key lo18Key) {
	if b.detail != nil {
		b.handleDetailKey(input, key)
		return
	}
	snapshot := b.snapshot()
	detail := b.detail
	ctx := b.listKeyContext(snapshot, &detail)
	HandleListKey(input, b.browserKey(key), ctx)
	// 键处理器通过 Setter 直接写回 b 的字段；只有详情目标走局部变量。
	b.detail = detail
}

func (b *PluginsBrowser) frameColumns() int {
	if b.Props.Columns > 0 {
		return b.Props.Columns
	}
	return CurrentTerminalSize().Columns
}

// View 渲染插件浏览器。
func (b *PluginsBrowser) View() string {
	snapshot := b.snapshot()
	if b.detail != nil {
		installed, entry, updateTo := b.details(snapshot)
		errorMessage := ""
		if installed != nil {
			errorMessage = b.actions.Errors[installed.Plugin.ID]
		}
		view := &PluginDetailsView{Props: PluginDetailsViewProps{
			Target:    *b.detail,
			Installed: installed,
			Entry:     entry,
			UpdateTo:  updateTo,
			Busy:      b.actions.Busy,
			Error:     errorMessage,
			Status:    b.actions.Status,
		}}
		return strings.Join(RenderScreenFrame(strings.Split(view.View(), "\n"), nil, b.frameColumns()), "\n")
	}
	errorRows := b.errorRows(snapshot)
	rows := b.allRows(snapshot)
	if b.selected > len(rows)-1 {
		b.selected = maxInt(0, len(rows)-1)
	}
	tabParts := make([]string, 0, len(BrowserTabs))
	for _, id := range BrowserTabs {
		tab := BrowserTab(id)
		label := b.tabLabel(tab, len(errorRows))
		if tab == b.tab {
			label = "[" + label + "]"
		}
		tabParts = append(tabParts, label)
	}
	lines := []string{strings.Join(tabParts, "  "), ""}
	if b.addingMarketplace {
		lines = append(lines, i18n.T("plugins.browser.addMarketplaceLabel", nil)+b.marketplaceSource+"_")
	} else {
		lines = append(lines, i18n.T("plugins.browser.searchLabel", nil)+b.query+"_")
	}
	if len(b.catalogFailures) > 0 {
		lines = append(lines, i18n.T("plugins.browser.catalogWarning", map[string]any{"names": strings.Join(b.catalogFailures, ", ")}))
	}
	if b.tab == TabInstalled && len(snapshot.UnknownEnabled) > 0 {
		lines = append(lines, i18n.T("plugins.browser.unknownEnabledWarning", map[string]any{"names": strings.Join(snapshot.UnknownEnabled, ", ")}))
	}
	lines = append(lines, "")
	if b.tab == TabDiscover && !b.catalogLoaded {
		lines = append(lines, b.catalogNote)
	}
	if len(rows) == 0 && b.catalogLoaded {
		key := "plugins.browser.noMatches"
		if b.tab == TabErrors {
			key = "plugins.browser.errorsEmpty"
		}
		lines = append(lines, i18n.T(key, nil))
	}
	windowStart := maxInt(0, minInt(b.selected-(pluginsMaxVisibleRows-1), len(rows)-pluginsMaxVisibleRows))
	visible := rows
	if len(rows) > pluginsMaxVisibleRows {
		end := minInt(len(rows), windowStart+pluginsMaxVisibleRows)
		visible = rows[windowStart:end]
	}
	check := CurrentSymbols().Check
	for index, row := range visible {
		isSelected := windowStart+index == b.selected
		mark := " "
		if row.Installed {
			mark = check
		}
		prefix := "  "
		if isSelected {
			prefix = "> "
		}
		line := prefix + mark + " " + lo18PadRight(row.Name, 24)
		detailParts := make([]string, 0, 4)
		if row.Marketplace != "" {
			detailParts = append(detailParts, row.Marketplace+" · ")
		}
		if row.Installs != nil {
			detailParts = append(detailParts, i18n.T("plugins.browser.installs", map[string]any{"count": coreplugins.FormatInstallCount(*row.Installs)})+" · ")
		}
		detailParts = append(detailParts, row.Detail)
		if len(row.ComponentTypes) > 0 {
			detailParts = append(detailParts, " ["+strings.Join(row.ComponentTypes, ", ")+"]")
		}
		if b.tab == TabInstalled {
			kind := pluginRowStatus(row, b.actions.Busy, b.actions.Errors)
			detailParts = append(detailParts, " ["+StatusLabel(kind)+"]")
		}
		lines = append(lines, line+strings.Join(detailParts, ""))
		if row.SourceLine != "" {
			lines = append(lines, "      "+row.SourceLine)
		}
	}
	lines = append(lines, "")
	hints := i18n.T("plugins.browser.hints", nil)
	if b.tab == TabMarketplaces {
		hints = i18n.T("plugins.browser.marketplaceHints", nil)
	} else if len(rows) > 0 {
		hints = hints + " (" + itoa(minInt(b.selected+1, len(rows))) + "/" + itoa(len(rows)) + ")"
	}
	lines = append(lines, hints)
	if b.actions.Busy != "" {
		lines = append(lines, i18n.T("plugins.browser.busy", map[string]any{"id": b.actions.Busy}))
	}
	if b.actions.Status != nil {
		lines = append(lines, b.actions.Status.Message)
	}
	return strings.Join(RenderScreenFrame(lines, nil, b.frameColumns()), "\n")
}
