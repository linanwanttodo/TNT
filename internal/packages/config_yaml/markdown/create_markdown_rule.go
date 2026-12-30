// 生成 rule markdown（带 YAML frontmatter），并对 rule 名做文件名清洗。
//
// 来源：packages/config-yaml/src/markdown/createMarkdownRule.ts
package markdown

import (
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// RULE_FILE_EXTENSION 是 rule 文件扩展名。
const RULE_FILE_EXTENSION = "md"

var (
	nonFilenameChars = regexp.MustCompile(`[^a-z0-9\s-]`)
	whitespaceRun    = regexp.MustCompile(`\s+`)
	edgeDashes       = regexp.MustCompile(`^-+|-+$`)
)

// SanitizeRuleName 清洗 rule 名为文件名：仅保留小写字母/数字/空格/连字符，空格转连字符。
func SanitizeRuleName(name string) string {
	sanitized := strings.ToLower(name)
	sanitized = nonFilenameChars.ReplaceAllString(sanitized, "")
	sanitized = whitespaceRun.ReplaceAllString(sanitized, "-")
	return edgeDashes.ReplaceAllString(sanitized, "")
}

// RuleFrontmatterOutput 是生成的 frontmatter 结构；字段顺序与 TS 接口一致。
type RuleFrontmatterOutput struct {
	Globs       any     `yaml:"globs,omitempty"       json:"globs,omitempty"`
	Regex       any     `yaml:"regex,omitempty"       json:"regex,omitempty"`
	Name        *string `yaml:"name,omitempty"        json:"name,omitempty"`
	Description *string `yaml:"description,omitempty" json:"description,omitempty"`
	AlwaysApply *bool   `yaml:"alwaysApply,omitempty" json:"alwaysApply,omitempty"`
	Invokable   *bool   `yaml:"invokable,omitempty"   json:"invokable,omitempty"`
}

// CreateMarkdownWithFrontmatter 生成 "---\nfrontmatter\n---\n\nmarkdown"。
func CreateMarkdownWithFrontmatter(frontmatter RuleFrontmatterOutput, markdown string) string {
	data, err := yaml.Marshal(frontmatter)
	if err != nil {
		data = []byte("{}\n")
	}
	frontmatterStr := strings.TrimSpace(string(data))
	return "---\n" + frontmatterStr + "\n---\n\n" + markdown
}

// RuleMarkdownOptions 是 CreateRuleMarkdown 的可选字段。
type RuleMarkdownOptions struct {
	Description *string
	Globs       any // string 或 []string
	Regex       any // string 或 []string
	AlwaysApply *bool
	Invokable   *bool
}

// CreateRuleMarkdown 由 rule 内容与选项生成 rule markdown。
// name 参数与 TS 一致只用于调用签名，不写入 frontmatter。
func CreateRuleMarkdown(name string, ruleContent string, options ...RuleMarkdownOptions) string {
	var opts RuleMarkdownOptions
	if len(options) > 0 {
		opts = options[0]
	}
	frontmatter := RuleFrontmatterOutput{}
	if opts.Globs != nil {
		if s, ok := opts.Globs.(string); ok {
			frontmatter.Globs = strings.TrimSpace(s)
		} else {
			frontmatter.Globs = opts.Globs
		}
	}
	if opts.Regex != nil {
		if s, ok := opts.Regex.(string); ok {
			frontmatter.Regex = strings.TrimSpace(s)
		} else {
			frontmatter.Regex = opts.Regex
		}
	}
	if opts.Description != nil {
		frontmatter.Description = stringPtr(strings.TrimSpace(*opts.Description))
	}
	if opts.Invokable != nil {
		frontmatter.Invokable = opts.Invokable
	}
	if opts.AlwaysApply != nil {
		frontmatter.AlwaysApply = opts.AlwaysApply
	}
	return CreateMarkdownWithFrontmatter(frontmatter, ruleContent)
}
