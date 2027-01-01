// 单个插件的详情视图：自身元数据、将要贡献的组件、可用操作提示与操作结果。
// TS 版是 Ink 组件；Go 版按同样行文渲染成纯文本行，操作状态由调用方持有。
//
// 来源：extensions/cli/src/ui/PluginDetailsView.tsx
package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreplugins "github.com/linanwanttodo/TNT/internal/core/plugins"
)

// PluginDetailsViewProps 是详情视图的属性，与 TS 的 PluginDetailsViewProps 对应。
type PluginDetailsViewProps struct {
	Target    PluginDetailTarget
	Installed *PluginInstalledEntry
	Entry     *coreplugins.MarketplacePluginEntry
	UpdateTo  *string
	Busy      string
	Error     string
	Status    *PluginBrowserStatus
}

// PluginDetailsView 渲染一个插件的详情。
type PluginDetailsView struct {
	Props PluginDetailsViewProps
	// HintIndex/HintSpans 记录操作提示所在行与各操作片段，供鼠标点击命中。
	HintIndex int
	HintSpans []pluginHintSpan
}

// pluginHintSpan 是操作提示里一个可点击片段的横向区间（0 起显示列）与动作名。
type pluginHintSpan struct {
	start, end int
	action     string
}

func pluginComponentsLines(components *coreplugins.PluginComponents) []string {
	if components == nil {
		return []string{"  " + i18n.T("plugins.browser.componentsUnknown", nil)}
	}
	if !coreplugins.HasComponents(*components) {
		return []string{"  " + i18n.T("plugins.browser.noComponents", nil)}
	}
	lines := make([]string, 0, 5)
	add := func(values []string, key string) {
		if len(values) == 0 {
			return
		}
		lines = append(lines, "  "+i18n.T(key, map[string]any{"list": strings.Join(values, ", ")}))
	}
	add(components.Commands, "plugins.browser.componentCommands")
	add(components.Agents, "plugins.browser.componentAgents")
	add(components.Skills, "plugins.browser.componentSkills")
	add(components.Hooks, "plugins.browser.componentHooks")
	add(components.McpServers, "plugins.browser.componentMcp")
	return lines
}

func pluginActionHints(installed *PluginInstalledEntry, updateTo *string) (string, []pluginHintSpan) {
	labels := make([]string, 0, 5)
	actions := make([]string, 0, 5)
	add := func(label, action string) {
		labels = append(labels, label)
		actions = append(actions, action)
	}
	if installed == nil {
		add(i18n.T("plugins.browser.actionInstall", nil), "install")
	}
	if updateTo != nil {
		add(i18n.T("plugins.browser.actionUpdate", nil), "update")
	}
	if installed != nil {
		key := "plugins.browser.actionDisable"
		if !installed.Enabled {
			key = "plugins.browser.actionEnable"
		}
		add(i18n.T(key, nil), "toggle")
		add(i18n.T("plugins.browser.actionUninstall", nil), "uninstall")
	}
	add(i18n.T("plugins.browser.actionBack", nil), "back")
	const separator = " · "
	spans := make([]pluginHintSpan, 0, len(labels))
	offset := 0
	for index, label := range labels {
		width := ansi.StringWidth(label)
		spans = append(spans, pluginHintSpan{start: offset, end: offset + width, action: actions[index]})
		offset += width
		if index < len(labels)-1 {
			offset += ansi.StringWidth(separator)
		}
	}
	return strings.Join(labels, separator), spans
}

