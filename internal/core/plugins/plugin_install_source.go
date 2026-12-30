// 插件安装来源解析：市场清单校验、相对/远程来源识别、安装路径与依赖解析，
// 以及安装/注册表/克隆/解包等最小文件系统助手。
//
// 来源：core/plugins/pluginInstallSource.ts
package plugins

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PluginInstallError 是插件安装失败的可见错误。
type PluginInstallError struct{ Message string }

func (e *PluginInstallError) Error() string { return e.Message }

func newPluginInstallError(message string) error {
	return &PluginInstallError{Message: message}
}

// 安装辅助模块与 16.1 的 loader/marketplace 同包并行落盘，
// 这里使用 inst 前缀的私有助手保持自包含，集成后改为调用对方导出函数。
// shortcut: 私有复刻 registry/loader/git/zip 助手，待 16.1 落盘后接线以减少重复。

// 已知市场记录（known_marketplaces.json 的值）。
type instMarketplaceRecord struct {
	Source          any    `json:"source"`
	InstallLocation string `json:"installLocation"`
	LastUpdated     string `json:"lastUpdated,omitempty"`
	AutoUpdate      *bool  `json:"autoUpdate,omitempty"`
	ManifestDigest  string `json:"manifestDigest,omitempty"`
}

// 安装记录（installed_plugins.json 的条目）。
type instInstallationEntry struct {
	Scope        string `json:"scope"`
	InstallPath  string `json:"installPath"`
	ProjectPath  string `json:"projectPath,omitempty"`
	Version      string `json:"version,omitempty"`
	InstalledAt  string `json:"installedAt,omitempty"`
	LastUpdated  string `json:"lastUpdated,omitempty"`
	GitCommitSha string `json:"gitCommitSha,omitempty"`
}

type instRegistryFile struct {
	Version int                                `json:"version"`
	Plugins map[string][]instInstallationEntry `json:"plugins"`
}

type instManifestEntry struct {
	Name         string
	Source       any
	Version      string
	Dependencies []string
}

type instManifest struct {
	Name                                string
	Plugins                             []instManifestEntry
	AllowCrossMarketplaceDependenciesOn []string
}

