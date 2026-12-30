// 插件安装：从市场清单解析目标、暂存并在完整下载后原子换入缓存，
// 支持依赖顺序安装与失败回滚，以及卸载记录清理。
//
// 来源：core/plugins/pluginInstall.ts
package plugins

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// InstalledPlugin 是一次安装的结果。
type InstalledPlugin struct {
	ID            string `json:"id"`
	InstallPath   string `json:"installPath"`
	Version       string `json:"version"`
	GitCommitSha  string `json:"gitCommitSha,omitempty"`
	Reused        bool   `json:"reused"`
	TargetExisted bool   `json:"targetExisted,omitempty"`
}

// InstallPlan 是一次带依赖的安装结果。
type InstallPlan struct {
	ID        string            `json:"id"`
	Installed []InstalledPlugin `json:"installed"`
}

type instLoadTarget struct {
	record          *instMarketplaceRecord
	entry           instManifestEntry
	id              string
	version         string
	target          string
	installLocation string
}

func instLoadInstallTarget(marketplaceName, pluginName string) (*instLoadTarget, error) {
	record, ok := instGetMarketplaceRecord(marketplaceName)
	if !ok {
		return nil, newPluginInstallError(i18n.T("plugins.noMarketplace", map[string]any{"name": marketplaceName}))
	}
	if _, err := os.Stat(record.InstallLocation); err != nil {
		return nil, newPluginInstallError(i18n.T("plugins.marketplaceNotFetched", map[string]any{"name": marketplaceName}))
	}
	manifest, err := instReadManifestFile(record.InstallLocation)
	if err != nil {
		return nil, err
	}
	var found *instManifestEntry
	for i := range manifest.Plugins {
		if manifest.Plugins[i].Name == pluginName {
			found = &manifest.Plugins[i]
			break
		}
	}
	if found == nil {
		return nil, newPluginInstallError(i18n.T("plugins.marketplaceHasNoPlugin", map[string]any{"marketplace": marketplaceName, "plugin": pluginName}))
	}
	version := found.Version
	if version == "" {
		version = "0.0.0"
	}
	return &instLoadTarget{
		record:          record,
		entry:           *found,
		id:              pluginName + "@" + marketplaceName,
		version:         version,
		target:          InstallPathFor(marketplaceName, pluginName, version),
		installLocation: record.InstallLocation,
	}, nil
}

func instStagePluginSource(source ResolvedInstallSource, marketplaceName, pluginName, id, installLocation, target, staging string, deps PluginInstallDeps) (string, error) {
	gitCommitSha := ""
	if source.ZipSource != nil {
		if err := instInstallZipPlugin(source.ZipSource, staging, pluginName, deps); err != nil {
			return "", err
		}
	} else if source.Kind == "relative" {
		sourceDir, err := ResolveRelativeSource(MarketplaceRootOf(installLocation), source.Value, marketplaceName)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(staging), 0o755); err != nil {
			return "", err
		}
		if err := copyDirTree(sourceDir, staging); err != nil {
			return "", err
		}
	} else if source.Kind == "github" || source.Kind == "git" || source.Kind == "gitSubdir" {
		gitOK := deps.GitAvailable != nil && deps.GitAvailable()
		if !gitOK {
			return "", newPluginInstallError(i18n.T("plugins.needsGit", map[string]any{"id": id}))
		}
		var urls []string
		if source.Kind == "github" {
			var err error
			urls, err = GithubCloneUrls(deps, source.Value)
			if err != nil {
				return "", err
			}
		} else {
			urls = []string{source.Value}
		}
		cloneTarget := staging
		if source.SubPath != "" {
			cloneTarget = filepath.Join(filepath.Dir(target), filepath.Base(target)+".tmp-clone")
		}
		if _, err := EnsureGitCheckout(deps, urls, cloneTarget, source.Ref); err != nil {
			if source.SubPath != "" {
				_ = os.RemoveAll(cloneTarget)
			}
			return "", err
		}
		if source.SubPath != "" {
			inner, err := TakeSubdir(cloneTarget, source.SubPath, id)
			if err != nil {
				return "", err
			}
			if err := copyDirTree(inner, staging); err != nil {
				_ = os.RemoveAll(cloneTarget)
				return "", err
			}
			_ = os.RemoveAll(cloneTarget)
		} else {
			ReduceToDeclaredPluginSubdir(cloneTarget, staging, pluginName)
		}
		head, _ := instRunCommand(deps, "git", []string{"rev-parse", "HEAD"}, PluginCommandOptions{Cwd: staging, Env: map[string]string{}})
		if head.Code == 0 {
			gitCommitSha = trimWhitespace(head.Stdout)
		}
	} else {
		manifestPath, err := instUnpackNpm(deps, source.Value, staging)
		if err != nil {
			return "", err
		}
		packageDir := filepath.Dir(manifestPath)
		if filepath.Base(packageDir) == "package" {
			entries, err := os.ReadDir(packageDir)
			if err != nil {
				return "", err
			}
			for _, entry := range entries {
				if err := os.Rename(filepath.Join(packageDir, entry.Name()), filepath.Join(staging, entry.Name())); err != nil {
					return "", err
				}
			}
			_ = os.RemoveAll(packageDir)
		}
	}
	if _, err := os.Stat(staging); err != nil {
		return "", newPluginInstallError(i18n.T("plugins.sourceMissing", map[string]any{"source": source.Value, "marketplace": marketplaceName}))
	}
	return gitCommitSha, nil
}

