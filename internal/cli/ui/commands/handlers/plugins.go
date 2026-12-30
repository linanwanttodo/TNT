// /plugins 处理器：安装、卸载、启停、搜索插件，转接 marketplace 子命令与插件浏览器；
// 与 `tnt plugin` 共用同一执行器，解析、信任门与输出文案不会在两个入口间漂移。
//
// 来源：extensions/cli/src/ui/commands/handlers/plugins.ts
package handlers

import (
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PluginCommandOutcome 是一次插件命令的结果，供斜杠处理器与 argv 子命令共用。
type PluginCommandOutcome struct {
	Output             string
	OK                 bool
	OpenPluginsBrowser bool
}

// PluginCommandOptions 是插件命令的可选参数。
type PluginCommandOptions struct {
	// Confirm 是安装时的交互确认（有自由终端的宿主提供）；没有时安装停在
	// 来源披露，等待带 --yes 重跑。
	Confirm func(disclosure string) (bool, error)
}

// ensureDefaultMarketplaceFn 是测试缝（TS 测试 mock 了 discover.ensureDefaultMarketplace）。
var ensureDefaultMarketplaceFn = plugins.EnsureDefaultMarketplace

func splitPluginReference(reference string) (name, marketplace string) {
	at := strings.LastIndex(reference, "@")
	if at <= 0 {
		return reference, ""
	}
	return reference[:at], reference[at+1:]
}

// resolveMarketplace 解析裸插件名属于哪个市场：只有一个已知市场时才无歧义，
// 否则请用户写清市场名而不是猜。
func resolveMarketplace(name, explicit string) (marketplace, problem string) {
	if explicit != "" {
		return explicit, ""
	}
	known, _ := plugins.LoadKnownMarketplaces()
	registered := make([]string, 0, len(known))
	for market := range known {
		registered = append(registered, market)
	}
	sort.Strings(registered)
	if len(registered) == 1 {
		return registered[0], ""
	}
	if len(registered) == 0 {
		return "", i18n.T("plugin.needMarketplace", nil)
	}
	return "", i18n.T("plugin.chooseMarketplace", map[string]any{
		"list": strings.Join(registered, ", "),
		"name": name,
	})
}

// defaultPluginInstallDeps 把市场依赖适配成安装器依赖（与 core/plugins 内的
// pluginInstallDepsFromMarketplace 同形；那边未导出）。
func defaultPluginInstallDeps() plugins.PluginInstallDeps {
	market := plugins.CreateDefaultDeps()
	var run func(file string, args []string, options plugins.PluginCommandOptions) (plugins.PluginCommandResult, error)
	if market.Run != nil {
		run = func(file string, args []string, options plugins.PluginCommandOptions) (plugins.PluginCommandResult, error) {
			result, err := market.Run(file, args, plugins.CommandOptions{Cwd: options.Cwd, Env: options.Env})
			return plugins.PluginCommandResult{Code: result.Code, Stdout: result.Stdout, Stderr: result.Stderr}, err
		}
	}
	var fetchArchive func(rawURL string) (*http.Response, error)
	if market.FetchArchive != nil {
		fetchArchive = func(rawURL string) (*http.Response, error) {
			return market.FetchArchive(rawURL, &util.HTTPRequestInit{})
		}
	}
	return plugins.PluginInstallDeps{
		Run:                    run,
		FetchJson:              market.FetchJSON,
		FetchArchive:           fetchArchive,
		GitAvailable:           market.GitAvailable,
		SSHConfiguredForGitHub: market.SSHConfiguredForGitHub,
	}
}

func currentCwd() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return cwd
}

