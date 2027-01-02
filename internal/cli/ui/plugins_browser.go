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
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreplugins "github.com/linanwanttodo/TNT/internal/core/plugins"
)

const pluginsMaxVisibleRows = 10

// PluginsBrowserProps 是插件浏览器的属性。
type PluginsBrowserProps struct {
	OnCancel func()
	// OpenMCP 跳到 MCP 屏幕（面板提示里的 M）。
	OpenMCP func()
	// Columns 是终端列宽，全屏边框按它铺满。
	Columns int
}

// pluginsLoadResult 是后台加载目录、已安装快照与安装次数的结果：
// 第一份结果先让面板可用，安装次数随后到达再补上。
type pluginsLoadResult struct {
	catalogs   []coreplugins.CatalogEntry
	failures   []string
	snapshot   BrowserSnapshot
	note       string
	installCnt map[string]float64
	initial    bool
}

// pluginsHitKind 是面板上一行可点击区域的类型。
type pluginsHitKind int

const (
	hitNone pluginsHitKind = iota
	hitTabs
	hitRow
	hitAction
	hitSearch
)

// pluginsHit 描述一次点击命中的目标：标签栏、列表条目或详情页操作。
type pluginsHit struct {
	kind   pluginsHitKind
	row    int
	spans  []pluginHintSpan
	action string
}

// pluginsTabRange 是标签栏里某个标签的横向显示区间（面板正文内相对列）。
type pluginsTabRange struct {
	start int
	end   int
	tab   int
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
	snapshotCache     BrowserSnapshot
	selected          int
	installedVersion  int
	catalogLoaded     bool
	snapshotDirty     bool
	loadResults       chan pluginsLoadResult
	addingMarketplace bool
	hits              map[int]pluginsHit
	tabRanges         []pluginsTabRange
	contentLeft       int
	lastClickRow      int
	lastClickAt       time.Time
	marketFilter      int
}

// NewPluginsBrowser 创建浏览器并立刻返回：目录、已安装快照与安装次数都在后台
// 加载，界面先显示加载提示，加载完成后由定时重绘刷新（对应 TS 的挂载后异步加载）。
func NewPluginsBrowser(props PluginsBrowserProps) *PluginsBrowser {
	b := &PluginsBrowser{
		Props:       props,
		tab:         TabDiscover,
		catalogNote: i18n.T("plugins.browser.loadingCatalog", nil),
		loadResults: make(chan pluginsLoadResult, 2),
	}
	b.actions = NewPluginActions(b.reloadCatalogs, b.bumpInstalled)
	go func() {
		ensured, _ := coreplugins.EnsureDefaultMarketplace()
		catalogs, failures := LoadCatalogs()
		snapshot := LoadBrowserSnapshot()
		b.loadResults <- pluginsLoadResult{
			catalogs: catalogs,
			failures: failures,
			snapshot: snapshot,
			note:     ensured.Message,
			initial:  true,
		}
		// 安装次数要走网络；面板先可用，次数到了再补上。
		b.loadResults <- pluginsLoadResult{installCnt: coreplugins.GetInstallCounts()}
	}()
	return b
}

// drainLoaded 在主循环里接收后台加载结果，加载完成后才标记为已加载。
func (b *PluginsBrowser) drainLoaded() {
	for {
		select {
		case result := <-b.loadResults:
			if result.initial {
				b.catalogs = result.catalogs
				b.catalogFailures = result.failures
				b.snapshotCache = result.snapshot
				if result.note != "" {
					b.catalogNote = result.note
				}
				b.catalogLoaded = true
				b.snapshotDirty = false
			}
			if result.installCnt != nil {
				b.installCounts = result.installCnt
			}
		default:
			return
		}
	}
}

// Loading 报告目录是否仍在后台加载（驱动定时重绘）。
func (b *PluginsBrowser) Loading() bool {
	b.drainLoaded()
	return !b.catalogLoaded
}

// waitLoaded 阻塞到后台加载完成，供测试与需要完整数据的调用方使用。
func (b *PluginsBrowser) waitLoaded() {
	for b.Loading() {
		time.Sleep(time.Millisecond)
	}
}

