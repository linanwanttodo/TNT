// 创建 rule 块实现：生成带 frontmatter 的规则 Markdown 并写入工作区 .tnt/rules。
// 来源：core/tools/implementations/createRuleBlock.ts
package implementations

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	coremarkdown "github.com/linanwanttodo/TNT/internal/core/config/markdown"
	configmarkdown "github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// CreateRuleBlockArgs 是创建规则块的参数（对应 TS 的 CreateRuleBlockArgs）。
type CreateRuleBlockArgs struct {
	Rule        string
	Name        string
	Globs       *string
	Regex       *string
	Description *string
	AlwaysApply *bool
}

// CreateRuleBlockImpl 对应 TS 的 createRuleBlockImpl。
func CreateRuleBlockImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	restoredArgs, err := implRestoreWriteArgs(args)
	if err != nil {
		return nil, err
	}
	name, err := implGetStringArg(restoredArgs, "name", false)
	if err != nil {
		return nil, err
	}
	rule, err := implGetStringArg(restoredArgs, "rule", false)
	if err != nil {
		return nil, err
	}
	description, err := implGetOptionalStringArg(restoredArgs, "description", false)
	if err != nil {
		return nil, err
	}
	regex, err := implGetOptionalStringArg(restoredArgs, "regex", false)
	if err != nil {
		return nil, err
	}
	globs, err := implGetOptionalStringArg(restoredArgs, "globs", false)
	if err != nil {
		return nil, err
	}
	alwaysApply, err := implGetBooleanArg(restoredArgs, "alwaysApply", false)
	if err != nil {
		return nil, err
	}

	options := configmarkdown.RuleMarkdownOptions{
		AlwaysApply: alwaysApply,
		Description: description,
	}
	if globs != nil {
		options.Globs = *globs
	}
	if regex != nil {
		options.Regex = *regex
	}
	fileContent := configmarkdown.CreateRuleMarkdown(name, rule, options)

	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	if len(workspaceDirs) == 0 {
		return nil, implErrNoWorkspaceDir()
	}
	ruleFilePath := coremarkdown.CreateRuleFilePath(workspaceDirs[0], name)

	if err := extras.IDE.WriteFile(ctx, ruleFilePath, fileContent); err != nil {
		return nil, err
	}
	if err := extras.IDE.OpenFile(ctx, ruleFilePath); err != nil {
		return nil, err
	}

	descriptionText := ""
	if description != nil {
		descriptionText = *description
	}
	return []core.ContextItem{{
		Name:        "New Rule Block",
		Description: descriptionText,
		URI: &core.ContextItemUri{
			Type:  "file",
			Value: ruleFilePath,
		},
		Content: "Rule created successfully",
	}}, nil
}
