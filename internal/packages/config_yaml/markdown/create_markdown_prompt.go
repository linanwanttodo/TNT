// 生成带 YAML frontmatter 的 prompt markdown 文件内容。
//
// 来源：packages/config-yaml/src/markdown/createMarkdownPrompt.ts
package markdown

import (
	"strings"

	"gopkg.in/yaml.v3"
)

// PromptFrontmatter 是 prompt 文件的 frontmatter 字段。
type PromptFrontmatter struct {
	Name        *string `yaml:"name,omitempty"        json:"name,omitempty"`
	Description *string `yaml:"description,omitempty" json:"description,omitempty"`
	Invokable   *bool   `yaml:"invokable,omitempty"   json:"invokable,omitempty"`
}

// CreateMarkdownWithPromptFrontmatter 生成 "---\nfrontmatter\n---\n\nprompt"。
func CreateMarkdownWithPromptFrontmatter(frontmatter PromptFrontmatter, prompt string) string {
	data, err := yaml.Marshal(frontmatter)
	if err != nil {
		// 字段都是简单标量，序列化不会失败；保守兜底为空对象。
		data = []byte("{}\n")
	}
	frontmatterStr := strings.TrimSpace(string(data))
	return "---\n" + frontmatterStr + "\n---\n\n" + prompt
}

// PromptMarkdownOptions 是 CreatePromptMarkdown 的可选字段。
type PromptMarkdownOptions struct {
	Description *string
	Invokable   *bool
}

// CreatePromptMarkdown 由名称与正文生成 prompt markdown。
func CreatePromptMarkdown(name string, promptContent string, options ...PromptMarkdownOptions) string {
	var opts PromptMarkdownOptions
	if len(options) > 0 {
		opts = options[0]
	}
	frontmatter := PromptFrontmatter{Name: stringPtr(strings.TrimSpace(name))}
	if opts.Description != nil {
		frontmatter.Description = stringPtr(strings.TrimSpace(*opts.Description))
	}
	if opts.Invokable != nil {
		frontmatter.Invokable = opts.Invokable
	}
	return CreateMarkdownWithPromptFrontmatter(frontmatter, promptContent)
}

func stringPtr(s string) *string { return &s }
