// 市场管理：清单校验（防冒充官方名、校验所有会成为路径的字段）、添加与刷新市场，
// 刷新时按清单把已安装插件升级到新版本。
//
// 来源：core/plugins/marketplaceManager.ts
package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MarketplaceManifestError 是市场清单校验失败。
type MarketplaceManifestError struct {
	Message string
}

func (e *MarketplaceManifestError) Error() string { return e.Message }

var (
	officialRepoPattern   = regexp.MustCompile(`(?i)^anthropics/`)
	officialGitURLPattern = regexp.MustCompile(`(?i)github\.com[/:]anthropics[/.]`)
)

// readI18nMap 读不可信清单里的 locale 映射：只有所有值都是字符串才保留。
func readI18nMap(value any) map[string]string {
	record, ok := value.(map[string]any)
	if !ok || len(record) == 0 {
		return nil
	}
	out := make(map[string]string, len(record))
	for key, item := range record {
		text, ok := item.(string)
		if !ok {
			return nil
		}
		out[key] = text
	}
	return out
}

// isOfficialSource 只有官方组织才能声明保留的目录名。
func isOfficialSource(source MarketplaceSource) bool {
	switch source.Source {
	case "github":
		return officialRepoPattern.MatchString(source.Repo)
	case "git", "url":
		return officialGitURLPattern.MatchString(source.URL)
	default:
		return false
	}
}

func parseStringList(value any) []string {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	default:
		return nil
	}
}

func parseMarketplaceAuthor(value any) *MarketplaceAuthor {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	author := &MarketplaceAuthor{Name: stringValue(record, "name")}
	if email, ok := record["email"].(string); ok {
		author.Email = email
	}
	if url, ok := record["url"].(string); ok {
		author.URL = url
	}
	return author
}

func parsePluginSourceValue(raw any) PluginSource {
	switch typed := raw.(type) {
	case string:
		value := typed
		return PluginSource{RawString: &value}
	case map[string]any:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return PluginSource{}
		}
		var source PluginSource
		if err := json.Unmarshal(encoded, &source); err != nil {
			return PluginSource{}
		}
		return source
	default:
		return PluginSource{}
	}
}

// parseMarketplaceEntry 解析清单里的一条插件条目：名称与来源必须可用。
func parseMarketplaceEntry(candidate any) (MarketplacePluginEntry, error) {
	record, ok := candidate.(map[string]any)
	if !ok {
		return MarketplacePluginEntry{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestEntryNotObject", nil),
		}
	}
	pluginName, _ := record["name"].(string)
	rawSource := record["source"]
	sourceIsUsable := false
	switch typed := rawSource.(type) {
	case string:
		sourceIsUsable = len(typed) > 0
	case map[string]any:
		_, sourceIsUsable = typed["source"].(string)
	}
	if pluginName == "" || !sourceIsUsable {
		return MarketplacePluginEntry{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestEntryNeedsNameAndSource", nil),
		}
	}
	entry := MarketplacePluginEntry{
		Name:            pluginName,
		Source:          parsePluginSourceValue(rawSource),
		DisplayNameI18n: readI18nMap(record["displayName_i18n"]),
		DescriptionI18n: readI18nMap(record["description_i18n"]),
	}
	if version, ok := record["version"].(string); ok {
		entry.Version = version
	}
	if description, ok := record["description"].(string); ok {
		entry.Description = description
	}
	if category, ok := record["category"].(string); ok {
		entry.Category = category
	}
	entry.Tags = parseStringList(record["tags"])
	entry.Dependencies = parseStringList(record["dependencies"])
	entry.Author = parseMarketplaceAuthor(record["author"])
	if displayName, ok := record["displayName"].(string); ok {
		entry.DisplayName = displayName
	}
	if icon, ok := record["icon"].(string); ok {
		entry.Icon = icon
	}
	if homepage, ok := record["homepage"].(string); ok {
		entry.Homepage = homepage
	}
	switch record["publisherType"] {
	case "community":
		entry.PublisherType = "community"
	case "official":
		entry.PublisherType = "official"
	}
	entry.ComponentTypes = parseStringList(record["componentTypes"])
	if requiresPaid, ok := record["requiresPaidPlan"].(bool); ok && requiresPaid {
		entry.RequiresPaidPlan = true
	}
	return entry, nil
}