func handlePluginInstall(reference string, confirmed bool, options PluginCommandOptions) PluginCommandOutcome {
	if reference == "" {
		return PluginCommandOutcome{Output: i18n.T("plugin.installUsage", nil), OK: false}
	}
	name, marketplace := splitPluginReference(reference)
	// 没有任何已注册市场时，裸安装自动加入官方目录，而不是在"先加市场"处死路。
	knownBefore, _ := plugins.LoadKnownMarketplaces()
	if marketplace != plugins.BuiltinMarketplaceName && len(knownBefore) == 0 {
		ensured, err := ensureDefaultMarketplaceFn()
		if err != nil {
			return PluginCommandOutcome{Output: err.Error(), OK: false}
		}
		if !ensured.Registered {
			return PluginCommandOutcome{Output: ensured.Message, OK: false}
		}
	}
	resolvedMarketplace, problem := resolveMarketplace(name, marketplace)
	if resolvedMarketplace == "" {
		if problem == "" {
			problem = i18n.T("plugin.noMarketplace", nil)
		}
		return PluginCommandOutcome{Output: problem, OK: false}
	}

	// 信任门：在获取任何代码前披露来源，只在明确确认（--yes 或宿主交互确认）后安装。
	source, err := plugins.DescribePluginInstallSource(resolvedMarketplace, name)
	if err != nil {
		return PluginCommandOutcome{
			Output: i18n.T("plugin.installFailed", map[string]any{"reference": reference, "message": err.Error()}),
			OK:     false,
		}
	}
	disclosureLines := []string{i18n.T("plugin.installSource", map[string]any{
		"id":                source.ID,
		"marketplace":       source.Marketplace,
		"marketplaceSource": source.MarketplaceSource,
		"pluginSource":      source.PluginSource,
	})}
	for _, dependency := range source.DependencySources {
		cross := ""
		if dependency.CrossMarketplace {
			cross = i18n.T("plugin.dependencyCrossMarketplace", nil)
		}
		disclosureLines = append(disclosureLines, i18n.T("plugin.dependencySource", map[string]any{
			"id":                dependency.ID,
			"marketplace":       dependency.Marketplace,
			"marketplaceSource": dependency.MarketplaceSource,
			"pluginSource":      dependency.PluginSource,
			"cross":             cross,
		}))
	}
	disclosure := strings.Join(disclosureLines, "\n")
	if !confirmed {
		if options.Confirm == nil {
			return PluginCommandOutcome{
				Output: disclosure + "\n" + i18n.T("plugin.installConfirmHint", map[string]any{"reference": reference}),
				OK:     false,
			}
		}
		accepted, confirmErr := options.Confirm(disclosure)
		if confirmErr != nil {
			return PluginCommandOutcome{
				Output: i18n.T("plugin.installFailed", map[string]any{"reference": reference, "message": confirmErr.Error()}),
				OK:     false,
			}
		}
		if !accepted {
			return PluginCommandOutcome{Output: i18n.T("plugin.installDeclined", nil), OK: false}
		}
	}

	plan, err := plugins.InstallPluginWithDependencies(resolvedMarketplace, name, defaultPluginInstallDeps())
	if err != nil {
		return PluginCommandOutcome{
			Output: i18n.T("plugin.installFailed", map[string]any{"reference": reference, "message": err.Error()}),
			OK:     false,
		}
	}
	installed := plan.Installed[len(plan.Installed)-1]
	sha := ""
	if installed.GitCommitSha != "" {
		commit := installed.GitCommitSha
		if len(commit) > 8 {
			commit = commit[:8]
		}
		sha = " at " + commit
	}
	installedKey := "plugin.installed"
	if installed.Reused {
		installedKey = "plugin.alreadyInstalled"
	}
	lines := []string{
		disclosure,
		i18n.T(installedKey, map[string]any{"id": installed.ID, "version": installed.Version}) + sha,
		"  " + installed.InstallPath,
	}
	dependencies := plan.Installed[:len(plan.Installed)-1]
	if len(dependencies) > 0 {
		ids := make([]string, 0, len(dependencies))
		for _, entry := range dependencies {
			ids = append(ids, entry.ID)
		}
		lines = append(lines, i18n.T("plugin.dependenciesInstalled", map[string]any{"list": strings.Join(ids, ", ")}))
	}
	return PluginCommandOutcome{Output: strings.Join(lines, "\n"), OK: true}
}

func handlePluginUninstall(reference string) PluginCommandOutcome {
	if reference == "" {
		return PluginCommandOutcome{Output: i18n.T("plugin.uninstallUsage", nil), OK: false}
	}
	name, marketplace := splitPluginReference(reference)
	resolvedMarketplace, problem := resolveMarketplace(name, marketplace)
	if resolvedMarketplace == "" {
		if problem == "" {
			problem = i18n.T("plugin.noMarketplace", nil)
		}
		return PluginCommandOutcome{Output: problem, OK: false}
	}
	id := name + "@" + resolvedMarketplace
	removed := plugins.UninstallPlugin(id)
	key := "plugin.uninstallMissing"
	if removed > 0 {
		key = "plugin.uninstallDone"
	}
	return PluginCommandOutcome{Output: i18n.T(key, map[string]any{"id": id}), OK: removed > 0}
}

