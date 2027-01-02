// 正文里引用的技能/插件在发送时追加为独立引用块：只列名称、描述与文件路径，
// 正文仍保留用户自己写的短引用，不把 SKILL.md 全文塞进提示词。
package utils

import (
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/plugins"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// PluginContextPrefix 是输入框里引用一条插件上下文的 token 前缀。
const PluginContextPrefix = "plugin:"

const (
	maxReferenceEntries    = 20
	maxReferenceDescRunes  = 160
	maxReferenceBlockBytes = 4000
)

func referenceTokens(message string) (skills, plugins []string) {
	seenSkill := map[string]bool{}
	seenPlugin := map[string]bool{}
	add := func(list *[]string, seen map[string]bool, name string) {
		key := strings.ToLower(name)
		if name == "" || seen[key] {
			return
		}
		seen[key] = true
		*list = append(*list, name)
	}
	for _, field := range strings.Fields(message) {
		token := strings.TrimLeft(field, "@")
		token = strings.TrimRight(token, ".,;:!?)]}\"'")
		lower := strings.ToLower(token)
		switch {
		case strings.HasPrefix(lower, "skills:"):
			add(&skills, seenSkill, token[len("skills:"):])
		case strings.HasPrefix(lower, "skill:"):
			add(&skills, seenSkill, token[len("skill:"):])
		case strings.HasPrefix(lower, "plugins:"):
			add(&plugins, seenPlugin, token[len("plugins:"):])
		case strings.HasPrefix(lower, "plugin:"):
			add(&plugins, seenPlugin, token[len("plugin:"):])
		}
	}
	return skills, plugins
}

func truncateReferenceDescription(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) <= maxReferenceDescRunes {
		return string(runes)
	}
	return string(runes[:maxReferenceDescRunes]) + "…"
}

// AppendReferenceBlock 在消息末尾追加被引用技能/插件的结构化清单。
// 没有可解析的引用时原样返回消息。
func AppendReferenceBlock(message string) string {
	skillNames, pluginNames := referenceTokens(message)
	if len(skillNames) == 0 && len(pluginNames) == 0 {
		return message
	}
	blocks := make([]string, 0, 2)
	if len(skillNames) > 0 {
		byName := map[string]coreutils.Skill{}
		for _, skill := range coreutils.LoadMarkdownSkills().Skills {
			if skill.Enabled != nil && !*skill.Enabled {
				continue
			}
			byName[strings.ToLower(strings.TrimSpace(skill.Name))] = skill
		}
		var b strings.Builder
		b.WriteString("<referenced_skills>\n")
		b.WriteString("Skills referenced by the user. Open the SKILL.md file with the Read tool when you need its instructions; only a summary is listed here.\n")
		entries := 0
		for _, name := range skillNames {
			skill, ok := byName[strings.ToLower(name)]
			if !ok {
				continue
			}
			path := skill.AbsolutePath
			if path == "" {
				path = skill.Path
			}
			line := fmt.Sprintf("- name: %s\n  description: %s\n  path: %s\n", skill.Name, truncateReferenceDescription(skill.Description), path)
			if entries >= maxReferenceEntries || b.Len()+len(line) > maxReferenceBlockBytes {
				break
			}
			b.WriteString(line)
			entries++
		}
		if entries > 0 {
			b.WriteString("</referenced_skills>")
			blocks = append(blocks, b.String())
		}
	}
	if len(pluginNames) > 0 {
		byName := map[string]plugins.PluginSummary{}
		if cwd, err := os.Getwd(); err == nil {
			if snapshot, err := plugins.ListInstalledPlugins(cwd); err == nil {
				for _, plugin := range snapshot.Plugins {
					byName[strings.ToLower(strings.TrimSpace(plugin.Name))] = plugin
				}
			}
		}
		var b strings.Builder
		b.WriteString("<referenced_plugins>\n")
		b.WriteString("Plugins referenced by the user. Open the files under the plugin path with the Read tool when you need their instructions; only a summary is listed here.\n")
		entries := 0
		for _, name := range pluginNames {
			plugin, ok := byName[strings.ToLower(name)]
			if !ok {
				continue
			}
			line := fmt.Sprintf("- name: %s\n  description: %s\n  path: %s\n", plugin.Name, truncateReferenceDescription(plugin.Description), plugin.Path)
			if entries >= maxReferenceEntries || b.Len()+len(line) > maxReferenceBlockBytes {
				break
			}
			b.WriteString(line)
			entries++
		}
		if entries > 0 {
			b.WriteString("</referenced_plugins>")
			blocks = append(blocks, b.String())
		}
	}
	if len(blocks) == 0 {
		return message
	}
	return message + "\n\n" + strings.Join(blocks, "\n\n")
}
