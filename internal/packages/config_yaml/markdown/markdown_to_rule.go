// 解析带 YAML frontmatter 的 rule markdown，转换为 RuleObject，并处理 glob 前缀。
//
// 来源：packages/config-yaml/src/markdown/markdownToRule.ts
package markdown

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// RuleFrontmatter 是 markdown frontmatter 的原始键值（未知键保留，供上层自行读取）。
type RuleFrontmatter map[string]any

var (
	frontmatterDelimiter = regexp.MustCompile(`(?m)^---[ \t]*$`)
	pathSeparator        = regexp.MustCompile(`[/\\]`)
)

// ParseMarkdownRule 解析 markdown 内容中的 YAML frontmatter 与正文。
// 行尾统一为 \n；frontmatter 解析失败时退化为“无 frontmatter”，正文取原文。
func ParseMarkdownRule(content string) (RuleFrontmatter, string) {
	normalizedContent := strings.ReplaceAll(content, "\r\n", "\n")
	parts := frontmatterDelimiter.Split(normalizedContent, -1)

	if len(parts) >= 3 {
		frontmatterStr := parts[1]
		markdownContent := strings.Join(parts[2:], "---")
		var parsed any
		if err := yaml.Unmarshal([]byte(frontmatterStr), &parsed); err != nil {
			// 不打印 YAML 解析错误细节：错误里可能包含 frontmatter 原文。
			fmt.Fprintln(os.Stderr, "Error parsing markdown frontmatter")
			return RuleFrontmatter{}, normalizedContent
		}
		frontmatter := RuleFrontmatter{}
		if parsed != nil {
			if record, ok := parsed.(map[string]any); ok {
				frontmatter = RuleFrontmatter(record)
			} else if yamlRecord, ok := parsed.(map[any]any); ok {
				for k, v := range yamlRecord {
					if key, ok := k.(string); ok {
						frontmatter[key] = v
					}
				}
			}
		}
		return frontmatter, strings.TrimSpace(markdownContent)
	}

	return RuleFrontmatter{}, normalizedContent
}

// GetRuleName 取 frontmatter.name；否则用标识的展示名，文件标识取路径最后两段。
func GetRuleName(frontmatter RuleFrontmatter, id interfaces.PackageIdentifier) string {
	if name, ok := frontmatter["name"].(string); ok && name != "" {
		return name
	}

	displayName := interfaces.PackageIdentifierToDisplayName(id)
	if id.URIType == interfaces.URITypeFile {
		segments := pathSeparator.Split(displayName, -1)
		if len(segments) > 2 {
			segments = segments[len(segments)-2:]
		}
		nonEmpty := make([]string, 0, len(segments))
		for _, segment := range segments {
			if segment != "" {
				nonEmpty = append(nonEmpty, segment)
			}
		}
		return strings.Join(nonEmpty, "/")
	}
	return displayName
}

func getGlobPattern(globs any, relativeDir *string) any {
	if relativeDir == nil {
		return globs
	}
	dir := *relativeDir
	if strings.Contains(dir, ".tnt") {
		return globs
	}
	if !strings.HasSuffix(dir, "/") {
		dir += "/"
	}
	prepend := func(glob string) string {
		if strings.HasPrefix(glob, "**") {
			return dir + glob
		}
		return dir + "**/" + glob
	}
	if globs == nil {
		return dir + "**/*"
	}
	switch g := globs.(type) {
	case string:
		return prepend(g)
	case []string:
		out := make([]string, len(g))
		for i, glob := range g {
			out[i] = prepend(glob)
		}
		return out
	case []any:
		out := make([]any, len(g))
		for i, glob := range g {
			if s, ok := glob.(string); ok {
				out[i] = prepend(s)
			} else {
				out[i] = glob
			}
		}
		return out
	default:
		return globs
	}
}

// MarkdownToRule 把 markdown 内容转换为 rule 对象，可按目录改写 glob 前缀。
func MarkdownToRule(rule string, id interfaces.PackageIdentifier, relativePathForGlobs *string) schemas.RuleObject {
	frontmatter, markdown := ParseMarkdownRule(rule)

	out := schemas.RuleObject{
		Name: GetRuleName(frontmatter, id),
		Rule: markdown,
	}
	out.Globs = getGlobPattern(frontmatter["globs"], relativePathForGlobs)
	out.Regex = frontmatter["regex"]
	if description, ok := frontmatter["description"].(string); ok {
		out.Description = &description
	}
	if alwaysApply, ok := frontmatter["alwaysApply"].(bool); ok {
		out.AlwaysApply = &alwaysApply
	}
	if invokable, ok := frontmatter["invokable"].(bool); ok {
		out.Invokable = &invokable
	}
	if id.URIType == interfaces.URITypeFile {
		source := id.FileURI
		out.SourceFile = &source
	}
	return out
}