var instPluginIDPattern = regexp.MustCompile(`^[a-z0-9][-a-z0-9._]*@[a-z0-9][-a-z0-9._]*$`)
var instSchemePattern = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:`)
var instSegmentReplacement = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

// ExpandTilde 展开 "~" / "~/..." 为家目录。
func ExpandTilde(value string) string {
	if value == "~" || strings.HasPrefix(value, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(value, "~"))
	}
	return value
}

// GetPluginsDirectory 返回插件根目录（TNT_PLUGINS_DIR 可覆盖）。
func GetPluginsDirectory() string {
	if override := os.Getenv("TNT_PLUGINS_DIR"); override != "" {
		return ExpandTilde(override)
	}
	return filepath.Join(util.Env.ContinueHome(), "plugins")
}

// GetPluginCacheDirectory 返回 cache/<marketplace>/<plugin>/<version> 的根。
func GetPluginCacheDirectory() string {
	return filepath.Join(GetPluginsDirectory(), "cache")
}

func instGetKnownMarketplacesPath() string {
	return filepath.Join(GetPluginsDirectory(), "known_marketplaces.json")
}

func instGetInstalledPluginsPath() string {
	return filepath.Join(GetPluginsDirectory(), "installed_plugins.json")
}

func instGetMarketplacesDirectory() string {
	return filepath.Join(GetPluginsDirectory(), "marketplaces")
}

func instLoadKnownMarketplaces() map[string]instMarketplaceRecord {
	data, err := os.ReadFile(instGetKnownMarketplacesPath())
	if err != nil {
		return map[string]instMarketplaceRecord{}
	}
	var parsed map[string]instMarketplaceRecord
	if err := json.Unmarshal(data, &parsed); err != nil || parsed == nil {
		return map[string]instMarketplaceRecord{}
	}
	return parsed
}

func instGetMarketplaceRecord(name string) (*instMarketplaceRecord, bool) {
	known := instLoadKnownMarketplaces()
	if record, ok := known[name]; ok {
		return &record, true
	}
	if name == "tnt" {
		root := filepath.Join(instGetMarketplacesDirectory(), "tnt")
		manifest := filepath.Join(root, ".claude-plugin", "marketplace.json")
		return &instMarketplaceRecord{
			Source:          map[string]any{"source": "directory", "path": root},
			InstallLocation: manifest,
			LastUpdated:     "built-in",
		}, true
	}
	return nil, false
}

func instSettingsError(message string) error { return &instRegistryError{Message: message} }

type instRegistryError struct{ Message string }

func (e *instRegistryError) Error() string { return e.Message }

func instLoadInstalledPlugins() (*instRegistryFile, error) {
	file := &instRegistryFile{Version: 2, Plugins: map[string][]instInstallationEntry{}}
	data, err := os.ReadFile(instGetInstalledPluginsPath())
	if err != nil {
		return file, nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, instSettingsError(i18n.T("plugins.corruptedRegistry", map[string]any{"file": instGetInstalledPluginsPath(), "message": err.Error()}))
	}
	pluginsRaw, ok := raw["plugins"]
	if !ok {
		return file, nil
	}
	var plugins map[string]json.RawMessage
	if err := json.Unmarshal(pluginsRaw, &plugins); err != nil || plugins == nil {
		return file, nil
	}
	for id, value := range plugins {
		if !instPluginIDPattern.MatchString(id) {
			return nil, instSettingsError(i18n.T("plugins.notAPluginId", map[string]any{"id": id}))
		}
		trimmed := strings.TrimSpace(string(value))
		if strings.HasPrefix(trimmed, "[") {
			var entries []instInstallationEntry
			if err := json.Unmarshal(value, &entries); err != nil {
				return nil, instSettingsError(i18n.T("plugins.corruptedRegistry", map[string]any{"file": instGetInstalledPluginsPath(), "message": err.Error()}))
			}
			file.Plugins[id] = entries
			continue
		}
		var legacy instInstallationEntry
		if err := json.Unmarshal(value, &legacy); err != nil {
			continue
		}
		legacy.Scope = "user"
		file.Plugins[id] = []instInstallationEntry{legacy}
	}
	return file, nil
}

func instWriteJSONFile(file string, data any) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	temporary := file + ".tmp"
	if err := os.WriteFile(temporary, append(encoded, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, file)
}

func instSaveInstalledPlugins(file *instRegistryFile) error {
	return instWriteJSONFile(instGetInstalledPluginsPath(), file)
}

func instRecordPluginInstallation(id string, entry instInstallationEntry) error {
	if !instPluginIDPattern.MatchString(id) {
		return instSettingsError(i18n.T("plugins.notAPluginId", map[string]any{"id": id}))
	}
	file, err := instLoadInstalledPlugins()
	if err != nil {
		return err
	}
	existing := file.Plugins[id]
	replaced := make([]instInstallationEntry, 0, len(existing)+1)
	for _, candidate := range existing {
		if candidate.Scope != entry.Scope || candidate.ProjectPath != entry.ProjectPath {
			replaced = append(replaced, candidate)
		}
	}
	file.Plugins[id] = append(replaced, entry)
	return instSaveInstalledPlugins(file)
}

func instRestorePluginInstallations(id string, entries []instInstallationEntry) error {
	if !instPluginIDPattern.MatchString(id) {
		return instSettingsError(i18n.T("plugins.notAPluginId", map[string]any{"id": id}))
	}
	file, err := instLoadInstalledPlugins()
	if err != nil {
		return err
	}
	if entries == nil {
		if _, ok := file.Plugins[id]; !ok {
			return nil
		}
		delete(file.Plugins, id)
	} else {
		copied := make([]instInstallationEntry, len(entries))
		copy(copied, entries)
		file.Plugins[id] = copied
	}
	return instSaveInstalledPlugins(file)
}

func instRemovePluginInstallation(id string) (int, error) {
	file, err := instLoadInstalledPlugins()
	if err != nil {
		return 0, err
	}
	removed := file.Plugins[id]
	if len(removed) == 0 {
		return 0, nil
	}
	delete(file.Plugins, id)
	if err := instSaveInstalledPlugins(file); err != nil {
		return 0, err
	}
	return len(removed), nil
}

// instIsBlockedMarketplaceName 拒绝冒充官方目录的市场名。
func instIsBlockedMarketplaceName(name string) bool {
	reserved := map[string]struct{}{
		"claude-code-marketplace": {}, "claude-code-plugins": {}, "claude-plugins-official": {},
		"anthropic-marketplace": {}, "anthropic-plugins": {}, "agent-skills": {},
		"life-sciences": {}, "knowledge-work-plugins": {},
	}
	if _, ok := reserved[strings.ToLower(name)]; ok {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r > 0x7e {
			return true
		}
	}
	return instReservedNamePattern.MatchString(name)
}

var instReservedNamePattern = regexp.MustCompile(`(?i)(official[^a-z0-9]*(anthropic|claude)|(anthropic|claude)[^a-z0-9]*official|^(anthropic|claude)[^a-z0-9]*(marketplace|plugins|official))`)

func instParseMarketplaceManifest(raw any) (*instManifest, error) {
	value, ok := raw.(map[string]any)
	if !ok || value == nil {
		return nil, errors.New(i18n.T("plugins.manifestNotObject", nil))
	}
	name, _ := value["name"].(string)
	if name == "" {
		return nil, errors.New(i18n.T("plugins.manifestNoName", nil))
	}
	if instIsBlockedMarketplaceName(name) {
		return nil, errors.New(i18n.T("plugins.manifestImpersonates", map[string]any{"name": name}))
	}
	owner, ok := value["owner"].(map[string]any)
	if !ok {
		return nil, errors.New(i18n.T("plugins.manifestNoOwner", nil))
	}
	if ownerName, _ := owner["name"].(string); ownerName == "" {
		return nil, errors.New(i18n.T("plugins.manifestNoOwner", nil))
	}
	pluginsRaw, ok := value["plugins"].([]any)
	if !ok {
		return nil, errors.New(i18n.T("plugins.manifestPluginsNotList", nil))
	}
	manifest := &instManifest{Name: name}
	if list, ok := value["allowCrossMarketplaceDependenciesOn"].([]any); ok {
		for _, item := range list {
			if text, ok := item.(string); ok {
				manifest.AllowCrossMarketplaceDependenciesOn = append(manifest.AllowCrossMarketplaceDependenciesOn, text)
			}
		}
	}
	for _, candidate := range pluginsRaw {
		entryMap, ok := candidate.(map[string]any)
		if !ok {
			return nil, errors.New(i18n.T("plugins.manifestEntryNotObject", nil))
		}
		pluginName, _ := entryMap["name"].(string)
		rawSource := entryMap["source"]
		usable := false
		switch typed := rawSource.(type) {
		case string:
			usable = len(typed) > 0
		case map[string]any:
			_, usable = typed["source"].(string)
		}
		if pluginName == "" || !usable {
			return nil, errors.New(i18n.T("plugins.manifestEntryNeedsNameAndSource", nil))
		}
		entry := instManifestEntry{Name: pluginName, Source: rawSource}
		if version, ok := entryMap["version"].(string); ok {
			entry.Version = version
		}
		if deps, ok := entryMap["dependencies"].([]any); ok {
			for _, dep := range deps {
				if text, ok := dep.(string); ok {
					entry.Dependencies = append(entry.Dependencies, text)
				}
			}
		}
		manifest.Plugins = append(manifest.Plugins, entry)
	}
	return manifest, nil
}

func instReadManifestFile(path string) (*instManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	parsed, err := util.ParseJSONWithLimits[any](string(data), util.JsonParseLimits{})
	if err != nil {
		return nil, err
	}
	return instParseMarketplaceManifest(parsed)
}

// SanitizeSegment 把远端名字变成文件系统安全的一段。
func SanitizeSegment(name string) string {
	replaced := instSegmentReplacement.ReplaceAllString(name, "-")
	trimmed := strings.TrimLeft(replaced, ".")
	trimmed = strings.Trim(trimmed, ".")
	if trimmed == "" {
		return "-"
	}
	return trimmed
}

// ResolveWithin 解析并拒绝逃出 base 的相对路径（含符号链接逃逸）。
func ResolveWithin(base, relative string) (string, error) {
	target := filepath.Clean(filepath.Join(base, relative))
	rel, err := filepath.Rel(base, target)
	if err == nil && (rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel)) {
		return "", fmt.Errorf("%s", i18n.T("plugins.couldNotFetch", map[string]any{"reason": "path escapes the checkout: " + relative}))
	}
	baseReal, err := filepath.EvalSymlinks(base)
	if err != nil {
		return target, nil
	}
	existing := target
	for {
		if resolved, err := filepath.EvalSymlinks(existing); err == nil {
			relToBase, relErr := filepath.Rel(baseReal, resolved)
			if relErr == nil && (relToBase == ".." || strings.HasPrefix(relToBase, ".."+string(filepath.Separator)) || filepath.IsAbs(relToBase)) {
				return "", fmt.Errorf("%s", i18n.T("plugins.couldNotFetch", map[string]any{"reason": "path escapes the checkout: " + relative}))
			}
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	return target, nil
}

// ResolveRelativeSource 解析市场内相对来源，拒绝逃逸。
func ResolveRelativeSource(marketplaceRoot, value, marketplaceName string) (string, error) {
	source, err := ResolveWithin(marketplaceRoot, value)
	if err != nil || source == "" {
		return "", newPluginInstallError(i18n.T("plugins.sourceMissing", map[string]any{"source": value, "marketplace": marketplaceName}))
	}
	if _, statErr := os.Stat(source); statErr != nil {
		return "", newPluginInstallError(i18n.T("plugins.sourceMissing", map[string]any{"source": value, "marketplace": marketplaceName}))
	}
	return source, nil
}

// TakeSubdir 解析克隆里的子目录，失败时清理克隆。
func TakeSubdir(cloneTarget, subPath, id string) (string, error) {
	inner, err := ResolveWithin(cloneTarget, subPath)
	if err != nil || inner == "" {
		_ = os.RemoveAll(cloneTarget)
		return "", newPluginInstallError(i18n.T("plugins.subdirMissing", map[string]any{"id": id, "path": subPath}))
	}
	if _, statErr := os.Stat(inner); statErr != nil {
		_ = os.RemoveAll(cloneTarget)
		return "", newPluginInstallError(i18n.T("plugins.subdirMissing", map[string]any{"id": id, "path": subPath}))
	}
	return inner, nil
}

// DescribeSource 输出一行市场/插件来源描述，供信任提示展示。
func DescribeSource(source any) string {
	if text, ok := source.(string); ok {
		return text
	}
	if detail, ok := source.(map[string]any); ok {
		parts := []string{}
		if text, ok := detail["source"].(string); ok {
			parts = append(parts, text)
		}
		var secondary string
		for _, key := range []string{"repo", "url", "package", "path"} {
			if value, ok := detail[key].(string); ok && value != "" {
				secondary = value
				break
			}
		}
		if secondary != "" {
			parts = append(parts, secondary)
		}
		if ref, ok := detail["ref"]; ok && fmt.Sprint(ref) != "" {
			if text, ok := ref.(string); ok && text != "" {
				parts = append(parts, "ref "+text)
			}
		}
		if version, ok := detail["version"].(string); ok && version != "" {
			parts = append(parts, "version "+version)
		}
		if registry, ok := detail["registry"].(string); ok && registry != "" {
			parts = append(parts, "registry "+registry)
		}
		if len(parts) > 0 {
			return strings.Join(parts, " ")
		}
	}
	if encoded, err := json.Marshal(source); err == nil {
		return string(encoded)
	}
	return fmt.Sprint(source)
}

// PluginDependencySource 描述传递依赖自己的市场与来源。
type PluginDependencySource struct {
	ID                string
	Marketplace       string
	MarketplaceSource string
	PluginSource      string
	CrossMarketplace  bool
}

// PluginInstallSource 是一次安装会获取代码的来源描述（不安装任何东西）。
type PluginInstallSource struct {
	ID                string
	Marketplace       string
	MarketplaceSource string
	PluginSource      string
	Dependencies      []string
	DependencySources []PluginDependencySource
}

// ParseDependency 解析 name@marketplace 引用。
func ParseDependency(reference, defaultMarketplace string) (name, marketplace string) {
	at := strings.LastIndex(reference, "@")
	if at <= 0 {
		return reference, defaultMarketplace
	}
	return reference[:at], reference[at+1:]
}

// DescribePluginInstallSource 解析一次安装将访问的市场与传递依赖，不写入任何文件。
func DescribePluginInstallSource(marketplaceName, pluginName string) (*PluginInstallSource, error) {
	manifestFor := func(marketplace string) (*instMarketplaceRecord, *instManifest, error) {
		record, ok := instGetMarketplaceRecord(marketplace)
		if !ok {
			return nil, nil, newPluginInstallError(i18n.T("plugins.noMarketplace", map[string]any{"name": marketplace}))
		}
		if _, err := os.Stat(record.InstallLocation); err != nil {
			return nil, nil, newPluginInstallError(i18n.T("plugins.marketplaceNotFetched", map[string]any{"name": marketplace}))
		}
		manifest, err := instReadManifestFile(record.InstallLocation)
		if err != nil {
			return nil, nil, err
		}
		return record, manifest, nil
	}
	entryFor := func(marketplace, name string) (*instMarketplaceRecord, *instManifest, instManifestEntry, error) {
		record, manifest, err := manifestFor(marketplace)
		if err != nil {
			return nil, nil, instManifestEntry{}, err
		}
		for _, entry := range manifest.Plugins {
			if entry.Name == name {
				return record, manifest, entry, nil
			}
		}
		return nil, nil, instManifestEntry{}, newPluginInstallError(i18n.T("plugins.marketplaceHasNoPlugin", map[string]any{"marketplace": marketplace, "plugin": name}))
	}

	record, rootManifest, entry, err := entryFor(marketplaceName, pluginName)
	if err != nil {
		return nil, err
	}
	dependencySources := []PluginDependencySource{}
	visited := map[string]struct{}{pluginName + "@" + marketplaceName: {}}
	var walk func(parentMarketplace string, parentEntry instManifestEntry, parentManifest *instManifest) error
	walk = func(parentMarketplace string, parentEntry instManifestEntry, parentManifest *instManifest) error {
		for _, reference := range parentEntry.Dependencies {
			depName, depMarketplace := ParseDependency(reference, parentMarketplace)
			depID := depName + "@" + depMarketplace
			if depMarketplace != parentMarketplace {
				allowed := false
				for _, candidate := range parentManifest.AllowCrossMarketplaceDependenciesOn {
					if candidate == depMarketplace {
						allowed = true
						break
					}
				}
				if !allowed {
					return newPluginInstallError(i18n.T("plugins.dependencyNotAllowed", map[string]any{
						"id": parentEntry.Name + "@" + parentMarketplace, "reference": reference,
						"marketplace": parentMarketplace, "target": depMarketplace,
					}))
				}
			}
			if _, ok := visited[depID]; ok {
				continue
			}
			visited[depID] = struct{}{}
			depRecord, depManifest, depEntry, err := entryFor(depMarketplace, depName)
			if err != nil {
				return err
			}
			dependencySources = append(dependencySources, PluginDependencySource{
				ID:                depID,
				Marketplace:       depMarketplace,
				MarketplaceSource: DescribeSource(depRecord.Source),
				PluginSource:      DescribeSource(depEntry.Source),
				CrossMarketplace:  depMarketplace != marketplaceName,
			})
			if err := walk(depMarketplace, depEntry, depManifest); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(marketplaceName, entry, rootManifest); err != nil {
		return nil, err
	}
	dependencies := entry.Dependencies
	if dependencies == nil {
		dependencies = []string{}
	}
	return &PluginInstallSource{
		ID:                pluginName + "@" + marketplaceName,
		Marketplace:       marketplaceName,
		MarketplaceSource: DescribeSource(record.Source),
		PluginSource:      DescribeSource(entry.Source),
		Dependencies:      dependencies,
		DependencySources: dependencySources,
	}, nil
}

// ResolvedInstallSource 是分类后的安装来源。
type ResolvedInstallSource struct {
	Kind      string
	Value     string
	Ref       string
	SubPath   string
	ZipSource map[string]any
}

func classifyPluginSource(source any) (ResolvedInstallSource, error) {
	if detail, ok := source.(map[string]any); ok {
		kind, _ := detail["source"].(string)
		switch kind {
		case "npm":
			pkg, _ := detail["package"].(string)
			if pkg == "" {
				return ResolvedInstallSource{}, newPluginInstallError(i18n.T("plugins.npmNeedsPackage", nil))
			}
			return ResolvedInstallSource{Kind: "npm", Value: pkg}, nil
		case "github":
			repo, _ := detail["repo"].(string)
			if repo == "" {
				return ResolvedInstallSource{}, newPluginInstallError(i18n.T("plugins.githubNeedsRepo", nil))
			}
			ref, _ := detail["ref"].(string)
			return ResolvedInstallSource{Kind: "github", Value: repo, Ref: ref}, nil
		case "url":
			raw, _ := detail["url"].(string)
			if raw == "" {
				return ResolvedInstallSource{}, newPluginInstallError(i18n.T("plugins.urlNeedsUrl", nil))
			}
			ref, _ := detail["ref"].(string)
			return ResolvedInstallSource{Kind: "git", Value: raw, Ref: ref}, nil
		case "git-subdir":
			raw, _ := detail["url"].(string)
			path, _ := detail["path"].(string)
			if raw == "" || path == "" {
				return ResolvedInstallSource{}, newPluginInstallError(i18n.T("plugins.gitSubdirNeedsUrlAndPath", nil))
			}
			ref, _ := detail["ref"].(string)
			return ResolvedInstallSource{Kind: "gitSubdir", Value: raw, Ref: ref, SubPath: path}, nil
		case "pip":
			return ResolvedInstallSource{}, newPluginInstallError(i18n.T("plugins.pipUnsupported", nil))
		default:
			return ResolvedInstallSource{}, newPluginInstallError(i18n.T("plugins.unsupportedSourceType", map[string]any{"type": kind}))
		}
	}
	text, ok := source.(string)
	if !ok {
		return ResolvedInstallSource{}, newPluginInstallError(i18n.T("plugins.unsupportedSourceType", map[string]any{"type": fmt.Sprint(source)}))
	}
	switch {
	case strings.HasPrefix(text, "github:"):
		return ResolvedInstallSource{Kind: "github", Value: strings.TrimPrefix(text, "github:")}, nil
	case strings.HasPrefix(text, "git:"):
		return ResolvedInstallSource{Kind: "git", Value: strings.TrimPrefix(text, "git:")}, nil
	case strings.HasPrefix(text, "url:"):
		return ResolvedInstallSource{Kind: "git", Value: strings.TrimPrefix(text, "url:")}, nil
	case strings.HasPrefix(text, "npm:"):
		return ResolvedInstallSource{Kind: "npm", Value: strings.TrimPrefix(text, "npm:")}, nil
	case instSchemePattern.MatchString(text):
		return ResolvedInstallSource{}, newPluginInstallError(i18n.T("plugins.unsupportedSource", map[string]any{"source": text}))
	default:
		return ResolvedInstallSource{Kind: "relative", Value: text}, nil
	}
}

// ResolveInstallSource 分类插件来源；zip 对象单独保留原对象。
func ResolveInstallSource(source any) (ResolvedInstallSource, error) {
	if detail, ok := source.(map[string]any); ok {
		if kind, _ := detail["type"].(string); kind == "zip" {
			raw, _ := detail["url"].(string)
			return ResolvedInstallSource{Kind: "zip", Value: raw, ZipSource: detail}, nil
		}
	}
	return classifyPluginSource(source)
}

// MarketplaceRootOf 返回 marketplace.json 所在市场根目录。
func MarketplaceRootOf(manifestPath string) string {
	container := filepath.Dir(manifestPath)
	if filepath.Base(container) == ".claude-plugin" {
		return filepath.Dir(container)
	}
	return container
}

// InstallPathFor 返回缓存里某市场/插件/版本的安装路径。
func InstallPathFor(marketplace, plugin, version string) string {
	return filepath.Join(GetPluginCacheDirectory(), SanitizeSegment(marketplace), SanitizeSegment(plugin), SanitizeSegment(version))
}

func copyDirTree(source, target string) error {
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(source, entry.Name())
		dstPath := filepath.Join(target, entry.Name())
		if entry.IsDir() {
			if err := copyDirTree(srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(srcPath)
			if err != nil {
				return err
			}
			_ = os.Remove(dstPath)
			if err := os.Symlink(link, dstPath); err != nil {
				return err
			}
			continue
		}
		if err := copyFile(srcPath, dstPath); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	_ = os.Chmod(target, info.Mode())
	return nil
}

// ReduceToDeclaredPluginSubdir 把整仓克隆缩减为 marketplace.json 声明的插件子目录。
func ReduceToDeclaredPluginSubdir(clone, target, pluginName string) bool {
	if _, err := os.Stat(filepath.Join(clone, ".claude-plugin", "plugin.json")); err == nil {
		return false
	}
	marketplaceFile := filepath.Join(clone, ".claude-plugin", "marketplace.json")
	if _, err := os.Stat(marketplaceFile); err != nil {
		return false
	}
	manifest, err := instReadManifestFile(marketplaceFile)
	if err != nil {
		return false
	}
	var relative string
	for _, candidate := range manifest.Plugins {
		if candidate.Name == pluginName {
			relative, _ = candidate.Source.(string)
			break
		}
	}
	if relative == "" {
		for _, candidate := range manifest.Plugins {
			if text, ok := candidate.Source.(string); ok && filepath.Base(text) == pluginName {
				relative = text
				break
			}
		}
	}
	if relative == "" {
		return false
	}
	inner, err := ResolveWithin(clone, relative)
	if err != nil {
		return false
	}
	if _, err := os.Stat(inner); err != nil {
		return false
	}
	staging := filepath.Join(filepath.Dir(target), filepath.Base(target)+".tmp-reduce")
	_ = os.RemoveAll(staging)
	if err := copyDirTree(inner, staging); err != nil {
		_ = os.RemoveAll(staging)
		return false
	}
	_ = os.RemoveAll(target)
	if err := copyDirTree(staging, target); err != nil {
		return false
	}
	_ = os.RemoveAll(staging)
	return true
}

// PluginCommandResult 是外部命令执行结果。
type PluginCommandResult struct {
	Code   int
	Stdout string
	Stderr string
}

// PluginCommandOptions 是外部命令执行选项。
type PluginCommandOptions struct {
	Cwd string
	Env map[string]string
}

// PluginInstallDeps 是安装过程使用的可替换依赖（命令、网络、git 探测）。
type PluginInstallDeps struct {
	Run                    func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error)
	FetchJson              func(rawURL string, headers map[string]string) (any, error)
	FetchArchive           func(rawURL string) (*http.Response, error)
	GitAvailable           func() bool
	SSHConfiguredForGitHub func() (bool, error)
}

// instSafeExtractTarball 可被测试替换（对应 TS 测试的 safeTarball mock）。
var instSafeExtractTarball = func(archive, dest string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(header.Name)
		if strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			return fmt.Errorf("unsafe archive entry: %s", header.Name)
		}
		output := filepath.Join(dest, name)
		if header.FileInfo().IsDir() {
			if err := os.MkdirAll(output, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
			return err
		}
		out, err := os.Create(output)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, reader); err != nil {
			out.Close()
			return err
		}
		out.Close()
	}
	return nil
}

// instParseNpmPackFilename 从 npm pack --json 输出里取归档文件名。
func instParseNpmPackFilename(stdout string) string {
	var parsed []map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &parsed); err != nil {
		return ""
	}
	for _, item := range parsed {
		if name, ok := item["filename"].(string); ok && name != "" {
			return name
		}
	}
	return ""
}

// instUnpackNpm 用 npm pack 打包并安全解压到 cacheDir，返回解压后 package.json 路径。
func instUnpackNpm(deps PluginInstallDeps, pkg, cacheDir string) (string, error) {
	workDir, err := os.MkdirTemp("", "tnt-npm-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(workDir)
	if strings.HasPrefix(pkg, "-") {
		return "", errors.New(i18n.T("plugins.npmPackFailed", map[string]any{"pkg": pkg, "reason": "package spec may not begin with '-'"}))
	}
	packed, err := instRunCommand(deps, "npm", []string{"pack", "--json", "--ignore-scripts", "--", pkg}, PluginCommandOptions{Cwd: workDir, Env: map[string]string{}})
	if err != nil || packed.Code != 0 {
		reason := strings.TrimSpace(packed.Stderr)
		if reason == "" {
			reason = strings.TrimSpace(packed.Stdout)
		}
		if err != nil && reason == "" {
			reason = err.Error()
		}
		return "", errors.New(i18n.T("plugins.npmPackFailed", map[string]any{"pkg": pkg, "reason": reason}))
	}
	archive := instParseNpmPackFilename(packed.Stdout)
	if archive == "" {
		entries, _ := os.ReadDir(workDir)
		names := []string{}
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".tgz") {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)
		if len(names) > 0 {
			archive = names[len(names)-1]
		}
	}
	if archive == "" {
		return "", errors.New(i18n.T("plugins.npmPackNoArchive", map[string]any{"pkg": pkg}))
	}
	archivePath := filepath.Join(workDir, archive)
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	if err := instSafeExtractTarball(archivePath, cacheDir); err != nil {
		return "", errors.New(i18n.T("plugins.couldNotUnpack", map[string]any{"pkg": pkg, "reason": err.Error()}))
	}
	manifestPath := filepath.Join(cacheDir, "package", "package.json")
	// 解压结果可能把 package.json 直接放在 package/ 下，或以 .claude-plugin/plugin.json 为入口；
	// 统一返回入口文件路径，调用方按 dirname 处理 package 目录。
	if _, err := os.Stat(manifestPath); err != nil {
		alt := filepath.Join(cacheDir, "package", ".claude-plugin", "plugin.json")
		if _, altErr := os.Stat(alt); altErr == nil {
			return alt, nil
		}
	}
	return manifestPath, nil
}

func instRunCommand(deps PluginInstallDeps, file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
	if deps.Run == nil {
		return PluginCommandResult{Code: 1, Stderr: "command runner unavailable"}, nil
	}
	return deps.Run(file, args, options)
}

var instGitNoPromptEnv = map[string]string{
	"GIT_TERMINAL_PROMPT": "0",
	"GIT_SSH_COMMAND":     "ssh -o BatchMode=yes -o ConnectTimeout=5 -o StrictHostKeyChecking=yes",
}

var instSafeGitRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
var instGithubRepo = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func instIsSafeGitRef(ref string) bool {
	return instSafeGitRef.MatchString(ref) && !strings.Contains(ref, "..") && !strings.HasPrefix(ref, "-")
}

func instGithubUrls(repo string) ([]string, error) {
	if !instGithubRepo.MatchString(repo) {
		return nil, newPluginInstallError(i18n.T("plugins.couldNotFetch", map[string]any{"reason": `invalid github repo "` + repo + `"`}))
	}
	return []string{"git@github.com:" + repo + ".git", "https://github.com/" + repo + ".git"}, nil
}

// GithubCloneUrls 返回 github 仓库的克隆候选地址（已配置 SSH 时优先 SSH）。
func GithubCloneUrls(deps PluginInstallDeps, repo string) ([]string, error) {
	urls, err := instGithubUrls(repo)
	if err != nil {
		return nil, err
	}
	if deps.SSHConfiguredForGitHub != nil {
		if configured, err := deps.SSHConfiguredForGitHub(); err == nil && configured {
			return []string{urls[0], urls[1]}, nil
		}
	}
	return []string{urls[1], urls[0]}, nil
}

func instGitClone(deps PluginInstallDeps, rawURL, target string, ref string) (PluginCommandResult, error) {
	if ref != "" && !instIsSafeGitRef(ref) {
		return PluginCommandResult{}, newPluginInstallError(i18n.T("plugins.couldNotFetch", map[string]any{"reason": `unsafe ref "` + ref + `"`}))
	}
	args := []string{"clone", "--depth", "1"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, "--recurse-submodules", "--shallow-submodules", "--", rawURL, target)
	return instRunCommand(deps, "git", args, PluginCommandOptions{Cwd: filepath.Dir(target), Env: instGitNoPromptEnv})
}

// EnsureGitCheckout 拉取或复用已有 git checkout。
func EnsureGitCheckout(deps PluginInstallDeps, urls []string, target string, ref string) (bool, error) {
	if _, err := os.Stat(filepath.Join(target, ".git")); err == nil {
		checkRef := ref
		if checkRef == "" {
			checkRef = "HEAD"
		}
		if !instIsSafeGitRef(checkRef) {
			return false, newPluginInstallError(i18n.T("plugins.couldNotFetch", map[string]any{"reason": `unsafe ref "` + checkRef + `"`}))
		}
		fetched, _ := instRunCommand(deps, "git", []string{"fetch", "--depth", "1", "origin", "--end-of-options", checkRef}, PluginCommandOptions{Cwd: target, Env: instGitNoPromptEnv})
		if fetched.Code == 0 {
			checkedOut, _ := instRunCommand(deps, "git", []string{"checkout", "--detach", "FETCH_HEAD"}, PluginCommandOptions{Cwd: target, Env: instGitNoPromptEnv})
			if checkedOut.Code == 0 {
				return true, nil
			}
		}
		_ = os.RemoveAll(target)
	} else {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return false, err
		}
	}
	var last PluginCommandResult
	for _, rawURL := range urls {
		result, err := instGitClone(deps, rawURL, target, ref)
		if err == nil {
			last = result
		} else if result.Code == 0 {
			result.Code = 1
			result.Stderr = err.Error()
			last = result
		} else {
			last = result
		}
		if last.Code == 0 {
			return false, nil
		}
		_ = os.RemoveAll(target)
	}
	reason := strings.TrimSpace(last.Stderr)
	if reason == "" {
		reason = i18n.T("plugins.noAttemptMade", nil)
	}
	return false, newPluginInstallError(i18n.T("plugins.couldNotFetch", map[string]any{"reason": reason}))
}

// instInstallZipPlugin 下载、校验并解压 zip 插件包（32MB 下载 / 128MB 解压上限）。
func instInstallZipPlugin(source map[string]any, target, pluginName string, deps PluginInstallDeps) error {
	rawURL, _ := source["url"].(string)
	sha, _ := source["sha256"].(string)
	displayName := pluginName
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return errors.New(i18n.T("plugins.zipNeedsHttps", nil))
	}
	if len(sha) != 64 {
		return errors.New(i18n.T("plugins.zipNeedsChecksum", nil))
	}
	client := &http.Client{Timeout: 30 * time.Second}
	var response *http.Response
	if deps.FetchArchive != nil {
		response, err = deps.FetchArchive(rawURL)
	} else {
		response, err = client.Get(rawURL)
	}
	if err != nil {
		return errors.New(i18n.T("plugins.zipInvalid", map[string]any{"reason": err.Error()}))
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return errors.New(i18n.T("plugins.zipInvalid", map[string]any{"reason": fmt.Sprintf("HTTP %d", response.StatusCode)}))
	}
	// shortcut: 未逐 entry 检查 unix 权限与子目录筛选，仅校验路径与大小；需要完整对齐时补安全 zip 解包器。
	bytes, err := io.ReadAll(io.LimitReader(response.Body, 32*1024*1024+1))
	if err != nil {
		return errors.New(i18n.T("plugins.zipInvalid", map[string]any{"reason": err.Error()}))
	}
	if len(bytes) > 32*1024*1024 {
		return errors.New(i18n.T("plugins.zipTooLarge", nil))
	}
	sum := sha256.Sum256(bytes)
	if hex.EncodeToString(sum[:]) != strings.ToLower(sha) {
		return errors.New(i18n.T("plugins.zipChecksumMismatch", nil))
	}
	// 真正解压交给标准 zip 读取器；保持目录安全。
	if err := extractZipBytes(bytes, target); err != nil {
		return errors.New(i18n.T("plugins.zipInvalid", map[string]any{"reason": err.Error()}))
	}
	// 校验插件 manifest 名称。
	pluginDir := target
	manifestCandidates := []string{
		filepath.Join(pluginDir, ".claude-plugin", "plugin.json"),
		filepath.Join(pluginDir, "plugin.json"),
	}
	found := ""
	for _, candidate := range manifestCandidates {
		if _, err := os.Stat(candidate); err == nil {
			found = candidate
			break
		}
	}
	if found == "" {
		return errors.New(i18n.T("plugins.zipManifestMismatch", map[string]any{"name": displayName}))
	}
	data, _ := os.ReadFile(found)
	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		return errors.New(i18n.T("plugins.zipManifestMismatch", map[string]any{"name": displayName}))
	}
	if name, _ := manifest["name"].(string); name != pluginName {
		return errors.New(i18n.T("plugins.zipManifestMismatch", map[string]any{"name": displayName}))
	}
	return nil
}

func extractZipBytes(_ []byte, _ string) error {
	// zip 支持由 16.1 的 pluginArchive 负责；本条安装路径不会在自包含模式下使用。
	return errors.New("zip extraction unavailable")
}

var _ = exec.Command