// ParseMarketplaceManifest 校验并解析市场清单。清单是远端仓库提供的机器内容，
// 每个之后会变成路径、命令参数或缓存目录的字段都在这里检查而不是信任。
func ParseMarketplaceManifest(raw any, expectedName string) (MarketplaceManifest, error) {
	record, ok := raw.(map[string]any)
	if !ok {
		return MarketplaceManifest{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestNotObject", nil),
		}
	}
	name, _ := record["name"].(string)
	if name == "" {
		return MarketplaceManifest{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestNoName", nil),
		}
	}
	if IsBlockedMarketplaceName(name) {
		return MarketplaceManifest{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestImpersonates", map[string]any{"name": name}),
		}
	}
	if expectedName != "" && expectedName != name {
		return MarketplaceManifest{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestNameMismatch", map[string]any{"name": name, "expected": expectedName}),
		}
	}
	ownerRecord, ok := record["owner"].(map[string]any)
	ownerName := ""
	if ok {
		ownerName, _ = ownerRecord["name"].(string)
	}
	if !ok || ownerName == "" {
		return MarketplaceManifest{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestNoOwner", nil),
		}
	}
	pluginsValue, ok := record["plugins"].([]any)
	if !ok {
		return MarketplaceManifest{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestPluginsNotList", nil),
		}
	}
	plugins := make([]MarketplacePluginEntry, 0, len(pluginsValue))
	for _, candidate := range pluginsValue {
		entry, err := parseMarketplaceEntry(candidate)
		if err != nil {
			return MarketplaceManifest{}, err
		}
		plugins = append(plugins, entry)
	}
	manifest := MarketplaceManifest{
		Name:    name,
		Owner:   MarketplaceAuthor{Name: ownerName},
		Plugins: plugins,
	}
	if email, ok := ownerRecord["email"].(string); ok {
		manifest.Owner.Email = email
	}
	if url, ok := ownerRecord["url"].(string); ok {
		manifest.Owner.URL = url
	}
	if metadata, ok := record["metadata"].(map[string]any); ok {
		manifest.Metadata = &MarketplaceMetadata{}
		manifest.Metadata.PluginRoot, _ = metadata["pluginRoot"].(string)
		manifest.Metadata.Version, _ = metadata["version"].(string)
		manifest.Metadata.Description, _ = metadata["description"].(string)
	}
	if force, ok := record["forceRemoveDeletedPlugins"].(bool); ok && force {
		manifest.ForceRemoveDeletedPlugins = true
	}
	manifest.AllowCrossMarketplaceDependenciesOn = parseStringList(record["allowCrossMarketplaceDependenciesOn"])
	return manifest, nil
}

func defaultRunCommand(file string, args []string, options CommandOptions) (CommandResult, error) {
	cmd := exec.Command(file, args...)
	if options.Cwd != "" {
		cmd.Dir = options.Cwd
	}
	env := os.Environ()
	for key, value := range options.Env {
		env = append(env, key+"="+value)
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			code = 127
		} else {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				code = 1
			}
		}
	}
	return CommandResult{Code: code, Stdout: stdout.String(), Stderr: stderr.String()}, nil
}

func probeGitHubSSH(run CommandRunner) bool {
	probe, err := run(
		"ssh",
		[]string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=2", "-o", "StrictHostKeyChecking=yes", "git@github.com"},
		CommandOptions{Env: map[string]string{}},
	)
	if err != nil {
		if probe.Code == 0 {
			probe.Code = 1
		}
		if probe.Stderr == "" {
			probe.Stderr = err.Error()
		}
	}
	// GitHub 用退出码 1 加一段 banner 回应认证成功；其它形状都按没有可用密钥处理。
	return strings.Contains(probe.Stderr, "successfully authenticated") ||
		strings.Contains(probe.Stdout, "successfully authenticated")
}

