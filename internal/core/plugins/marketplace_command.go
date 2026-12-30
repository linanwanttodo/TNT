// `/plugin marketplace ...` 命令：解析来源字符串、列出/添加/刷新/移除市场并生成文案。
//
// 来源：core/plugins/marketplaceCommand.ts
package plugins

import (
	"errors"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

var (
	githubShorthandPattern = regexp.MustCompile(`^[A-Za-z0-9][\w.-]*/[A-Za-z0-9][\w.-]*$`)
	marketplaceNameUnsafe  = regexp.MustCompile(`[^a-zA-Z0-9._-]`)
	npmScopePrefixPattern  = regexp.MustCompile(`^@[^/]+/`)
)

// ParseMarketplaceSource 把用户输入的来源字符串解析成 MarketplaceSource。
func ParseMarketplaceSource(value string) (MarketplaceSource, error) {
	colon := strings.Index(value, ":")
	kind := ""
	rest := ""
	if colon != -1 {
		kind = value[:colon]
		rest = value[colon+1:]
	}
	switch kind {
	case "github", "git", "url", "npm":
		switch kind {
		case "url", "git":
			return MarketplaceSource{Source: kind, URL: rest}, nil
		case "npm":
			return MarketplaceSource{Source: "npm", Package: rest}, nil
		case "github":
			return MarketplaceSource{Source: "github", Repo: rest}, nil
		}
	case "directory", "file":
		absolute, err := filepath.Abs(rest)
		if err != nil {
			absolute = rest
		}
		return MarketplaceSource{Source: kind, Path: absolute}, nil
	}
	// 裸文件系统路径是目录市场；要在 owner/repo 简写之前判断，否则 "./local" 会被当成仓库。
	if strings.HasPrefix(value, "/") || strings.HasPrefix(value, "./") || strings.HasPrefix(value, "../") {
		absolute, err := filepath.Abs(value)
		if err != nil {
			absolute = value
		}
		return MarketplaceSource{Source: "directory", Path: absolute}, nil
	}
	// `owner/repo` 是用户输入托管目录最常用的形状。
	if githubShorthandPattern.MatchString(value) {
		return MarketplaceSource{Source: "github", Repo: value}, nil
	}
	return MarketplaceSource{}, errors.New(i18n.T("plugins.unrecognizedMarketplaceSource", map[string]any{
		"value": value,
		"kinds": "directory:<value>, file:<value>, url:<value>, github:<value>, git:<value>, npm:<value>",
	}))
}

// MarketplaceCommandResult 是命令的文本输出。
type MarketplaceCommandResult struct {
	Output string
}

func sortedMarketplaceNames() ([]string, error) {
	known, err := LoadKnownMarketplaces()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(known))
	for name := range known {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// RunMarketplaceCommand 处理 `/plugin marketplace ...`。市场名是用户选的注册表键，
// 因此 `add team /srv/market` 与 `add team owner/repo` 指向同一个槽位。
func RunMarketplaceCommand(args []string) (MarketplaceCommandResult, error) {
	action := ""
	var rest []string
	if len(args) > 0 {
		action = args[0]
		rest = args[1:]
	}
	switch action {
	case "ls":
		action = "list"
	case "update":
		action = "refresh"
	case "rm":
		action = "remove"
	case "help", "--help", "-h":
		return MarketplaceCommandResult{Output: i18n.T("plugin.marketplace.usage", nil)}, nil
	}

	if action == "list" || action == "" {
		known, err := LoadKnownMarketplaces()
		if err != nil {
			return MarketplaceCommandResult{}, err
		}
		names := make([]string, 0, len(known))
		for name := range known {
			names = append(names, name)
		}
		sort.Strings(names)
		if len(names) == 0 {
			return MarketplaceCommandResult{Output: i18n.T("plugin.marketplace.empty", nil)}, nil
		}
		lines := make([]string, 0, len(names))
		for _, name := range names {
			entry := known[name]
			detail := DescribeMarketplaceSource(entry.Source)
			lines = append(lines, name+" - "+detail+" (updated "+entry.LastUpdated+")")
		}
		return MarketplaceCommandResult{Output: strings.Join(lines, "\n")}, nil
	}

	if action == "add" {
		nameOrSource := ""
		maybeSource := ""
		if len(rest) > 0 {
			nameOrSource = rest[0]
		}
		if len(rest) > 1 {
			maybeSource = rest[1]
		}
		if nameOrSource == "" {
			return MarketplaceCommandResult{Output: i18n.T("plugin.marketplace.addUsage", nil)}, nil
		}
		rawSource := nameOrSource
		if maybeSource != "" {
			rawSource = maybeSource
		}
		name := nameOrSource
		if maybeSource == "" {
			name = SuggestedMarketplaceName(rawSource)
		}
		source, err := ParseMarketplaceSource(rawSource)
		if err != nil {
			return MarketplaceCommandResult{Output: i18n.T("plugin.marketplace.addFailed", map[string]any{"message": err.Error()})}, nil
		}
		result, err := AddMarketplace(name, source, CreateDefaultDeps(), "")
		if err != nil {
			return MarketplaceCommandResult{Output: i18n.T("plugin.marketplace.addFailed", map[string]any{"message": err.Error()})}, nil
		}
		key := "plugin.marketplace.added"
		if result.Reused {
			key = "plugin.marketplace.addedReused"
		}
		return MarketplaceCommandResult{Output: i18n.T(key, map[string]any{
			"name":  name,
			"count": len(result.Manifest.Plugins),
		})}, nil
	}

	if action == "refresh" {
		registered, err := sortedMarketplaceNames()
		if err != nil {
			return MarketplaceCommandResult{}, err
		}
		targets := registered
		if len(rest) > 0 && rest[0] != "" {
			targets = []string{rest[0]}
		}
		if len(targets) == 0 {
			return MarketplaceCommandResult{Output: i18n.T("plugin.marketplace.empty", nil)}, nil
		}
		lines := make([]string, 0)
		for _, target := range targets {
			summary, err := RefreshMarketplace(target, CreateDefaultDeps(), RefreshOptions{})
			if err != nil {
				lines = append(lines, i18n.T("plugin.marketplace.refreshFailed", map[string]any{
					"name":    target,
					"message": err.Error(),
				}))
				continue
			}
			if summary.Changed {
				lines = append(lines, i18n.T("plugin.marketplace.refreshed", map[string]any{
					"name":    summary.Name,
					"updated": len(summary.UpdatedPlugins),
				}))
			} else {
				lines = append(lines, i18n.T("plugin.marketplace.unchanged", map[string]any{"name": summary.Name}))
			}
			for _, failure := range summary.Failed {
				lines = append(lines, i18n.T("plugin.marketplace.refreshUpdateFailed", map[string]any{
					"id":      failure.ID,
					"message": failure.Message,
				}))
			}
		}
		return MarketplaceCommandResult{Output: strings.Join(lines, "\n")}, nil
	}

	if action == "remove" {
		name := ""
		if len(rest) > 0 {
			name = rest[0]
		}
		if name == "" {
			return MarketplaceCommandResult{Output: i18n.T("plugin.marketplace.usage", nil)}, nil
		}
		removed, err := ForgetMarketplace(name)
		if err != nil {
			return MarketplaceCommandResult{}, err
		}
		if removed != nil {
			return MarketplaceCommandResult{Output: i18n.T("plugin.marketplace.removeHint", map[string]any{"name": name})}, nil
		}
		return MarketplaceCommandResult{Output: i18n.T("plugin.marketplace.unknown", map[string]any{"name": name})}, nil
	}

	return MarketplaceCommandResult{Output: i18n.T("plugin.marketplace.unknownAction", map[string]any{"action": action})}, nil
}

// DescribeMarketplaceSource 返回来源的一行描述。
func DescribeMarketplaceSource(source MarketplaceSource) string {
	switch source.Source {
	case "directory":
		return "directory " + source.Path
	case "file":
		return "file " + source.Path
	case "url":
		return "url " + source.URL
	case "github":
		return "github " + source.Repo
	case "git":
		return "git " + source.URL
	case "npm":
		return "npm " + source.Package
	default:
		return source.Source
	}
}

// SuggestedMarketplaceName 从来源推导默认市场名。
func SuggestedMarketplaceName(rawSource string) string {
	parsed, err := ParseMarketplaceSource(rawSource)
	value := ""
	if err == nil {
		switch {
		case parsed.Repo != "":
			parts := strings.Split(parsed.Repo, "/")
			value = parts[len(parts)-1]
		case parsed.URL != "":
			if parsedURL, err := url.Parse(parsed.URL); err == nil {
				value = parsedURL.Hostname()
			}
		case parsed.Package != "":
			value = npmScopePrefixPattern.ReplaceAllString(parsed.Package, "")
		case parsed.Path != "":
			value = filepath.Base(parsed.Path)
		}
	}
	if value == "" {
		value = "marketplace"
	}
	return marketplaceNameUnsafe.ReplaceAllString(value, "-")
}