func trimWhitespace(value string) string {
	for len(value) > 0 {
		first := value[0]
		if first == ' ' || first == '\t' || first == '\n' || first == '\r' {
			value = value[1:]
			continue
		}
		break
	}
	for len(value) > 0 {
		last := value[len(value)-1]
		if last == ' ' || last == '\t' || last == '\n' || last == '\r' {
			value = value[:len(value)-1]
			continue
		}
		break
	}
	return value
}

func instCommitStagedInstall(id, target, staging, backup, version string, targetExisted bool, gitCommitSha string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	_ = os.RemoveAll(backup)
	if targetExisted {
		if err := os.Rename(target, backup); err != nil {
			return err
		}
	}
	swapped := false
	restore := func(err error) error {
		if swapped {
			_ = os.RemoveAll(target)
			swapped = false
		}
		if targetExisted {
			if _, statErr := os.Stat(backup); statErr == nil {
				_ = os.Rename(backup, target)
			}
		}
		return err
	}
	if err := os.Rename(staging, target); err != nil {
		return restore(err)
	}
	swapped = true
	if err := instRecordPluginInstallation(id, instInstallationEntry{
		Scope:        "user",
		InstallPath:  target,
		Version:      version,
		InstalledAt:  time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		GitCommitSha: gitCommitSha,
	}); err != nil {
		return restore(err)
	}
	_ = os.RemoveAll(backup)
	return nil
}

// InstallPlugin 安装单个插件；已存在且缓存完整时直接复用。
func InstallPlugin(marketplaceName, pluginName string, deps PluginInstallDeps) (*InstalledPlugin, error) {
	target, err := instLoadInstallTarget(marketplaceName, pluginName)
	if err != nil {
		return nil, err
	}
	registry, err := instLoadInstalledPlugins()
	if err != nil {
		return nil, err
	}
	for _, candidate := range registry.Plugins[target.id] {
		if candidate.InstallPath == target.target {
			if _, statErr := os.Stat(target.target); statErr == nil {
				return &InstalledPlugin{
					ID:           target.id,
					InstallPath:  target.target,
					Version:      target.version,
					GitCommitSha: candidate.GitCommitSha,
					Reused:       true,
				}, nil
			}
		}
	}

	source, err := ResolveInstallSource(target.entry.Source)
	if err != nil {
		return nil, err
	}
	_, statErr := os.Stat(target.target)
	targetExisted := statErr == nil
	var priorRecords []instInstallationEntry
	if records, ok := registry.Plugins[target.id]; ok {
		priorRecords = make([]instInstallationEntry, len(records))
		copy(priorRecords, records)
	}
	stamp := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixMilli())
	staging := target.target + ".tmp-install-" + stamp
	backup := target.target + ".tmp-backup-" + stamp
	gitCommitSha := ""
	cleanup := func() {
		_ = os.RemoveAll(staging)
		_ = os.RemoveAll(backup)
		// 回滚只恢复本次尝试写过的记录，保留该 id 之前版本的记录。
		_ = instRestorePluginInstallations(target.id, priorRecords)
		instInvalidatePluginCache()
	}
	_ = os.RemoveAll(staging)
	gitCommitSha, err = instStagePluginSource(source, marketplaceName, pluginName, target.id, target.installLocation, target.target, staging, deps)
	if err != nil {
		cleanup()
		return nil, err
	}
	if err := instCommitStagedInstall(target.id, target.target, staging, backup, target.version, targetExisted, gitCommitSha); err != nil {
		cleanup()
		return nil, err
	}
	instInvalidatePluginCache()
	return &InstalledPlugin{
		ID:            target.id,
		InstallPath:   target.target,
		Version:       target.version,
		GitCommitSha:  gitCommitSha,
		Reused:        false,
		TargetExisted: targetExisted,
	}, nil
}

// instInvalidatePluginCache 通知加载器缓存失效。
// shortcut: 16.1 的 loader 尚未落盘，这里通过包级钩子留出接线点。
var instInvalidatePluginCache = func() {}

