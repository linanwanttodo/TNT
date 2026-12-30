// 规则上下文提供者：把配置中的规则文件作为子菜单条目引用。
//
// 来源：core/context/providers/RulesContextProvider.ts
package providers

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// RulesContextProvider 提供规则上下文。
type RulesContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var rulesDescription = core.ContextProviderDescription{
	Title:          "rules",
	DisplayTitle:   "Rules",
	Description:    "Mention rules files",
	Type:           core.ContextProviderTypeSubmenu,
	RenderInlineAs: "",
}

// NewRulesContextProvider 创建 rules 提供者。
func NewRulesContextProvider(options map[string]any) *RulesContextProvider {
	return &RulesContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, rulesDescription),
	}
}

// ruleID 取规则标识：slug → sourceFile → name → rule 正文。
// 仅本类内部使用；极端情况下重复会互相引用，与 TS 注释描述一致。
func ruleID(rule core.RuleWithSource) string {
	for _, value := range []string{rule.Slug, rule.SourceFile, rule.Name, rule.Rule} {
		if value != "" {
			return value
		}
	}
	return ""
}

func ruleName(rule core.RuleWithSource) string {
	for _, value := range []string{rule.Name, rule.Slug, rule.SourceFile, rule.Source} {
		if value != "" {
			return value
		}
	}
	return ""
}

func ruleDescription(rule core.RuleWithSource) string {
	if rule.Description != "" {
		return rule.Description
	}
	return rule.Name
}

func ruleURI(rule core.RuleWithSource) *core.ContextItemUri {
	if rule.SourceFile == "" {
		return nil
	}
	return &core.ContextItemUri{Type: "file", Value: rule.SourceFile}
}

// GetContextItems 按 query 命中的规则标识返回规则正文。
func (p *RulesContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	var found *core.RuleWithSource
	for i := range extras.Config.Rules {
		if ruleID(extras.Config.Rules[i]) == query {
			found = &extras.Config.Rules[i]
			break
		}
	}
	if found == nil {
		return []core.ContextItem{}, nil
	}
	return []core.ContextItem{{
		Name:        ruleName(*found),
		Content:     found.Rule,
		Description: ruleDescription(*found),
		URI:         ruleURI(*found),
	}}, nil
}

// LoadSubmenuItems 列出全部规则。
func (p *RulesContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	items := make([]core.ContextSubmenuItem, 0, len(args.Config.Rules))
	for _, rule := range args.Config.Rules {
		items = append(items, core.ContextSubmenuItem{
			ID:          ruleID(rule),
			Description: ruleDescription(rule),
			Title:       ruleName(rule),
		})
	}
	return items, nil
}