func (b *PluginsBrowser) getInstallCounts() map[string]float64 { return b.installCounts }

func (b *PluginsBrowser) reloadCatalogs() {
	b.catalogs, b.catalogFailures = LoadCatalogs()
	b.catalogLoaded = true
	b.snapshotDirty = true
}

func (b *PluginsBrowser) bumpInstalled() {
	b.installedVersion++
	b.snapshotDirty = true
}

func (b *PluginsBrowser) snapshot() BrowserSnapshot {
	if !b.catalogLoaded || !b.snapshotDirty {
		return b.snapshotCache
	}
	b.snapshotCache = LoadBrowserSnapshot()
	b.snapshotDirty = false
	return b.snapshotCache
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

// marketplaceNames 返回已加载市场的名字（含内置市场），用于 Discover 的市场过滤。
func (b *PluginsBrowser) marketplaceNames() []string {
	names := make([]string, 0, len(b.catalogs))
	for _, catalog := range b.catalogs {
		names = append(names, catalog.Marketplace)
	}
	sort.Strings(names)
	return names
}

// discoverCatalogs 按当前市场过滤返回 Discover 使用的目录。
func (b *PluginsBrowser) discoverCatalogs() []coreplugins.CatalogEntry {
	names := b.marketplaceNames()
	if b.marketFilter <= 0 || b.marketFilter > len(names) {
		return b.catalogs
	}
	filtered := make([]coreplugins.CatalogEntry, 0, 1)
	for _, catalog := range b.catalogs {
		if catalog.Marketplace == names[b.marketFilter-1] {
			filtered = append(filtered, catalog)
		}
	}
	return filtered
}

func (b *PluginsBrowser) allRows(snapshot BrowserSnapshot) []ListRow {
	var source []ListRow
	switch b.tab {
	case TabPlugins:
		source = b.installedRows(snapshot)
	case TabInstalled:
		source = AggregatedInstalledRows(snapshot, b.catalogs)
	case TabDiscover:
		counts := b.getInstallCounts()
		source = DiscoverRowsFor(b.discoverCatalogs(), b.query, snapshot, &counts)
	case TabBuiltin:
		counts := b.getInstallCounts()
		builtin := coreplugins.GetBuiltinMarketplaceCatalog()
		source = DiscoverRowsFor([]coreplugins.CatalogEntry{builtin}, b.query, snapshot, &counts)
	case TabMarketplaces, TabCustom:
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
	if needle == "" || b.tab == TabDiscover || b.tab == TabBuiltin || b.tab == TabOfficial || b.tab == TabCurated {
		return source
	}
	filtered := make([]ListRow, 0, len(source))
	var pendingHeader *ListRow
	for _, row := range source {
		if row.Header {
			pendingHeader = &row
			continue
		}
		sourceLine := row.SourceLine
		scope := row.Scope
		matched := row.Kind == "add-marketplace" ||
			strings.Contains(strings.ToLower(row.Name), needle) ||
			strings.Contains(strings.ToLower(row.Detail), needle) ||
			strings.Contains(strings.ToLower(row.Type), needle) ||
			strings.Contains(strings.ToLower(scope), needle) ||
			strings.Contains(strings.ToLower(sourceLine), needle)
		if matched {
			if pendingHeader != nil {
				filtered = append(filtered, *pendingHeader)
				pendingHeader = nil
			}
			filtered = append(filtered, row)
		}
	}
	return filtered
}

// officialMarketplaceName 是官方插件市场的名字，Official 标签只看它。
const officialMarketplaceName = "claude-plugins-official"

// splitPluginCatalogs 把目录拆成官方市场与其余精选/自定义市场。
func splitPluginCatalogs(catalogs []coreplugins.CatalogEntry) (official, curated []coreplugins.CatalogEntry) {
	for _, catalog := range catalogs {
		if catalog.Marketplace == officialMarketplaceName {
			official = append(official, catalog)
		} else {
			curated = append(curated, catalog)
		}
	}
	return official, curated
}

func (b *PluginsBrowser) tabLabel(id BrowserTab, errorCount int) string {
	switch id {
	case TabPlugins:
		return i18n.T("plugins.browser.tabPlugins", nil)
	case TabInstalled:
		return i18n.T("plugins.browser.tabInstalled", nil)
	case TabBuiltin:
		return i18n.T("plugins.browser.tabBuiltin", nil)
	case TabOfficial:
		return "Official"
	case TabCurated:
		return "Curated"
	case TabCustom:
		return "Custom"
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

// pluginStatusColor 把状态种类映射到主题色，与 TS 的 statusColor 对应。
func pluginStatusColor(kind StatusKind, th theme.Theme) string {
	switch kind {
	case StatusEnabled:
		return th.Status.Success
	case StatusDisabled, StatusPending:
		return th.Status.Idle
	case StatusUpdate:
		return th.Accent
	case StatusError:
		return th.Status.Error
	default:
		return th.Text.Subtle
	}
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
		ToggleRow: func(row ListRow) {
			if !row.Installed || row.Key == "" {
				return
			}
			enabled := row.Enabled != nil && *row.Enabled
			b.actions.ToggleAt(row.Key, enabled)
		},
		RemoveRow: func(row ListRow) {
			if row.Key != "" {
				b.actions.UninstallAt(row.Key)
			}
		},
		Reload: func() {
			b.reloadCatalogs()
			b.bumpInstalled()
		},
		OpenMCP: b.Props.OpenMCP,
	}
}

// HandleKey 处理一次按键：详情页与列表页的按键分发。
func (b *PluginsBrowser) HandleKey(input string, key lo18Key) {
	b.drainLoaded()
	if b.detail != nil {
		b.handleDetailKey(input, key)
		return
	}
	if key.Ctrl && input == "s" && b.tab == TabDiscover {
		b.marketFilter = (b.marketFilter + 1) % (len(b.marketplaceNames()) + 1)
		b.selected = 0
		return
	}
	snapshot := b.snapshot()
	detail := b.detail
	ctx := b.listKeyContext(snapshot, &detail)
	HandleListKey(input, b.browserKey(key), ctx)
	// 键处理器通过 Setter 直接写回 b 的字段；只有详情目标走局部变量。
	b.detail = detail
}

// HandleMouse 处理面板上的鼠标点击：标签栏点选切换，条目单击选中、双击等同
// Enter（进入详情），详情页操作提示逐段可点。坐标按上一帧渲染的命中表映射，
// 列表滚动时的窗口偏移已包含在行号里。
func (b *PluginsBrowser) HandleMouse(screenRow, col int, kind string) bool {
	b.drainLoaded()
	if kind != "press" {
		if _, ok := b.hits[screenRow]; ok {
			return true
		}
		return b.detail != nil
	}
	hit, ok := b.hits[screenRow]
	if !ok {
		return b.detail != nil
	}
	switch hit.kind {
	case hitTabs:
		rel := col - b.contentLeft
		for _, tabRange := range b.tabRanges {
			if rel >= tabRange.start && rel < tabRange.end {
				b.tab = BrowserTab(BrowserTabs[tabRange.tab])
				b.selected = 0
				return true
			}
		}
		return true
	case hitSearch:
		return true
	case hitRow:
		already := b.selected == hit.row
		b.selected = hit.row
		if already && time.Since(b.lastClickAt) < 500*time.Millisecond {
			b.lastClickAt = time.Time{}
			b.HandleKey("", lo18Key{Return: true})
			return true
		}
		b.lastClickAt = time.Now()
		return true
	case hitAction:
		rel := col - b.contentLeft
		for _, span := range hit.spans {
			if rel < span.start || rel >= span.end {
				continue
			}
			switch span.action {
			case "install":
				b.handleDetailKey("i", lo18Key{Input: "i"})
			case "update":
				b.handleDetailKey("u", lo18Key{Input: "u"})
			case "toggle":
				b.handleDetailKey("e", lo18Key{Input: "e"})
			case "uninstall":
				b.handleDetailKey("d", lo18Key{Input: "d"})
			case "back":
				b.handleDetailKey("", lo18Key{Escape: true})
			}
			return true
		}
		return true
	}
	return true
}

func (b *PluginsBrowser) frameColumns() int {
	if b.Props.Columns > 0 {
		return b.Props.Columns
	}
	return CurrentTerminalSize().Columns
}

// View 渲染插件浏览器。
func (b *PluginsBrowser) View() string {
	b.drainLoaded()
	th := tuiTheme()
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
		columns := b.frameColumns()
		detailLines := strings.Split(view.View(), "\n")
		frame, meta := renderScreenFrameRows(detailLines, nil, columns)
		b.contentLeft = frameContentLeft(columns)
		b.hits = map[int]pluginsHit{}
		for rowIndex, childIndex := range meta {
			if childIndex == view.HintIndex && len(view.HintSpans) > 0 {
				b.hits[rowIndex] = pluginsHit{kind: hitAction, spans: view.HintSpans}
			}
		}
		return strings.Join(frame, "\n")
	}
	errorRows := b.errorRows(snapshot)
	rows := b.allRows(snapshot)
	b.normalizeSelection(rows)
	lines := make([]string, 0, 32)
	lineHits := make([]pluginsHit, 0, 32)
	addLine := func(text string, hit pluginsHit) {
		lines = append(lines, text)
		lineHits = append(lineHits, hit)
	}
	tabParts := make([]string, 0, len(BrowserTabs))
	b.tabRanges = make([]pluginsTabRange, 0, len(BrowserTabs))
	column := 0
	for index, id := range BrowserTabs {
		tab := BrowserTab(id)
		label := b.tabLabel(tab, len(errorRows))
		plain := " " + label + " "
		if tab == b.tab {
			tabParts = append(tabParts, uiStyle(plain, th.Text.Inverse, th.Accent, true, false, false, false, false))
		} else {
			tabParts = append(tabParts, tuiStyle(plain, th.Text.Secondary, false, false, false))
		}
		width := ansi.StringWidth(plain)
		b.tabRanges = append(b.tabRanges, pluginsTabRange{start: column, end: column + width, tab: index})
		column += width + 1
	}
	addLine(strings.Join(tabParts, " "), pluginsHit{kind: hitTabs})
	addLine(tuiStyle(b.activeModsText(snapshot), th.Text.Secondary, false, false, true), pluginsHit{})
	if b.addingMarketplace {
		addLine(tuiStyle(i18n.T("plugins.browser.addMarketplaceLabel", nil), th.Text.Secondary, false, false, false)+
			tuiStyle(b.marketplaceSource, th.Text.Primary, false, false, false)+
			tuiStyle("_", th.Accent, false, false, false), pluginsHit{})
	}
	placeholder := i18n.T("plugins.browser.searchPlugins", nil)
	if b.tab == TabInstalled {
		placeholder = i18n.T("plugins.browser.searchInstalled", nil)
	}
	var searchLine string
	if b.query != "" {
		searchLine = tuiStyle(b.query, th.Text.Primary, false, false, false) + tuiStyle("▋", th.Accent, false, false, false)
	} else {
		searchLine = tuiStyle(placeholder, th.Text.Secondary, false, false, true) + tuiStyle("▋", th.Accent, false, false, false)
	}
	addLine(searchLine, pluginsHit{kind: hitSearch})
	addLine("", pluginsHit{})
	if b.tab == TabDiscover {
		addLine(b.marketFilterLine(), pluginsHit{})
		addLine("", pluginsHit{})
	}
	if len(b.catalogFailures) > 0 {
		addLine(tuiStyle(i18n.T("plugins.browser.catalogWarning", map[string]any{"names": strings.Join(b.catalogFailures, ", ")}), th.Status.Warning, false, false, false), pluginsHit{})
	}
	if b.tab == TabInstalled && len(snapshot.UnknownEnabled) > 0 {
		addLine(tuiStyle(i18n.T("plugins.browser.unknownEnabledWarning", map[string]any{"names": strings.Join(snapshot.UnknownEnabled, ", ")}), th.Status.Warning, false, false, false), pluginsHit{})
	}
	if !b.catalogLoaded {
		addLine(tuiStyle(b.catalogNote, th.Text.Secondary, false, false, true), pluginsHit{})
	}
	if len(rows) == 0 && b.catalogLoaded {
		addLine(tuiStyle(i18n.T("plugin.none", nil), th.Text.Secondary, false, false, true), pluginsHit{})
	}

	rowHeight := func(row ListRow) int {
		if row.Header {
			return 1
		}
		switch b.tab {
		case TabDiscover, TabBuiltin, TabPlugins:
			return 2
		}
		return 1
	}
	capacity := shellBodyCapacity(CurrentTerminalSize().Rows, true, false, true)
	budget := capacity - len(lines) - 3
	if budget < 3 {
		budget = 3
	}
	windowStart, windowEnd := pluginsVisibleWindow(rows, b.selected, budget, rowHeight)
	check := CurrentSymbols().Check
	for index := windowStart; index < windowEnd; index++ {
		row := rows[index]
		isSelected := index == b.selected
		if row.Header {
			addLine(tuiStyle(row.Name, th.Accent, true, false, false), pluginsHit{})
			continue
		}
		hit := pluginsHit{kind: hitRow, row: index}
		switch b.tab {
		case TabDiscover, TabBuiltin, TabPlugins:
			for _, line := range b.renderPluginRow(row, isSelected, check) {
				addLine(line, hit)
			}
		case TabInstalled:
			for _, line := range b.renderInstalledRow(row, isSelected, check, th) {
				addLine(line, hit)
			}
		default:
			for _, line := range b.renderDetailRow(row, isSelected, check, th) {
				addLine(line, hit)
			}
		}
	}
	if len(rows) > windowEnd {
		addLine(tuiStyle(i18n.T("plugins.browser.more", map[string]any{"count": len(rows) - windowEnd}), th.Text.Secondary, false, false, true), pluginsHit{})
	} else {
		addLine("", pluginsHit{})
	}
	if b.actions.Busy != "" {
		addLine(tuiStyle(i18n.T("plugins.browser.busy", map[string]any{"id": b.actions.Busy}), th.Text.Secondary, false, false, true), pluginsHit{})
	}
	if b.actions.Status != nil {
		statusColor := th.Status.Success
		if b.actions.Status.Error {
			statusColor = th.Status.Error
		}
		addLine(tuiStyle(b.actions.Status.Message, statusColor, false, false, false), pluginsHit{})
	}
	footer := i18n.T("plugins.browser.discoverHints", nil)
	switch b.tab {
	case TabInstalled:
		footer = i18n.T("plugins.browser.installedHints", nil)
	case TabMarketplaces:
		footer = i18n.T("plugins.browser.marketplaceHints", nil)
	case TabErrors:
		footer = i18n.T("plugins.browser.hints", nil)
	}
	columns := b.frameColumns()
	frame, meta := renderScreenShellRows(ScreenShellProps{Title: "Plugins", Body: lines, Footer: footer, Columns: columns})
	b.contentLeft = frameContentLeft(columns)
	b.hits = map[int]pluginsHit{}
	for rowIndex, childIndex := range meta {
		if childIndex < 0 || childIndex >= len(lineHits) {
			continue
		}
		hit := lineHits[childIndex]
		if hit.kind != hitNone {
			b.hits[rowIndex] = hit
		}
	}
	return strings.Join(frame, "\n")
}

// activeModsText 返回顶部状态行：启用中的插件数量与名字。
func (b *PluginsBrowser) activeModsText(snapshot BrowserSnapshot) string {
	names := make([]string, 0, len(snapshot.All))
	for _, entry := range snapshot.All {
		if entry.Enabled {
			names = append(names, entry.Plugin.Name)
		}
	}
	sort.Strings(names)
	count := len(names)
	joined := "none"
	if len(names) > 0 {
		joined = strings.Join(names, ", ")
	}
	return i18n.T("plugins.browser.modsActive", map[string]any{"count": count, "names": joined})
}

// marketFilterLine 渲染 Discover 顶部的市场过滤标识行。
func (b *PluginsBrowser) marketFilterLine() string {
	th := tuiTheme()
	names := b.marketplaceNames()
	details := map[string]int{}
	total := 0
	for _, catalog := range b.catalogs {
		details[catalog.Marketplace] = len(catalog.Plugins)
		total += len(catalog.Plugins)
	}
	parts := make([]string, 0, len(names)+1)
	allLabel := "All " + itoa(total)
	if b.marketFilter == 0 {
		parts = append(parts, tuiStyle(allLabel, th.Accent, true, false, false))
	} else {
		parts = append(parts, tuiStyle(allLabel, th.Text.Secondary, false, false, false))
	}
	for index, name := range names {
		label := name + " " + itoa(details[name])
		if b.marketFilter == index+1 {
			parts = append(parts, tuiStyle(label, th.Accent, true, false, false))
		} else {
			parts = append(parts, tuiStyle(label, th.Text.Secondary, false, false, false))
		}
	}
	return strings.Join(parts, " · ") + " " + tuiStyle(i18n.T("plugins.browser.marketFilterHint", nil), th.Text.Subtle, false, false, true)
}

// normalizeSelection 保证选中项落在可选行上，不选中分组标题。
func (b *PluginsBrowser) normalizeSelection(rows []ListRow) {
	if len(rows) == 0 {
		b.selected = 0
		return
	}
	if b.selected < 0 {
		b.selected = 0
	}
	if b.selected > len(rows)-1 {
		b.selected = len(rows) - 1
	}
	if !rows[b.selected].Header {
		return
	}
	for index := b.selected; index < len(rows); index++ {
		if !rows[index].Header {
			b.selected = index
			return
		}
	}
	for index := b.selected; index >= 0; index-- {
		if !rows[index].Header {
			b.selected = index
			return
		}
	}
}

// pluginsVisibleWindow 计算给定预算下能显示的条目区间，始终包含当前选中项。
func pluginsVisibleWindow(rows []ListRow, selected, budget int, height func(ListRow) int) (int, int) {
	if len(rows) == 0 {
		return 0, 0
	}
	if selected < 0 {
		selected = 0
	}
	if selected >= len(rows) {
		selected = len(rows) - 1
	}
	start := selected
	used := height(rows[start])
	for start > 0 {
		next := height(rows[start-1])
		if used+next > budget {
			break
		}
		start--
		used += next
	}
	end := selected + 1
	for end < len(rows) {
		next := height(rows[end])
		if used+next > budget {
			break
		}
		used += next
		end++
	}
	return start, end
}

// renderPluginRow 渲染 Discover/Built-in/Plugins 的两行条目：名字与来源/安装量，下一行描述。
func (b *PluginsBrowser) renderPluginRow(row ListRow, selected bool, check string) []string {
	th := tuiTheme()
	prefix := "  "
	if selected {
		prefix = "> "
	}
	box := "[ ]"
	if row.Installed {
		box = "[" + check + "]"
	}
	metaParts := make([]string, 0, 4)
	if row.Marketplace != "" {
		metaParts = append(metaParts, row.Marketplace)
	}
	if row.Installs != nil {
		metaParts = append(metaParts, coreplugins.FormatInstallCount(*row.Installs)+" installs")
	}
	if len(row.ComponentTypes) > 0 {
		metaParts = append(metaParts, "["+strings.Join(row.ComponentTypes, ", ")+"]")
	}
	if b.tab == TabPlugins {
		kind := pluginRowStatus(row, b.actions.Busy, b.actions.Errors)
		metaParts = append(metaParts, StatusLabel(kind))
	}
	rowMeta := strings.Join(metaParts, " · ")
	nameCol := maxInt(10, frameInnerWidth(b.frameColumns())-6-ansi.StringWidth(rowMeta))
	first := prefix + box + " " + padRightDisplay(row.Name, nameCol) + rowMeta
	if selected {
		lines := []string{ScreenBlock(first, b.frameColumns())}
		if row.Detail != "" {
			lines = append(lines, ScreenBlock("    "+row.Detail, b.frameColumns()))
		}
		return lines
	}
	plainFirst := prefix
	line := tuiStyle(plainFirst, th.Accent, false, false, false) +
		tuiStyle(box, th.Text.Secondary, false, false, false) + " " +
		tuiStyle(padRightDisplay(row.Name, nameCol), th.Text.Primary, false, false, false) +
		tuiStyle(rowMeta, th.Text.Secondary, false, false, true)
	lines := []string{line}
	if row.Detail != "" {
		lines = append(lines, tuiStyle("    "+row.Detail, th.Text.Secondary, false, false, true))
	} else {
		lines = append(lines, "")
	}
	return lines
}

// renderInstalledRow 渲染聚合列表里的单行条目：状态、名字、类型、来源、tok 与最近使用。
func (b *PluginsBrowser) renderInstalledRow(row ListRow, selected bool, check string, th theme.Theme) []string {
	prefix := "  "
	if selected {
		prefix = "> "
	}
	enabled := row.Enabled == nil || *row.Enabled
	mark := "○"
	if enabled {
		mark = check
	}
	displayName := row.Name
	if row.Locked {
		displayName = "🔒 " + displayName
	}
	typeLabel := row.Type
	if typeLabel == "" {
		typeLabel = "Plugin"
	}
	nameCol := maxInt(14, b.frameColumns()/3)
	typeCol := 8
	meta := make([]string, 0, 4)
	if row.Scope != "" {
		if row.Locked {
			meta = append(meta, i18n.T("plugins.browser.userOnly", nil))
		}
		meta = append(meta, row.Scope)
	}
	if row.Tokens != nil {
		meta = append(meta, i18n.T("plugins.browser.tokens", map[string]any{"tokens": *row.Tokens}))
	}
	if row.LastUsed != "" {
		meta = append(meta, row.LastUsed)
	}
	if selected {
		line := prefix + mark + " " + padRightDisplay(displayName, nameCol) + padRightDisplay(typeLabel, typeCol) + "  " + strings.Join(meta, " · ")
		return []string{ScreenBlock(line, b.frameColumns())}
	}
	markColor := th.Status.Success
	if !enabled {
		markColor = th.Status.Idle
	}
	line := tuiStyle(prefix, th.Accent, false, false, false) +
		tuiStyle(mark, markColor, false, false, false) + " " +
		tuiStyle(padRightDisplay(displayName, nameCol), th.Text.Primary, false, false, false) +
		tuiStyle(padRightDisplay(typeLabel, typeCol), th.Text.Secondary, false, false, false) + "  " +
		tuiStyle(strings.Join(meta, " · "), th.Text.Secondary, false, false, true)
	return []string{line}
}

// renderDetailRow 渲染市场/错误等两行条目：名字与选中指针，下一行详情与来源。
func (b *PluginsBrowser) renderDetailRow(row ListRow, selected bool, check string, th theme.Theme) []string {
	prefix := "  "
	if selected {
		prefix = "> "
	}
	mark := " "
	if row.Installed {
		mark = check
	}
	first := prefix + mark + " " + row.Name
	var lines []string
	if selected {
		lines = append(lines, ScreenBlock(first, b.frameColumns()))
	} else {
		lines = append(lines, tuiStyle(prefix, th.Accent, false, false, false)+
			tuiStyle(mark, th.Status.Success, false, false, false)+" "+
			tuiStyle(row.Name, th.Text.Primary, false, false, false))
	}
	if row.Detail != "" {
		detail := "    " + row.Detail
		if selected {
			lines = append(lines, ScreenBlock(detail, b.frameColumns()))
		} else {
			lines = append(lines, tuiStyle(detail, th.Text.Secondary, false, false, true))
		}
	}
	if row.SourceLine != "" {
		source := "      " + row.SourceLine
		lines = append(lines, tuiStyle(source, th.Text.Secondary, false, false, true))
	}
	return lines
}