// handlePluginUpdate 刷新插件所在市场后重装，和浏览器详情页的更新动作一致。
func handlePluginUpdate(reference string) PluginCommandOutcome {
	if reference == "" {
		return PluginCommandOutcome{Output: i18n.T("plugin.updateUsage", nil), OK: false}
	}
	name, marketplace := splitPluginReference(reference)
	resolvedMarketplace, problem := resolveMarketplace(name, marketplace)
	if resolvedMarketplace == "" {
		if problem == "" {
			problem = i18n.T("plugin.noMarketplace", nil)
		}
		return PluginCommandOutcome{Output: problem, OK: false}
	}
	id := name + "@" + resolvedMarketplace
	updatePlugins := false
	if _, err := plugins.RefreshMarketplace(resolvedMarketplace, plugins.CreateDefaultDeps(), plugins.RefreshOptions{UpdatePlugins: &updatePlugins}); err != nil {
		return PluginCommandOutcome{
			Output: i18n.T("plugins.browser.updateFailed", map[string]any{"id": id, "message": err.Error()}),
			OK:     false,
		}
	}
	plan, err := plugins.InstallPluginWithDependencies(resolvedMarketplace, name, defaultPluginInstallDeps())
	if err != nil {
		return PluginCommandOutcome{
			Output: i18n.T("plugins.browser.updateFailed", map[string]any{"id": id, "message": err.Error()}),
			OK:     false,
		}
	}
	updated := plan.Installed[len(plan.Installed)-1]
	return PluginCommandOutcome{
		Output: i18n.T("plugins.browser.updated", map[string]any{"id": updated.ID, "version": updated.Version}),
		OK:     true,
	}
}

func handlePluginSetEnabled(reference string, enabled bool) PluginCommandOutcome {
	if reference == "" {
		key := "plugin.disableUsage"
		if enabled {
			key = "plugin.enableUsage"
		}
		return PluginCommandOutcome{Output: i18n.T(key, nil), OK: false}
	}
	snapshot, err := plugins.SetPluginEnabled(reference, enabled, currentCwd())
	if err != nil {
		return PluginCommandOutcome{
			Output: i18n.T("plugin.enableFailed", map[string]any{"name": reference, "message": err.Error()}),
			OK:     false,
		}
	}
	name := reference
	for _, plugin := range snapshot.Plugins {
		if plugin.Name == reference || plugin.ID == reference {
			name = plugin.ID
			break
		}
	}
	key := "plugin.disabledDone"
	if enabled {
		key = "plugin.enabledDone"
	}
	return PluginCommandOutcome{Output: i18n.T(key, map[string]any{"name": name}), OK: true}
}

// handlePluginSearch 在所有已注册目录上做关键词过滤。
func handlePluginSearch(keyword string) PluginCommandOutcome {
	ensured, err := ensureDefaultMarketplaceFn()
	if err != nil {
		return PluginCommandOutcome{Output: err.Error(), OK: false}
	}
	notes := []string{}
	if ensured.Registered {
		notes = append(notes, cmdDim(ensured.Message))
	}
	catalogs, _ := plugins.LoadMarketplaceCatalogs()
	matches := plugins.SearchCatalogPlugins(catalogs, keyword)
	if len(matches) == 0 {
		out := append(append([]string{}, notes...), i18n.T("plugin.searchNoMatches", nil))
		return PluginCommandOutcome{Output: strings.Join(out, "\n"), OK: true}
	}
	limit := len(matches)
	if limit > 30 {
		limit = 30
	}
	lines := make([]string, 0, limit)
	for _, match := range matches[:limit] {
		category := ""
		if match.Plugin.Category != "" {
			category = " [" + match.Plugin.Category + "]"
		}
		lines = append(lines, "  "+cmdCyan(match.Plugin.Name)+cmdDim("@"+match.Marketplace)+category+" - "+match.Plugin.Description)
	}
	more := ""
	if len(matches) > 30 {
		more = cmdDim("\n" + i18n.T("plugin.searchTruncated", nil))
	}
	out := append(append([]string{}, notes...), i18n.T("plugin.searchHeader", map[string]any{"count": len(matches)}))
	out = append(out, lines...)
	return PluginCommandOutcome{Output: strings.Join(out, "\n") + more, OK: true}
}