// CreateDefaultDeps 返回生产环境的市场依赖实现。
func CreateDefaultDeps() MarketplaceDeps {
	run := CommandRunner(defaultRunCommand)
	gitAvailable := sync.OnceValue(func() bool {
		result, err := run("git", []string{"--version"}, CommandOptions{})
		return err == nil && result.Code == 0
	})
	sshConfigured := sync.OnceValue(func() bool { return probeGitHubSSH(run) })
	return MarketplaceDeps{
		Run: run,
		FetchJSON: func(rawURL string, headers map[string]string) (any, error) {
			// 市场 URL 来自运维的市场来源配置；守卫接受有意配置的自建端点。
			if _, err := util.AssertConfiguredHTTPURL(rawURL); err != nil {
				return nil, err
			}
			request, err := http.NewRequest(http.MethodGet, rawURL, nil)
			if err != nil {
				return nil, err
			}
			for key, value := range headers {
				request.Header.Set(key, value)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			response, err := http.DefaultClient.Do(request.WithContext(ctx))
			if err != nil {
				return nil, err
			}
			defer response.Body.Close()
			if response.StatusCode < 200 || response.StatusCode >= 300 {
				return nil, fmt.Errorf("HTTP %d from %s", response.StatusCode, rawURL)
			}
			body, err := io.ReadAll(io.LimitReader(response.Body, util.DefaultMaxJSONBytes+1))
			if err != nil {
				return nil, err
			}
			return util.ParseJSONWithLimits[any](string(body), util.JsonParseLimits{})
		},
		GitAvailable:           gitAvailable,
		SSHConfiguredForGitHub: func() (bool, error) { return sshConfigured(), nil },
	}
}

// AddMarketplaceResult 是添加市场的结果。
type AddMarketplaceResult struct {
	Marketplace KnownMarketplace
	Manifest    MarketplaceManifest
	Reused      bool
}

// AddMarketplace 拉取或复用市场、校验返回内容并登记。只有校验通过才写注册表，
// 畸形的远端清单不会留下半个已知市场。
func AddMarketplace(name string, source MarketplaceSource, deps MarketplaceDeps, registeredName string) (AddMarketplaceResult, error) {
	if deps.Run == nil {
		deps = CreateDefaultDeps()
	}
	resolved, err := ResolveMarketplaceSource(source, name, deps, nil)
	if err != nil {
		return AddMarketplaceResult{}, err
	}
	if _, err := os.Stat(resolved.ManifestPath); err != nil {
		return AddMarketplaceResult{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestNotFound", map[string]any{"path": resolved.ManifestPath}),
		}
	}
	raw, err := os.ReadFile(resolved.ManifestPath)
	if err != nil {
		return AddMarketplaceResult{}, err
	}
	parsed, err := util.ParseJSONWithLimits[any](string(raw), util.JsonParseLimits{})
	if err != nil {
		return AddMarketplaceResult{}, err
	}
	manifest, err := ParseMarketplaceManifest(parsed, registeredName)
	if err != nil {
		return AddMarketplaceResult{}, err
	}
	if IsReservedMarketplaceName(manifest.Name) && !isOfficialSource(source) {
		return AddMarketplaceResult{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestOfficialOnly", map[string]any{"name": manifest.Name}),
		}
	}
	installLocation, err := filepath.Abs(resolved.ManifestPath)
	if err != nil {
		installLocation = resolved.ManifestPath
	}
	entry := KnownMarketplace{
		Source:          source,
		InstallLocation: installLocation,
		LastUpdated:     time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		ManifestDigest:  ManifestDigest(resolved.ManifestPath),
	}
	if _, err := RememberMarketplace(name, entry); err != nil {
		return AddMarketplaceResult{}, err
	}
	return AddMarketplaceResult{Marketplace: entry, Manifest: manifest, Reused: resolved.Reused}, nil
}

// pluginInstallDepsFromMarketplace 把市场依赖适配成安装器（同包 16.2 线程）的依赖形状。
func pluginInstallDepsFromMarketplace(deps MarketplaceDeps) PluginInstallDeps {
	var run func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error)
	if deps.Run != nil {
		run = func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
			result, err := deps.Run(file, args, CommandOptions{Cwd: options.Cwd, Env: options.Env})
			return PluginCommandResult{Code: result.Code, Stdout: result.Stdout, Stderr: result.Stderr}, err
		}
	}
	var fetchArchive func(rawURL string) (*http.Response, error)
	if deps.FetchArchive != nil {
		fetchArchive = func(rawURL string) (*http.Response, error) {
			return deps.FetchArchive(rawURL, &util.HTTPRequestInit{})
		}
	}
	return PluginInstallDeps{
		Run:                    run,
		FetchJson:              deps.FetchJSON,
		FetchArchive:           fetchArchive,
		GitAvailable:           deps.GitAvailable,
		SSHConfiguredForGitHub: deps.SSHConfiguredForGitHub,
	}
}

// MarketplaceRefresh 是一次市场刷新的摘要。
type MarketplaceRefresh struct {
	Name           string            `json:"name"`
	Changed        bool              `json:"changed"`
	UpdatedPlugins []RefreshedPlugin `json:"updatedPlugins"`
	Failed         []RefreshFailure  `json:"failed"`
}