// View 渲染详情视图文本。
func (d *PluginDetailsView) View() string {
	p := d.Props
	th := tuiTheme()
	id := p.Target.Name + "@" + p.Target.Marketplace
	if p.Installed != nil {
		id = p.Installed.Plugin.ID
	}
	var components *coreplugins.PluginComponents
	if p.Installed != nil {
		computed := coreplugins.ComponentsFor(p.Installed.Plugin)
		components = &computed
	}
	kind := lo18DetailStatusKind(p.Installed, id, p.Busy, p.Error, p.UpdateTo)

	version := ""
	if p.Installed != nil {
		version = p.Installed.Version
	}
	if version == "" && p.Entry != nil {
		version = p.Entry.Version
	}
	author := ""
	if p.Entry != nil && p.Entry.Author != nil {
		author = p.Entry.Author.Name
	}
	if author == "" && p.Installed != nil && p.Installed.Plugin.Manifest.Author != nil {
		author = p.Installed.Plugin.Manifest.Author.Name
	}
	source := ""
	if p.Entry != nil {
		source = lo18DescribeSource(&p.Entry.Source)
	}
	description := ""
	if p.Installed != nil && p.Installed.Plugin.Description != "" {
		description = p.Installed.Plugin.Description
	} else if p.Entry != nil {
		description = p.Entry.Description
	}

	unknown := i18n.T("plugins.browser.unknown", nil)
	name := p.Target.Name
	if p.Target.Marketplace != "" {
		name += "@" + p.Target.Marketplace
	}
	versionText := version
	if versionText == "" {
		versionText = unknown
	}
	authorText := author
	if authorText == "" {
		authorText = unknown
	}
	marketplaceText := p.Target.Marketplace
	if marketplaceText == "" {
		marketplaceText = unknown
	}
	sourceText := source
	if sourceText == "" {
		sourceText = unknown
	}

	lines := []string{
		tuiStyle(name, th.Accent, true, false, false),
		tuiStyle(i18n.T("plugins.browser.version", map[string]any{"version": versionText}), th.Text.Primary, false, false, false),
		tuiStyle(i18n.T("plugins.browser.detailsStatus", map[string]any{"status": lo18StatusLabel(kind)}), pluginStatusColor(kind, th), false, false, false),
	}
	if description != "" {
		lines = append(lines, tuiStyle(description, th.Text.Primary, false, false, false))
	}
	if p.UpdateTo != nil {
		from := versionText
		lines = append(lines, tuiStyle(i18n.T("plugins.browser.updateLine", map[string]any{"from": from, "to": *p.UpdateTo}), th.Accent, false, false, false))
	}
	lines = append(lines,
		tuiStyle(i18n.T("plugins.browser.author", map[string]any{"author": authorText}), th.Text.Secondary, false, false, false),
		tuiStyle(i18n.T("plugins.browser.marketplace", map[string]any{"marketplace": marketplaceText}), th.Text.Secondary, false, false, false),
		tuiStyle(i18n.T("plugins.browser.source", map[string]any{"source": sourceText}), th.Text.Secondary, false, false, false),
	)
	if p.Entry != nil && len(p.Entry.ComponentTypes) > 0 {
		lines = append(lines, tuiStyle(i18n.T("plugins.browser.declaredComponents", map[string]any{"list": strings.Join(p.Entry.ComponentTypes, ", ")}), th.Text.Secondary, false, false, false))
	}
	if p.Entry != nil && len(p.Entry.Dependencies) > 0 {
		lines = append(lines, tuiStyle(i18n.T("plugins.browser.dependencies", map[string]any{"list": strings.Join(p.Entry.Dependencies, ", ")}), th.Text.Secondary, false, false, false))
	}
	lines = append(lines, "", tuiStyle(i18n.T("plugins.browser.willInstall", nil), th.Text.Secondary, false, false, true))
	for _, line := range pluginComponentsLines(components) {
		lines = append(lines, tuiStyle(line, th.Text.Primary, false, false, false))
	}
	if p.Installed != nil {
		if estimate := coreplugins.EstimatePluginTokens(p.Installed.Plugin); estimate != nil {
			lines = append(lines, tuiStyle("  "+i18n.T("plugins.browser.tokenEstimate", map[string]any{
				"tokens": estimate.Tokens,
				"chars":  estimate.Chars,
			}), th.Text.Secondary, false, false, true))
		}
	}
	hintPlain, hintSpans := pluginActionHints(p.Installed, p.UpdateTo)
	d.HintSpans = hintSpans
	lines = append(lines, "")
	d.HintIndex = len(lines)
	lines = append(lines, tuiStyle(hintPlain, th.Text.Secondary, false, false, false))
	if p.Busy != "" {
		lines = append(lines, tuiStyle(i18n.T("plugins.browser.busy", map[string]any{"id": p.Busy}), th.Text.Secondary, false, false, true))
	}
	if p.Status != nil {
		statusColor := th.Status.Success
		if p.Status.Error {
			statusColor = th.Status.Error
		}
		lines = append(lines, tuiStyle(p.Status.Message, statusColor, false, false, false))
	}
	return strings.Join(lines, "\n")
}
