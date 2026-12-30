// 宿主注入插件贡献的桥接层：核心只合并宿主（CLI 与 VS Code 扩展）发现的插件贡献，
// 并提供把插件命令转成斜杠命令的辅助函数。
//
// 来源：core/plugins/pluginContributions.ts
package plugins

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PluginCommandContribution 是插件贡献的斜杠命令。
type PluginCommandContribution struct {
	Name        string
	Description string
	Content     string
}

// PluginSkillContribution 是插件贡献的技能。
type PluginSkillContribution struct {
	Name        string
	Description string
	// Path 是插件 SKILL.md 的绝对路径。
	Path string
	// Group 是目录分组，通常是贡献插件的名字。
	Group            string
	GroupDescription string
}

// PluginContributions 是插件贡献集合。
type PluginContributions struct {
	Commands   []PluginCommandContribution
	Skills     []PluginSkillContribution
	MCPServers map[string]any
}

// PluginContributionsProvider 由宿主注册，返回当前插件贡献。
type PluginContributionsProvider func() *PluginContributions

var pluginContributionsProvider PluginContributionsProvider

// SetPluginContributionsProvider 注册宿主提供的插件贡献读取函数；传 nil 取消注册。
func SetPluginContributionsProvider(next PluginContributionsProvider) {
	pluginContributionsProvider = next
}

// GetPluginContributions 返回宿主注册的插件贡献；宿主未注册或读取失败时返回 nil。
func GetPluginContributions() (contributions *PluginContributions) {
	if pluginContributionsProvider == nil {
		return nil
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			util.GetLogger().Warn("Failed to read plugin contributions", map[string]any{"error": recovered})
			contributions = nil
		}
	}()
	return pluginContributionsProvider()
}

// PluginCommandToSlashCommand 把插件命令转成带来源的斜杠命令（来源为 plugin-command）。
func PluginCommandToSlashCommand(command PluginCommandContribution) core.SlashCommandWithSource {
	return core.SlashCommandWithSource{
		SlashCommandDescription: core.SlashCommandDescription{
			Name:        command.Name,
			Description: command.Description,
			Prompt:      StripFrontmatter(command.Content),
		},
		Source: "plugin-command",
	}
}

var frontmatterPrefixPattern = regexp.MustCompile(`(?s)^---\r?\n.*?\r?\n---\r?\n`)

// StripFrontmatter 去掉 markdown 头部 frontmatter，保留正文并去掉前导空白。
func StripFrontmatter(content string) string {
	stripped := frontmatterPrefixPattern.ReplaceAllString(content, "")
	return strings.TrimLeftFunc(stripped, unicode.IsSpace)
}
