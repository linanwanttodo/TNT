// 用户自定义上下文提供者的适配层：把配置里的 CustomContextProvider 包装成 IContextProvider。
//
// 来源：core/context/providers/CustomContextProvider.ts
package providers

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
)

// CustomContextProviderClass 包装用户自定义提供者。
type CustomContextProviderClass struct {
	custom core.CustomContextProvider
}

// NewCustomContextProvider 创建自定义提供者适配器。
func NewCustomContextProvider(custom core.CustomContextProvider) *CustomContextProviderClass {
	return &CustomContextProviderClass{custom: custom}
}

// Description 返回自定义提供者的描述（未填字段使用默认值）。
func (p *CustomContextProviderClass) Description() core.ContextProviderDescription {
	providerType := p.custom.Type
	if providerType == "" {
		providerType = core.ContextProviderTypeNormal
	}
	displayTitle := p.custom.DisplayTitle
	if displayTitle == "" {
		displayTitle = p.custom.Title
	}
	return core.ContextProviderDescription{
		Title:          p.custom.Title,
		DisplayTitle:   displayTitle,
		Description:    p.custom.Description,
		Type:           providerType,
		RenderInlineAs: p.custom.RenderInlineAs,
	}
}

// GetContextItems 调用自定义实现。
func (p *CustomContextProviderClass) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	if p.custom.GetContextItems == nil {
		return []core.ContextItem{}, nil
	}
	return p.custom.GetContextItems(query, extras)
}

// LoadSubmenuItems 调用自定义子菜单实现；未提供时返回空。
func (p *CustomContextProviderClass) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	if p.custom.LoadSubmenuItems == nil {
		return []core.ContextSubmenuItem{}, nil
	}
	return p.custom.LoadSubmenuItems(args)
}

// DeprecationMessage 自定义提供者没有弃用提示。
func (p *CustomContextProviderClass) DeprecationMessage() *string { return nil }