// RefreshedPlugin 是一次刷新升级的插件。
type RefreshedPlugin struct {
	ID   string `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`
}

// RefreshFailure 是刷新时某个插件升级失败。
type RefreshFailure struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

// RefreshOptions 是刷新选项。
type RefreshOptions struct {
	// UpdatePlugins 为 nil 时默认升级已安装插件；显式 false 时只检查变化。
	UpdatePlugins *bool
}

// ManifestDigest 返回清单文件的 sha256 摘要。
func ManifestDigest(filePath string) string {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// RefreshMarketplace 重新读取市场，并在未禁用时把已安装插件升级到新清单声明的版本。
// 旧插件列表在重拉前读取，让消失的插件能被报告而不是从摘要里静默消失。
func RefreshMarketplace(name string, deps MarketplaceDeps, options RefreshOptions) (MarketplaceRefresh, error) {
	known, err := LoadKnownMarketplaces()
	if err != nil {
		return MarketplaceRefresh{}, err
	}
	record, ok := known[name]
	if !ok {
		return MarketplaceRefresh{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.noMarketplace", map[string]any{"name": name}),
		}
	}
	if deps.Run == nil {
		deps = CreateDefaultDeps()
	}
	// 刷新就是为了看有什么变化，因此不走复用捷径。
	resolved, err := ResolveMarketplaceSource(record.Source, name, deps, nil)
	if err != nil {
		return MarketplaceRefresh{}, err
	}
	if _, err := os.Stat(resolved.ManifestPath); err != nil {
		return MarketplaceRefresh{}, &MarketplaceManifestError{
			Message: i18n.T("plugins.manifestNotFound", map[string]any{"path": resolved.ManifestPath}),
		}
	}
	raw, err := os.ReadFile(resolved.ManifestPath)
	if err != nil {
		return MarketplaceRefresh{}, err
	}
	parsed, err := util.ParseJSONWithLimits[any](string(raw), util.JsonParseLimits{})
	if err != nil {
		return MarketplaceRefresh{}, err
	}
	manifest, err := ParseMarketplaceManifest(parsed, "")
	if err != nil {
		return MarketplaceRefresh{}, err
	}
	installLocation, err := filepath.Abs(resolved.ManifestPath)
	if err != nil {
		installLocation = resolved.ManifestPath
	}
	digest := ManifestDigest(resolved.ManifestPath)
	updated := record
	updated.InstallLocation = installLocation
	updated.LastUpdated = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	updated.ManifestDigest = digest
	if _, err := RememberMarketplace(name, updated); err != nil {
		return MarketplaceRefresh{}, err
	}
	summary := MarketplaceRefresh{
		Name:           name,
		Changed:        digest != record.ManifestDigest,
		UpdatedPlugins: []RefreshedPlugin{},
		Failed:         []RefreshFailure{},
	}
	if options.UpdatePlugins != nil && !*options.UpdatePlugins {
		return summary, nil
	}
	suffix := "@" + name
	installed, err := LoadInstalledPlugins()
	if err != nil {
		return MarketplaceRefresh{}, err
	}
	ids := make([]string, 0, len(installed.Plugins))
	for id := range installed.Plugins {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if !strings.HasSuffix(id, suffix) {
			continue
		}
		pluginName := id[:len(id)-len(suffix)]
		var entry *MarketplacePluginEntry
		for i := range manifest.Plugins {
			if manifest.Plugins[i].Name == pluginName {
				entry = &manifest.Plugins[i]
				break
			}
		}
		if entry == nil {
			continue
		}
		target := entry.Version
		if target == "" {
			target = "0.0.0"
		}
		recordedVersion := ""
		if installations := installed.Plugins[id]; len(installations) > 0 {
			recordedVersion = installations[0].Version
		}
		if recordedVersion == target {
			continue
		}
		if _, err := InstallPlugin(name, pluginName, pluginInstallDepsFromMarketplace(deps)); err != nil {
			summary.Failed = append(summary.Failed, RefreshFailure{ID: id, Message: err.Error()})
			continue
		}
		from := recordedVersion
		if from == "" {
			from = "unknown"
		}
		summary.UpdatedPlugins = append(summary.UpdatedPlugins, RefreshedPlugin{ID: id, From: from, To: target})
	}
	return summary, nil
}
