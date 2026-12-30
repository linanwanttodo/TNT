// 按名字读取规则文件内容。
// 来源：core/tools/implementations/requestRule.ts
package implementations

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// RequestRuleImpl 是 request_rule 工具的实现。
func RequestRuleImpl(_ context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	name, err := implGetStringArg(args, "name", false)
	if err != nil {
		return nil, err
	}

	// 在配置里按名字查找规则。
	var rule *core.RuleWithSource
	for i := range extras.Config.Rules {
		if extras.Config.Rules[i].Name == name {
			rule = &extras.Config.Rules[i]
			break
		}
	}

	if rule == nil || rule.SourceFile == "" {
		return nil, util.NewTntError(
			util.TntErrorReasonRuleNotFound,
			implFormatToolError(
				fmt.Sprintf("Rule with name \"%s\" not found or has no file path", name),
				"no configured rule carries that name",
				"check the rule names in the rules configuration and pass one of them as name",
			),
		)
	}

	return []core.ContextItem{{
		Name:        rule.Name,
		Description: rule.Description,
		Content:     rule.Rule,
		URI: &core.ContextItemUri{
			Type:  "file",
			Value: rule.SourceFile,
		},
	}}, nil
}
