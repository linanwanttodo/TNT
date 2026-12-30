// 文件用途：next-edit 提示词模板注册表与 handlebars 风格渲染器（只做变量替换）。
// 来源：core/nextEdit/templating/NextEditPromptEngine.ts
package templating

import (
	"fmt"
	"regexp"

	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/nextedit"
)

// NextEditModelTemplates 按 next-edit 模型名保存提示词模板。
var NextEditModelTemplates = map[llm.NextEditModel]nextedit.NextEditTemplate{
	llm.NextEditModelMercuryCoder: {
		Template: nextedit.MercuryRecentlyViewedCodeSnippetsOpen + "\n{{{recentlyViewedCodeSnippets}}}\n" +
			nextedit.MercuryRecentlyViewedCodeSnippetsClose + "\n\n" +
			nextedit.MercuryCurrentFileContentOpen + "\ncurrent_file_path: {{{currentFilePath}}}\n" +
			"{{{currentFileContent}}}\n" + nextedit.MercuryCurrentFileContentClose + "\n\n" +
			nextedit.MercuryEditDiffHistoryOpen + "\n{{{editDiffHistory}}}\n" +
			nextedit.MercuryEditDiffHistoryClose + "\n",
	},
	llm.NextEditModelInstinct: {
		Template: nextedit.InstinctUserPromptPrefix + "\n\n### Context:\n{{{contextSnippets}}}\n\n" +
			"### User Edits:\n\n{{{editDiffHistory}}}\n\n### User Excerpt:\n{{{currentFilePath}}}\n\n" +
			"{{{currentFileContent}}}```\n### Response:",
	},
}

var templateVarRe = regexp.MustCompile(`\{\{\{\s*([^{}]*?)\s*\}\}\}|\{\{\s*([^{}]*?)\s*\}\}`)

// PromptTemplateRenderer 编译模板并按变量表渲染（对应 Handlebars.compile）。
type PromptTemplateRenderer struct {
	template string
}

// NewPromptTemplateRenderer 保存等待渲染的模板。
func NewPromptTemplateRenderer(template string) *PromptTemplateRenderer {
	return &PromptTemplateRenderer{template: template}
}

// Render 把模板里的 {{{name}}}/{{name}} 替换成变量值；缺失变量渲染为空串（与 Handlebars 一致）。
func (r *PromptTemplateRenderer) Render(vars map[string]string) string {
	return templateVarRe.ReplaceAllStringFunc(r.template, func(match string) string {
		sub := templateVarRe.FindStringSubmatch(match)
		name := sub[1]
		if name == "" {
			name = sub[2]
		}
		return vars[name]
	})
}

// GetTemplateForModel 返回模型对应的模板文本；不支持的模型返回错误。
func GetTemplateForModel(modelName llm.NextEditModel) (string, error) {
	template, ok := NextEditModelTemplates[modelName]
	if !ok {
		return "", fmt.Errorf("Model %s is not supported for next edit.", modelName)
	}
	return template.Template, nil
}
