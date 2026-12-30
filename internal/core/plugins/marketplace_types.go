// 插件市场的磁盘数据形状：与 core/plugins/directories.ts 镜像的目录布局字段兼容，
// 其他工具写出的插件树可以直接读取，无需迁移。
//
// 来源：core/plugins/marketplaceTypes.ts
package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// MarketplaceSource 是市场来源的联合声明，按 Type 字段区分具体形状。
type MarketplaceSource struct {
	Source      string            `json:"source"`
	URL         string            `json:"url,omitempty"`
	Repo        string            `json:"repo,omitempty"`
	Ref         string            `json:"ref,omitempty"`
	Path        string            `json:"path,omitempty"`
	SparsePaths []string          `json:"sparsePaths,omitempty"`
	Package     string            `json:"package,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
}

// KnownMarketplace 是注册表里一条已知市场记录。
type KnownMarketplace struct {
	Source MarketplaceSource `json:"source"`
	// InstallLocation 是市场清单在磁盘上的绝对路径。
	InstallLocation string `json:"installLocation"`
	LastUpdated     string `json:"lastUpdated"`
	AutoUpdate      *bool  `json:"autoUpdate,omitempty"`
	// ManifestDigest 是上次读取时清单的摘要；本地来源的清单就是文件本身，
	// 只有保存摘要才能判断刷新是否带来了变化。
	ManifestDigest string `json:"manifestDigest,omitempty"`
}

// KnownMarketplacesFile 是 known_marketplaces.json 的内容。
type KnownMarketplacesFile = map[string]KnownMarketplace

// InstallationScope 是插件安装范围。
type InstallationScope = string

// PluginInstallationEntry 是一个作用域下的安装记录。
type PluginInstallationEntry struct {
	Scope        InstallationScope `json:"scope"`
	InstallPath  string            `json:"installPath"`
	ProjectPath  string            `json:"projectPath,omitempty"`
	Version      string            `json:"version,omitempty"`
	InstalledAt  string            `json:"installedAt,omitempty"`
	LastUpdated  string            `json:"lastUpdated,omitempty"`
	GitCommitSha string            `json:"gitCommitSha,omitempty"`
}

// InstalledPluginsFile 是 installed_plugins.json 的信封；内存与写出始终是版本 2。
type InstalledPluginsFile struct {
	Version int                                  `json:"version"`
	Plugins map[string][]PluginInstallationEntry `json:"plugins"`
}

// MarketplaceAuthor 是市场清单的作者/所有者。
type MarketplaceAuthor struct {
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
	URL   string `json:"url,omitempty"`
}

// PluginSource 是插件来源：字符串（相对路径或 URL）或对象声明。
type PluginSource struct {
	// RawString 非空时表示字符串形式来源，其余字段忽略。
	RawString *string `json:"-"`
	Source    string  `json:"source,omitempty"`
	Package   string  `json:"package,omitempty"`
	Version   string  `json:"version,omitempty"`
	Registry  string  `json:"registry,omitempty"`
	Repo      string  `json:"repo,omitempty"`
	Ref       string  `json:"ref,omitempty"`
	URL       string  `json:"url,omitempty"`
	Type      string  `json:"type,omitempty"`
	Sha256    string  `json:"sha256,omitempty"`
	Path      string  `json:"path,omitempty"`
}

// UnmarshalJSON 同时接受字符串与对象两种来源写法。
func (p *PluginSource) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return err
		}
		p.RawString = &text
		return nil
	}
	type plain PluginSource
	var value plain
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return err
	}
	*p = PluginSource(value)
	p.RawString = nil
	return nil
}

// MarshalJSON 原样写回字符串或对象形状。
func (p PluginSource) MarshalJSON() ([]byte, error) {
	if p.RawString != nil {
		return json.Marshal(*p.RawString)
	}
	type plain PluginSource
	return json.Marshal(plain(p))
}

// MarketplacePluginEntry 是市场清单里的一个插件条目。
type MarketplacePluginEntry struct {
	Name             string             `json:"name"`
	Source           PluginSource       `json:"source"`
	Version          string             `json:"version,omitempty"`
	DisplayName      string             `json:"displayName,omitempty"`
	Description      string             `json:"description,omitempty"`
	Icon             string             `json:"icon,omitempty"`
	Category         string             `json:"category,omitempty"`
	Tags             []string           `json:"tags,omitempty"`
	Author           *MarketplaceAuthor `json:"author,omitempty"`
	Homepage         string             `json:"homepage,omitempty"`
	Dependencies     []string           `json:"dependencies,omitempty"`
	PublisherType    string             `json:"publisherType,omitempty"`
	ComponentTypes   []string           `json:"componentTypes,omitempty"`
	RequiresPaidPlan bool               `json:"requiresPaidPlan,omitempty"`
	DisplayNameI18n  map[string]string  `json:"displayNameI18n,omitempty"`
	DescriptionI18n  map[string]string  `json:"descriptionI18n,omitempty"`
}

// MarketplaceMetadata 是市场清单的元数据。
type MarketplaceMetadata struct {
	PluginRoot  string `json:"pluginRoot,omitempty"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
}

// MarketplaceManifest 是 marketplace.json 的解析结果。
type MarketplaceManifest struct {
	Name                                string                   `json:"name"`
	Owner                               MarketplaceAuthor        `json:"owner"`
	Plugins                             []MarketplacePluginEntry `json:"plugins"`
	Metadata                            *MarketplaceMetadata     `json:"metadata,omitempty"`
	ForceRemoveDeletedPlugins           bool                     `json:"forceRemoveDeletedPlugins,omitempty"`
	AllowCrossMarketplaceDependenciesOn []string                 `json:"allowCrossMarketplaceDependenciesOn,omitempty"`
}

// PluginIDPattern 是 "name@marketplace" 标识格式。
var PluginIDPattern = regexp.MustCompile(`(?i)^[a-z0-9][-a-z0-9._]*@[a-z0-9][-a-z0-9._]*$`)

// IsPluginID 报告 value 是否是合法的插件标识。
func IsPluginID(value string) bool {
	return PluginIDPattern.MatchString(value)
}

// SplitPluginID 拆分 "name@marketplace"；不合法时返回错误。
func SplitPluginID(id string) (string, string, error) {
	at := strings.LastIndex(id, "@")
	if at <= 0 {
		return "", "", errors.New(i18n.T("plugins.notAPluginId", map[string]any{"id": id}))
	}
	return id[:at], id[at+1:], nil
}

// SanitizeSegment 由同包 16.2 线程的 plugin_install_source.go 定义（实现等价），这里直接复用。

// IsSameSource 比较两个市场来源是否相同（按规范 JSON 形状比较）。
func IsSameSource(a *MarketplaceSource, b MarketplaceSource) bool {
	if a == nil || a.Source != b.Source {
		return false
	}
	left, errLeft := json.Marshal(*a)
	right, errRight := json.Marshal(b)
	if errLeft != nil || errRight != nil {
		return false
	}
	return bytes.Equal(left, right)
}
