// 插件浏览器的操作：安装、更新、启用/禁用、卸载、刷新与市场增删。
//
// The plugin operations the browser runs. Kept beside the view rather than in
// it so a failed install, update, toggle or uninstall leaves the same details
// screen in place with its error attached to that plugin.
//
// TS 版是 React hook（usePluginActions）；Go 侧是带锁的状态对象。
//
// 来源：extensions/cli/src/ui/pluginsBrowserActions.ts
package ui

import (
	"net/http"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreplugins "github.com/linanwanttodo/TNT/internal/core/plugins"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PluginBrowserStatus 是一次操作的顶部状态行。
type PluginBrowserStatus struct {
	Message string
	Error   bool
}

// BrowserStatus 是 PluginBrowserStatus 的短别名。
type BrowserStatus = PluginBrowserStatus

// PluginActions 持有插件浏览器的操作状态与回调。
type PluginActions struct {
	mu             sync.Mutex
	Busy           string
	Status         *PluginBrowserStatus
	Errors         map[string]string
	reloadCatalogs func()
	bumpInstalled  func()
}

// NewPluginActions 创建操作状态对象（对应 TS 的 usePluginActions）。
func NewPluginActions(reloadCatalogs, bumpInstalled func()) *PluginActions {
	return &PluginActions{
		Errors:         map[string]string{},
		reloadCatalogs: reloadCatalogs,
		bumpInstalled:  bumpInstalled,
	}
}

func (a *PluginActions) setBusy(id string) {
	a.mu.Lock()
	a.Busy = id
	a.mu.Unlock()
}

func (a *PluginActions) clearBusy() {
	a.mu.Lock()
	a.Busy = ""
	a.mu.Unlock()
}

func (a *PluginActions) clearError(id string) {
	a.mu.Lock()
	delete(a.Errors, id)
	a.mu.Unlock()
}

func (a *PluginActions) fail(id, message, summary string) {
	a.mu.Lock()
	a.Errors[id] = message
	a.Status = &PluginBrowserStatus{Message: summary, Error: true}
	a.mu.Unlock()
}

func (a *PluginActions) succeed(message string) {
	a.mu.Lock()
	a.Status = &PluginBrowserStatus{Message: message}
	a.mu.Unlock()
}

func (a *PluginActions) bump() {
	if a.bumpInstalled != nil {
		a.bumpInstalled()
	}
}

func (a *PluginActions) reload() {
	if a.reloadCatalogs != nil {
		a.reloadCatalogs()
	}
}

// defaultPluginInstallDeps 把市场依赖适配成安装器依赖（与 core/plugins 内部适配一致）。
func defaultPluginInstallDeps() coreplugins.PluginInstallDeps {
	deps := coreplugins.CreateDefaultDeps()
	var run func(file string, args []string, options coreplugins.PluginCommandOptions) (coreplugins.PluginCommandResult, error)
	if deps.Run != nil {
		run = func(file string, args []string, options coreplugins.PluginCommandOptions) (coreplugins.PluginCommandResult, error) {
			result, err := deps.Run(file, args, coreplugins.CommandOptions{Cwd: options.Cwd, Env: options.Env})
			return coreplugins.PluginCommandResult{Code: result.Code, Stdout: result.Stdout, Stderr: result.Stderr}, err
		}
	}
	var fetchArchive func(rawURL string) (*http.Response, error)
	if deps.FetchArchive != nil {
		fetchArchive = func(rawURL string) (*http.Response, error) {
			return deps.FetchArchive(rawURL, &util.HTTPRequestInit{})
		}
	}
	return coreplugins.PluginInstallDeps{
		Run:                    run,
		FetchJson:              deps.FetchJSON,
		FetchArchive:           fetchArchive,
		GitAvailable:           deps.GitAvailable,
		SSHConfiguredForGitHub: deps.SSHConfiguredForGitHub,
	}
}

func boolPointerFalse() *bool {
	value := false
	return &value
}

// InstallAt 安装一个插件（连同依赖）。
func (a *PluginActions) InstallAt(name, marketplace string) {
	id := name + "@" + marketplace
	if marketplace == "" {
		message := i18n.T("plugin.noMarketplace", nil)
		a.fail(id, message, message)
		return
	}
	a.setBusy(id)
	a.clearError(id)
	a.succeed(i18n.T("plugins.browser.installing", map[string]any{"id": id}))
	plan, err := coreplugins.InstallPluginWithDependencies(marketplace, name, defaultPluginInstallDeps())
	if err != nil {
		a.fail(id, err.Error(), i18n.T("plugin.installFailed", map[string]any{"reference": id, "message": err.Error()}))
		a.clearBusy()
		return
	}
	installed := plan.Installed[len(plan.Installed)-1]
	a.bump()
	a.succeed(i18n.T("plugin.installed", map[string]any{"id": installed.ID, "version": installed.Version}))
	a.clearBusy()
}

// UpdateAt 刷新市场并重装插件以更新。
func (a *PluginActions) UpdateAt(name, marketplace string) {
	id := name + "@" + marketplace
	if marketplace == "" {
		message := i18n.T("plugin.noMarketplace", nil)
		a.fail(id, message, message)
		return
	}
	a.setBusy(id)
	a.clearError(id)
	a.succeed(i18n.T("plugins.browser.updating", map[string]any{"id": id}))
	deps := coreplugins.CreateDefaultDeps()
	if _, err := coreplugins.RefreshMarketplace(marketplace, deps, coreplugins.RefreshOptions{UpdatePlugins: boolPointerFalse()}); err != nil {
		a.fail(id, err.Error(), i18n.T("plugins.browser.updateFailed", map[string]any{"id": id, "message": err.Error()}))
		a.clearBusy()
		return
	}
	plan, err := coreplugins.InstallPluginWithDependencies(marketplace, name, defaultPluginInstallDeps())
	if err != nil {
		a.fail(id, err.Error(), i18n.T("plugins.browser.updateFailed", map[string]any{"id": id, "message": err.Error()}))
		a.clearBusy()
		return
	}
	installed := plan.Installed[len(plan.Installed)-1]
	a.reload()
	a.bump()
	a.succeed(i18n.T("plugins.browser.updated", map[string]any{"id": installed.ID, "version": installed.Version}))
	a.clearBusy()
}

// ToggleAt 切换插件启用状态。
func (a *PluginActions) ToggleAt(id string, enabled bool) {
	a.setBusy(id)
	a.clearError(id)
	if _, err := coreplugins.SetPluginEnabled(id, !enabled, ""); err != nil {
		message := err.Error()
		key := "plugins.browser.enableFailed"
		if enabled {
			key = "plugins.browser.disableFailed"
		}
		a.fail(id, message, i18n.T(key, map[string]any{"id": id, "message": message}))
		a.clearBusy()
		return
	}
	a.bump()
	key := "plugins.browser.enableDone"
	if enabled {
		key = "plugins.browser.disableDone"
	}
	a.succeed(i18n.T(key, map[string]any{"id": id}))
	a.clearBusy()
}

// UninstallAt 卸载插件。
func (a *PluginActions) UninstallAt(id string) {
	a.setBusy(id)
	a.clearError(id)
	removed := coreplugins.UninstallPlugin(id)
	a.bump()
	key := "plugin.uninstallMissing"
	if removed > 0 {
		key = "plugin.uninstallDone"
	}
	message := i18n.T(key, map[string]any{"id": id})
	a.mu.Lock()
	a.Status = &PluginBrowserStatus{Message: message, Error: removed == 0}
	a.mu.Unlock()
	a.clearBusy()
}

// RefreshMarketplaceRow 刷新一个市场并重新加载目录。
func (a *PluginActions) RefreshMarketplaceRow(row ListRow) {
	a.setBusy(row.Key)
	if _, err := coreplugins.RefreshMarketplace(row.Name, coreplugins.CreateDefaultDeps(), coreplugins.RefreshOptions{UpdatePlugins: boolPointerFalse()}); err != nil {
		a.mu.Lock()
		a.Status = &PluginBrowserStatus{Message: err.Error(), Error: true}
		a.mu.Unlock()
		a.clearBusy()
		return
	}
	a.reload()
	a.bump()
	a.succeed(i18n.T("plugins.browser.refreshed", map[string]any{"name": row.Name}))
	a.clearBusy()
}

// AddMarketplaceSource 注册新的市场来源；被拒绝或失败时返回 false。
func (a *PluginActions) AddMarketplaceSource(source string) bool {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return false
	}
	a.setBusy("marketplace:add")
	parsed, err := coreplugins.ParseMarketplaceSource(trimmed)
	if err != nil {
		message := err.Error()
		a.fail("marketplace:add", message, i18n.T("plugins.browser.marketplaceAddFailed", map[string]any{"message": message}))
		a.clearBusy()
		return false
	}
	name := coreplugins.SuggestedMarketplaceName(trimmed)
	result, err := coreplugins.AddMarketplace(name, parsed, coreplugins.CreateDefaultDeps(), "")
	if err != nil {
		message := err.Error()
		a.fail("marketplace:add", message, i18n.T("plugins.browser.marketplaceAddFailed", map[string]any{"message": message}))
		a.clearBusy()
		return false
	}
	a.reload()
	a.bump()
	a.succeed(i18n.T("plugins.browser.marketplaceAdded", map[string]any{"name": name, "count": len(result.Manifest.Plugins)}))
	a.clearBusy()
	return true
}

// RemoveMarketplaceRow 从注册表移除一个市场。
func (a *PluginActions) RemoveMarketplaceRow(row ListRow) {
	removed, err := coreplugins.ForgetMarketplace(row.Name)
	if err != nil {
		message := err.Error()
		a.fail(row.Key, message, i18n.T("plugins.browser.marketplaceRemoveFailed", map[string]any{"name": row.Name, "message": message}))
		return
	}
	if removed == nil {
		message := i18n.T("plugins.browser.marketplaceNotRegistered", map[string]any{"name": row.Name})
		a.fail(row.Key, message, message)
		return
	}
	a.reload()
	a.bump()
	a.succeed(i18n.T("plugins.browser.marketplaceRemoved", map[string]any{"name": row.Name}))
}
