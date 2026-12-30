// 文件说明：工作区技能（skills）发现与链接提取工具，对应 Air 的 AirAhpSkills* 与
// AirAhpFileLinks / AirAhpIssueLinks 行为。
package hub

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// skillDirs 列出扫描技能目录时使用的候选相对路径（按顺序去重）。
var skillDirs = []string{
	filepath.Join(".tnt", "skills"),
	filepath.Join(".continue", "skills"),
	filepath.Join(".claude", "skills"),
}

// Skill 描述一个工作区技能：名称、说明与所在目录。
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
}

// ListSkills 扫描工作区内的技能目录，返回按名称排序的技能列表。
// 每个技能是一个包含 SKILL.md 的子目录，说明取 SKILL.md 中第一段非空文本。
func ListSkills(workspace string) []Skill {
	out := []Skill{}
	seen := map[string]bool{}
	for _, rel := range skillDirs {
		root := filepath.Join(workspace, rel)
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || seen[e.Name()] {
				continue
			}
			doc := filepath.Join(root, e.Name(), "SKILL.md")
			raw, err := os.ReadFile(doc)
			if err != nil {
				continue
			}
			seen[e.Name()] = true
			out = append(out, Skill{
				Name:        e.Name(),
				Description: firstSkillLine(string(raw)),
				Path:        filepath.ToSlash(filepath.Join(rel, e.Name())),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// firstSkillLine 从 SKILL.md 内容中提取用于展示的简短说明。
func firstSkillLine(content string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(strings.TrimLeft(line, "#"))
		if trimmed == "" || strings.HasPrefix(trimmed, "---") {
			continue
		}
		if len([]rune(trimmed)) > 120 {
			trimmed = string([]rune(trimmed)[:120]) + "…"
		}
		return trimmed
	}
	return ""
}

// fileLinkRe 匹配 path/to/file.ext:line 形式的文件链接。
var fileLinkRe = regexp.MustCompile(`([A-Za-z0-9_./\-]+\.(?:go|kt|java|ts|tsx|js|jsx|py|rs|md|json|yaml|yml|toml|css|html))(?::(\d+))?`)

// issueLinkRe 匹配形如 ABC-123 的 issue 链接。
var issueLinkRe = regexp.MustCompile(`\b([A-Z][A-Z0-9]{1,9}-\d+)\b`)

// ExtractFileLinks 从文本中提取文件链接（路径 + 行号），按出现顺序去重。
func ExtractFileLinks(text string) []map[string]any {
	out := []map[string]any{}
	seen := map[string]bool{}
	for _, m := range fileLinkRe.FindAllStringSubmatch(text, -1) {
		key := m[1] + ":" + m[2]
		if seen[key] {
			continue
		}
		seen[key] = true
		link := map[string]any{"path": m[1]}
		if m[2] != "" {
			link["line"] = m[2]
		}
		out = append(out, link)
	}
	return out
}

// ExtractIssueLinks 从文本中提取 issue 编号，按出现顺序去重。
func ExtractIssueLinks(text string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, m := range issueLinkRe.FindAllStringSubmatch(text, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		out = append(out, m[1])
	}
	return out
}