// listInstalledPlugins 输出已安装插件列表文本：终端用它打开浏览器，没有浏览器的
// 界面（headless、serve）读同一段文本，两者不会对已安装内容产生分歧。
func listInstalledPlugins() PluginCommandOutcome {
	snapshot, _ := plugins.ListInstalledPlugins(currentCwd())
	installed := snapshot.Plugins
	known, _ := plugins.LoadKnownMarketplaces()
	marketplaces := len(known)

	if len(installed) == 0 {
		lines := []string{
			i18n.T("plugin.none", nil),
			i18n.T("plugin.addMarketplaceHint", nil),
			i18n.T("plugin.installHint", nil),
			i18n.T("plugin.placeHint", nil),
		}
		if marketplaces > 0 {
			lines = append(lines, i18n.T("plugin.marketplacesRegistered", map[string]any{"count": marketplaces}))
		}
		return PluginCommandOutcome{Output: cmdDim(strings.Join(lines, "\n")), OK: true}
	}

	lines := make([]string, 0, len(installed))
	for _, plugin := range installed {
		note := ""
		if plugin.ID != plugin.Name {
			note = " (" + plugin.ID + ")"
		}
		desc := ""
		if plugin.Description != "" {
			desc = " - " + plugin.Description
		}
		state := cmdYellow(i18n.T("plugin.stateDisabled", nil))
		if plugin.Enabled {
			state = cmdGreen(i18n.T("plugin.stateEnabled", nil))
		}
		lines = append(lines, "  "+cmdCyan(plugin.Name)+cmdDim(note)+" ["+state+"]"+desc)
	}

	out := []string{
		cmdBold(i18n.T("plugin.installedHeader", map[string]any{"count": len(installed)})),
		"",
	}
	out = append(out, lines...)
	out = append(out,
		"",
		cmdDim(i18n.T("plugin.marketplacesRegistered", map[string]any{"count": marketplaces})),
		"",
		cmdDim(i18n.T("plugin.usageHint", nil)),
	)
	return PluginCommandOutcome{Output: strings.Join(out, "\n"), OK: true}
}

// normalizePluginAction 接受与参考客户端一致的短名和别名。
func normalizePluginAction(action string) string {
	switch action {
	case "i":
		return "install"
	case "remove":
		return "uninstall"
	case "u":
		return "update"
	case "market", "plugins":
		return "marketplace"
	}
	return action
}

// RunPluginCommand 执行一次插件命令，哪个界面调用都落到这里；参数里任意位置的
// `--yes`/`-y` 是显式安装确认。
func RunPluginCommand(args []string, options PluginCommandOptions) PluginCommandOutcome {
	confirmed := containsArg(args, "--yes") || containsArg(args, "-y")
	rest := make([]string, 0, len(args))
	for _, arg := range args {
		if arg != "--yes" && arg != "-y" {
			rest = append(rest, arg)
		}
	}

	first := ""
	if len(rest) > 0 {
		first = normalizePluginAction(rest[0])
		rest[0] = first
	}
	switch first {
	case "marketplace":
		result, err := plugins.RunMarketplaceCommand(rest[1:])
		if err != nil {
			if result.Output != "" {
				return PluginCommandOutcome{Output: result.Output, OK: false}
			}
			return PluginCommandOutcome{Output: err.Error(), OK: false}
		}
		return PluginCommandOutcome{Output: result.Output, OK: true}
	case "install":
		reference := ""
		if len(rest) > 1 {
			reference = rest[1]
		}
		return handlePluginInstall(reference, confirmed, options)
	case "uninstall":
		reference := ""
		if len(rest) > 1 {
			reference = rest[1]
		}
		return handlePluginUninstall(reference)
	case "update":
		reference := ""
		if len(rest) > 1 {
			reference = rest[1]
		}
		return handlePluginUpdate(reference)
	case "enable":
		reference := ""
		if len(rest) > 1 {
			reference = rest[1]
		}
		return handlePluginSetEnabled(reference, true)
	case "disable":
		reference := ""
		if len(rest) > 1 {
			reference = rest[1]
		}
		return handlePluginSetEnabled(reference, false)
	case "search":
		return handlePluginSearch(strings.Join(rest[1:], " "))
	case "list":
		return listInstalledPlugins()
	}

	// 没有可识别的子命令：裸调用打开浏览器（参考客户端语义），文本模式仍可通过
	// 子命令到达；没有浏览器的界面拿到的文本在结果里同时携带。
	if len(rest) == 0 {
		outcome := listInstalledPlugins()
		outcome.OpenPluginsBrowser = true
		return outcome
	}

	// 不可识别的子命令打印列表而不是失败：参考客户端把裸调用当作"给我看插件"。
	return listInstalledPlugins()
}

// HandlePlugins 处理 /plugins 斜杠命令。
func HandlePlugins(args []string) SlashCommandResult {
	outcome := RunPluginCommand(args, PluginCommandOptions{})
	return SlashCommandResult{
		Output:             outcome.Output,
		OpenPluginsBrowser: outcome.OpenPluginsBrowser,
	}
}
