// 外部插件目录的适配器：把 Claude Code 官方市场、社区目录缓存里的条目
// 转成 TNT 的插件目录（Catalog）形状。所有远端来源只接受公网 https 地址。
//
// 来源：core/plugins/externalPluginSources.ts
package plugins

import (
	"net/url"
	"regexp"
	"strings"
	"time"
)

// CatalogFailure 是目录读取失败时的错误形状。
type CatalogFailure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Catalog 是插件界面消费的外部来源投影：已知市场记录 + 清单。
type Catalog struct {
	Name     string               `json:"name"`
	Record   KnownMarketplace     `json:"record"`
	Manifest *MarketplaceManifest `json:"manifest,omitempty"`
	Failure  *CatalogFailure      `json:"failure,omitempty"`
}

// ExternalPluginSource 是本地缓存的外部插件来源。
type ExternalPluginSource struct {
	Name          string                   `json:"name"`
	Description   string                   `json:"description"`
	Entries       []MarketplacePluginEntry `json:"entries"`
	PublisherType string                   `json:"publisherType,omitempty"`
}

var (
	githubProjectURLPattern = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9._-]+)/([A-Za-z0-9._-]+)$`)
	slugUnsafePattern       = regexp.MustCompile(`[^a-z0-9._-]+`)
	slugTrimPattern         = regexp.MustCompile(`^-+|-+$`)
	private172HostPattern   = regexp.MustCompile(`^172\.(1[6-9]|2[0-9]|3[01])\.`)
)

func asMapRecord(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return record
}

func githubSource(rawURL string) *PluginSource {
	trimmed := strings.TrimSpace(rawURL)
	trimmed = strings.TrimSuffix(trimmed, ".git")
	trimmed = strings.TrimSuffix(trimmed, "/")
	match := githubProjectURLPattern.FindStringSubmatch(trimmed)
	if match == nil {
		return nil
	}
	return &PluginSource{Source: "github", Repo: match[1] + "/" + match[2]}
}

func slugify(value string) string {
	slug := strings.ToLower(value)
	slug = slugUnsafePattern.ReplaceAllString(slug, "-")
	slug = slugTrimPattern.ReplaceAllString(slug, "")
	if len(slug) > 80 {
		slug = slug[:80]
	}
	if slug == "" {
		return "plugin"
	}
	return slug
}

func isPrivateSourceHost(host string) bool {
	return host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasPrefix(host, "127.") ||
		strings.HasPrefix(host, "10.") ||
		strings.HasPrefix(host, "192.168.") ||
		strings.HasPrefix(host, "169.254.") ||
		private172HostPattern.MatchString(host) ||
		host == "::1" ||
		host == "0.0.0.0"
}

func sourceFromURL(raw string) *PluginSource {
	trimmed := strings.TrimSpace(raw)
	if github := githubSource(trimmed); github != nil {
		return github
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil
	}
	host := strings.ToLower(parsed.Hostname())
	// 只接受公网 https 地址：localhost、回环或私网地址绝不能成为抓取目标。
	if isPrivateSourceHost(host) {
		return nil
	}
	return &PluginSource{Source: "url", URL: trimmed}
}

func sourceFrom(value any) *PluginSource {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return sourceFromURL(text)
	}
	record := asMapRecord(value)
	if record == nil {
		return nil
	}
	if text, ok := record["url"].(string); ok {
		return sourceFromURL(text)
	}
	if repo, ok := record["repo"].(string); ok {
		return &PluginSource{Source: "github", Repo: repo}
	}
	if pkg, ok := record["package"].(string); ok {
		return &PluginSource{Source: "npm", Package: pkg}
	}
	return nil
}

// EntryFromDirectoryListing 把 Claude Code 社区目录的一条 listing 转成插件条目。
func EntryFromDirectoryListing(raw any) *MarketplacePluginEntry {
	listing := asMapRecord(raw)
	if listing == nil {
		return nil
	}
	name, _ := listing["name"].(string)
	if name == "" {
		return nil
	}
	release := asMapRecord(listing["release"])
	version := ""
	if release != nil {
		version, _ = release["version"].(string)
	}
	sourceRecord := asMapRecord(listing["source"])
	var repository map[string]any
	if sourceRecord != nil {
		repository = asMapRecord(sourceRecord["repository"])
	}
	repositoryURL := ""
	if repository != nil {
		repositoryURL, _ = repository["url"].(string)
	}
	source := sourceFromURL(repositoryURL)
	if source == nil {
		return nil
	}
	summary, _ := listing["summary"].(string)
	entry := MarketplacePluginEntry{
		Name:          slugify(name),
		Source:        *source,
		DisplayName:   name,
		PublisherType: "community",
	}
	if summary != "" {
		entry.Description = summary
	}
	if version != "" {
		entry.Version = version
	}
	return &entry
}

// EntryFromCatalogPlugin 把官方目录缓存里的一条插件记录转成插件条目。
func EntryFromCatalogPlugin(raw any, nameHint string) *MarketplacePluginEntry {
	plugin := asMapRecord(raw)
	if plugin == nil {
		return nil
	}
	name, _ := plugin["name"].(string)
	if name == "" {
		name = nameHint
	}
	if name == "" {
		return nil
	}
	source := sourceFrom(plugin["source"])
	if source == nil {
		return nil
	}
	entry := MarketplacePluginEntry{
		Name:          slugify(name),
		Source:        *source,
		DisplayName:   name,
		PublisherType: "official",
	}
	if description, ok := plugin["description"].(string); ok && description != "" {
		entry.Description = description
	}
	if version, ok := plugin["version"].(string); ok && version != "" {
		entry.Version = version
	}
	if icon, ok := plugin["icon"].(string); ok && icon != "" {
		entry.Icon = icon
	}
	if displayName, ok := plugin["displayName"].(string); ok {
		entry.DisplayName = displayName
	}
	return &entry
}

// UniqueEntries 按名称去重，保留首次出现的条目。
func UniqueEntries(entries []*MarketplacePluginEntry) []MarketplacePluginEntry {
	seen := map[string]struct{}{}
	result := make([]MarketplacePluginEntry, 0, len(entries))
	for _, entry := range entries {
		if entry == nil {
			continue
		}
		if _, exists := seen[entry.Name]; exists {
			continue
		}
		seen[entry.Name] = struct{}{}
		result = append(result, *entry)
	}
	return result
}

// ExternalSourceToCatalog 把外部来源转换成界面消费的目录形状。
func ExternalSourceToCatalog(source ExternalPluginSource) *Catalog {
	if len(source.Entries) == 0 {
		return nil
	}
	record := KnownMarketplace{
		Source:          MarketplaceSource{Source: "directory", Path: source.Name},
		InstallLocation: source.Name,
		LastUpdated:     time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}
	ownerName := "Community"
	if source.PublisherType == "official" {
		ownerName = "Official"
	}
	plugins := make([]MarketplacePluginEntry, len(source.Entries))
	for i, entry := range source.Entries {
		if source.PublisherType != "" {
			entry.PublisherType = source.PublisherType
		}
		plugins[i] = entry
	}
	manifest := &MarketplaceManifest{
		Name:     source.Name,
		Owner:    MarketplaceAuthor{Name: ownerName},
		Plugins:  plugins,
		Metadata: &MarketplaceMetadata{Description: source.Description},
	}
	return &Catalog{Name: source.Name, Record: record, Manifest: manifest}
}