// init 把 16.1 的加载器缓存失效回调接到安装/卸载路径上。
func init() {
	instInvalidatePluginCache = InvalidatePluginCache
}

// SetPluginCacheInvalidatorHook 供 16.1 的插件加载器注册缓存失效回调。
func SetPluginCacheInvalidatorHook(hook func()) {
	if hook != nil {
		instInvalidatePluginCache = hook
	}
}

type instOrderStep struct {
	marketplace string
	name        string
	id          string
}

// InstallPluginWithDependencies 先安装依赖再安装插件；跨市场依赖必须被显式允许。
func InstallPluginWithDependencies(marketplaceName, pluginName string, deps PluginInstallDeps) (*InstallPlan, error) {
	visited := map[string]struct{}{}
	visiting := map[string]struct{}{}
	order := []instOrderStep{}

	manifestFor := func(marketplace string) (*instManifest, error) {
		record, ok := instGetMarketplaceRecord(marketplace)
		if !ok {
			return nil, newPluginInstallError(i18n.T("plugins.noMarketplace", map[string]any{"name": marketplace}))
		}
		if _, err := os.Stat(record.InstallLocation); err != nil {
			return nil, newPluginInstallError(i18n.T("plugins.marketplaceNotFetched", map[string]any{"name": marketplace}))
		}
		return instReadManifestFile(record.InstallLocation)
	}
	var visit func(marketplace, name string, path []string) error
	visit = func(marketplace, name string, path []string) error {
		id := name + "@" + marketplace
		if _, ok := visited[id]; ok {
			return nil
		}
		if _, ok := visiting[id]; ok {
			nextPath := append(append([]string{}, path...), id)
			return newPluginInstallError(i18n.T("plugins.dependencyCycle", map[string]any{"path": joinArrow(nextPath)}))
		}
		manifest, err := manifestFor(marketplace)
		if err != nil {
			return err
		}
		var found *instManifestEntry
		for i := range manifest.Plugins {
			if manifest.Plugins[i].Name == name {
				found = &manifest.Plugins[i]
				break
			}
		}
		if found == nil {
			return newPluginInstallError(i18n.T("plugins.marketplaceHasNoPlugin", map[string]any{"marketplace": marketplace, "plugin": name}))
		}
		visiting[id] = struct{}{}
		for _, reference := range found.Dependencies {
			depName, depMarketplace := ParseDependency(reference, marketplace)
			if depMarketplace != marketplace {
				allowed := false
				for _, candidate := range manifest.AllowCrossMarketplaceDependenciesOn {
					if candidate == depMarketplace {
						allowed = true
						break
					}
				}
				if !allowed {
					return newPluginInstallError(i18n.T("plugins.dependencyNotAllowed", map[string]any{
						"id": id, "reference": reference, "marketplace": marketplace, "target": depMarketplace,
					}))
				}
			}
			nextPath := append(append([]string{}, path...), id)
			if err := visit(depMarketplace, depName, nextPath); err != nil {
				return err
			}
		}
		delete(visiting, id)
		visited[id] = struct{}{}
		order = append(order, instOrderStep{marketplace: marketplace, name: name, id: id})
		return nil
	}
	if err := visit(marketplaceName, pluginName, nil); err != nil {
		return nil, err
	}

	registry, err := instLoadInstalledPlugins()
	if err != nil {
		return nil, err
	}
	priorByID := map[string][]instInstallationEntry{}
	for id, records := range registry.Plugins {
		copied := make([]instInstallationEntry, len(records))
		copy(copied, records)
		priorByID[id] = copied
	}
	installed := []InstalledPlugin{}
	for _, step := range order {
		result, err := InstallPlugin(step.marketplace, step.name, deps)
		if err != nil {
			for i := len(installed) - 1; i >= 0; i-- {
				entry := installed[i]
				if entry.Reused {
					continue
				}
				_ = instRestorePluginInstallations(entry.ID, priorByID[entry.ID])
				if !entry.TargetExisted {
					_ = os.RemoveAll(entry.InstallPath)
				}
			}
			instInvalidatePluginCache()
			return nil, err
		}
		installed = append(installed, *result)
	}
	return &InstallPlan{ID: pluginName + "@" + marketplaceName, Installed: installed}, nil
}

func joinArrow(items []string) string {
	result := ""
	for i, item := range items {
		if i > 0 {
			result += " -> "
		}
		result += item
	}
	return result
}

// UninstallPlugin 删除插件的注册记录，返回删除的记录数（不动缓存文件）。
func UninstallPlugin(id string) int {
	removed, err := instRemovePluginInstallation(id)
	if err != nil {
		return 0
	}
	instInvalidatePluginCache()
	return removed
}

var _ = errors.New
var _ = util.GetLogger
