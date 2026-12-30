// 插件市场与已安装插件的注册表读写（known_marketplaces.json / installed_plugins.json），
// 含路径穿越守卫与损坏文件的明确报错。
//
// 来源：core/plugins/marketplaceRegistry.ts
package plugins

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MarketplaceRegistryError 是注册表校验/读写失败。
type MarketplaceRegistryError struct {
	Message string
}

func (e *MarketplaceRegistryError) Error() string { return e.Message }

var marketplaceNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$`)

func assertMarketplaceName(name string) error {
	if !marketplaceNamePattern.MatchString(name) || strings.Contains(name, "..") {
		return &MarketplaceRegistryError{
			Message: i18n.T("plugins.unsafeMarketplaceName", map[string]any{"name": strconvQuote(name)}),
		}
	}
	return nil
}

func strconvQuote(name string) string {
	data, err := json.Marshal(name)
	if err != nil {
		return `"` + name + `"`
	}
	return string(data)
}

func marshalJSONPretty(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// AssertInsideCache 拒绝把后续会被清理的位置解析到市场缓存之外。
// file 与 directory 来源可以位于用户拥有的任意目录，因此只守卫注册表会删除的路径。
func AssertInsideCache(root, target string) error {
	resolvedRoot, err := filepath.Abs(root)
	if err != nil {
		resolvedRoot = root
	}
	resolvedTarget, err := filepath.Abs(target)
	if err != nil {
		resolvedTarget = target
	}
	if resolvedTarget != resolvedRoot && !strings.HasPrefix(resolvedTarget, resolvedRoot+string(filepath.Separator)) {
		return &MarketplaceRegistryError{
			Message: i18n.T("plugins.pathOutsideCache", map[string]any{"path": target}),
		}
	}
	return nil
}

func readRegistryJSON(file string) (any, error) {
	if _, err := os.Stat(file); err != nil {
		return nil, nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	parsed, err := util.ParseJSONWithLimits[any](string(raw), util.JsonParseLimits{})
	if err != nil {
		return nil, &MarketplaceRegistryError{
			Message: i18n.T("plugins.corruptedRegistry", map[string]any{
				"file":    file,
				"message": err.Error(),
			}),
		}
	}
	return parsed, nil
}

func writeRegistryJSON(file string, data any) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	encoded, err := marshalJSONPretty(data)
	if err != nil {
		return err
	}
	// 先写临时文件再替换，避免中断的保存把注册表截断。
	temporary := file + ".tmp"
	if err := os.WriteFile(temporary, encoded, 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, file)
}

// LoadKnownMarketplaces 读取已知市场注册表；文件缺失时返回空表，损坏时报错。
func LoadKnownMarketplaces() (KnownMarketplacesFile, error) {
	parsed, err := readRegistryJSON(GetKnownMarketplacesPath())
	if err != nil {
		return KnownMarketplacesFile{}, err
	}
	raw, ok := parsed.(map[string]any)
	if !ok || raw == nil {
		return KnownMarketplacesFile{}, nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return KnownMarketplacesFile{}, err
	}
	result := KnownMarketplacesFile{}
	if err := json.Unmarshal(data, &result); err != nil {
		return KnownMarketplacesFile{}, err
	}
	return result, nil
}

// SaveKnownMarketplaces 先校验每个市场名再写出注册表。
func SaveKnownMarketplaces(marketplaces KnownMarketplacesFile) error {
	for name := range marketplaces {
		if err := assertMarketplaceName(name); err != nil {
			return err
		}
	}
	return writeRegistryJSON(GetKnownMarketplacesPath(), marketplaces)
}

// RememberMarketplace 插入或替换一条记录，并返回之前的记录，
// 让调用方能区分首次添加与重复添加、在来源未变时复用检出。
func RememberMarketplace(name string, entry KnownMarketplace) (*KnownMarketplace, error) {
	if err := assertMarketplaceName(name); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(entry.InstallLocation) {
		return nil, &MarketplaceRegistryError{
			Message: i18n.T("plugins.installLocationAbsolute", map[string]any{"path": entry.InstallLocation}),
		}
	}
	all, err := LoadKnownMarketplaces()
	if err != nil {
		return nil, err
	}
	var previous *KnownMarketplace
	if existing, ok := all[name]; ok {
		copied := existing
		previous = &copied
	}
	absolute, err := filepath.Abs(entry.InstallLocation)
	if err != nil {
		absolute = entry.InstallLocation
	}
	entry.InstallLocation = absolute
	all[name] = entry
	if err := SaveKnownMarketplaces(all); err != nil {
		return nil, err
	}
	return previous, nil
}

// ForgetMarketplace 删除一条市场记录；不存在返回 nil。
func ForgetMarketplace(name string) (*KnownMarketplace, error) {
	if err := assertMarketplaceName(name); err != nil {
		return nil, err
	}
	all, err := LoadKnownMarketplaces()
	if err != nil {
		return nil, err
	}
	removed, ok := all[name]
	if !ok {
		return nil, nil
	}
	delete(all, name)
	if err := SaveKnownMarketplaces(all); err != nil {
		return nil, err
	}
	return &removed, nil
}

// LoadInstalledPlugins 读取已安装插件注册表。接受两种磁盘形状，内存与写出始终为版本 2。
func LoadInstalledPlugins() (InstalledPluginsFile, error) {
	empty := InstalledPluginsFile{Version: 2, Plugins: map[string][]PluginInstallationEntry{}}
	parsed, err := readRegistryJSON(GetInstalledPluginsPath())
	if err != nil {
		return empty, err
	}
	raw, ok := parsed.(map[string]any)
	if !ok || raw == nil {
		return empty, nil
	}
	pluginsRaw, ok := raw["plugins"].(map[string]any)
	if !ok || pluginsRaw == nil {
		return empty, nil
	}
	plugins := make(map[string][]PluginInstallationEntry, len(pluginsRaw))
	for id, value := range pluginsRaw {
		if !IsPluginID(id) {
			return empty, &MarketplaceRegistryError{
				Message: i18n.T("plugins.notAPluginId", map[string]any{"id": id}),
			}
		}
		if list, ok := value.([]any); ok {
			encoded, err := json.Marshal(list)
			if err != nil {
				return empty, err
			}
			var entries []PluginInstallationEntry
			if err := json.Unmarshal(encoded, &entries); err != nil {
				return empty, err
			}
			if entries == nil {
				entries = []PluginInstallationEntry{}
			}
			plugins[id] = entries
			continue
		}
		legacy, ok := value.(map[string]any)
		if !ok {
			continue
		}
		encoded, err := json.Marshal(legacy)
		if err != nil {
			return empty, err
		}
		var record struct {
			InstallPath  string `json:"installPath"`
			Version      string `json:"version"`
			InstalledAt  string `json:"installedAt"`
			LastUpdated  string `json:"lastUpdated"`
			GitCommitSha string `json:"gitCommitSha"`
		}
		if err := json.Unmarshal(encoded, &record); err != nil {
			return empty, err
		}
		plugins[id] = []PluginInstallationEntry{{
			Scope:        "user",
			InstallPath:  record.InstallPath,
			Version:      record.Version,
			InstalledAt:  record.InstalledAt,
			LastUpdated:  record.LastUpdated,
			GitCommitSha: record.GitCommitSha,
		}}
	}
	return InstalledPluginsFile{Version: 2, Plugins: plugins}, nil
}

// SaveInstalledPlugins 写出已安装插件注册表。
func SaveInstalledPlugins(file InstalledPluginsFile) error {
	if file.Version == 0 {
		file.Version = 2
	}
	if file.Plugins == nil {
		file.Plugins = map[string][]PluginInstallationEntry{}
	}
	return writeRegistryJSON(GetInstalledPluginsPath(), file)
}

// RecordPluginInstallation 记录一次安装；相同 scope 与 projectPath 的旧记录被替换。
func RecordPluginInstallation(id string, entry PluginInstallationEntry) error {
	if !IsPluginID(id) {
		return &MarketplaceRegistryError{
			Message: i18n.T("plugins.notAPluginId", map[string]any{"id": id}),
		}
	}
	file, err := LoadInstalledPlugins()
	if err != nil {
		return err
	}
	existing := file.Plugins[id]
	replaced := make([]PluginInstallationEntry, 0, len(existing)+1)
	for _, candidate := range existing {
		if candidate.Scope != entry.Scope || candidate.ProjectPath != entry.ProjectPath {
			replaced = append(replaced, candidate)
		}
	}
	file.Plugins[id] = append(replaced, entry)
	return SaveInstalledPlugins(file)
}

// RestorePluginInstallations 把某个 id 的安装记录恢复到之前快照（entries 为 nil 表示当时不存在）。
// 安装回滚用它只撤销本次尝试写入的记录，而不删除该 id 更早版本的记录。
func RestorePluginInstallations(id string, entries []PluginInstallationEntry) error {
	if !IsPluginID(id) {
		return &MarketplaceRegistryError{
			Message: i18n.T("plugins.notAPluginId", map[string]any{"id": id}),
		}
	}
	file, err := LoadInstalledPlugins()
	if err != nil {
		return err
	}
	if entries == nil {
		if _, exists := file.Plugins[id]; !exists {
			return nil
		}
		delete(file.Plugins, id)
	} else {
		copied := make([]PluginInstallationEntry, len(entries))
		copy(copied, entries)
		file.Plugins[id] = copied
	}
	return SaveInstalledPlugins(file)
}

// RemovePluginInstallation 删除一个 id 的全部安装记录并返回删除条数。
func RemovePluginInstallation(id string) (int, error) {
	file, err := LoadInstalledPlugins()
	if err != nil {
		return 0, err
	}
	removed, ok := file.Plugins[id]
	if !ok {
		return 0, nil
	}
	delete(file.Plugins, id)
	if err := SaveInstalledPlugins(file); err != nil {
		return 0, err
	}
	return len(removed), nil
}

// MarketplaceCheckoutDir 返回某个市场在缓存里的检出目录。
func MarketplaceCheckoutDir(name string) (string, error) {
	if err := assertMarketplaceName(name); err != nil {
		return "", err
	}
	return filepath.Join(GetMarketplacesDirectory(), name), nil
}
