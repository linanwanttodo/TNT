// 可调用的 rule 块转斜杠命令。
//
// 来源：core/commands/slash/ruleBlockSlashCommand.ts
package slash

import (
	"github.com/linanwanttodo/TNT/internal/core"
)

// ConvertRuleBlockToSlashCommand 把可调用规则转换为斜杠命令；规则没有名字时
// 用规则正文前 20 个字符（超过则加省略号）当命令名。
func ConvertRuleBlockToSlashCommand(rule core.RuleWithSource) core.SlashCommandWithSource {
	name := rule.Name
	if name == "" {
		ruleRunes := []rune(rule.Rule)
		if len(ruleRunes) > 20 {
			name = string(ruleRunes[:20]) + "..."
		} else {
			name = rule.Rule
		}
	}
	return core.SlashCommandWithSource{
		SlashCommandDescription: core.SlashCommandDescription{
			Name:        name,
			Description: rule.Description,
			Prompt:      rule.Rule,
		},
		Source:     "invokable-rule",
		SourceFile: rule.SourceFile,
		Slug:       rule.Slug,
	}
}
