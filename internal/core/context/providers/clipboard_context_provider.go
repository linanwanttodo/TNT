// 剪贴板上下文提供者：读取最近复制的条目（query 为缓存 id）。
//
// 来源：core/context/providers/ClipboardContextProvider.ts
package providers

import (
	"context"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const maxClipboardItems = 10

// ClipboardContextProvider 提供剪贴板条目。
type ClipboardContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var clipboardDescription = core.ContextProviderDescription{
	Title:        "clipboard",
	DisplayTitle: "Clipboard",
	Description:  "Recent copies",
	Type:         core.ContextProviderTypeSubmenu,
}

// NewClipboardContextProvider 创建剪贴板提供者。
func NewClipboardContextProvider(options map[string]any) *ClipboardContextProvider {
	return &ClipboardContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, clipboardDescription),
	}
}

// DeprecationMessage 返回弃用提示。
func (p *ClipboardContextProvider) DeprecationMessage() *string {
	message := "The clipboard context provider is deprecated as it is not used. It will be removed in a future version."
	return &message
}

// GetContextItems 按缓存 id 返回剪贴板条目。
func (p *ClipboardContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	id := providerTrimSpace(query)
	content, ok := util.ClipboardCacheStore.Get(id)
	if ok && content != "" {
		util.ClipboardCacheStore.Select(id)
		return []core.ContextItem{{
			Name:        "Clipboard item",
			Description: providerTruncateRunes(content, 20),
			Content:     content,
		}}, nil
	}
	return []core.ContextItem{}, nil
}

// LoadSubmenuItems 返回最近的剪贴板条目。
func (p *ClipboardContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	items := util.ClipboardCacheStore.GetNItems(maxClipboardItems)
	result := make([]core.ContextSubmenuItem, 0, len(items))
	for index, item := range items {
		result = append(result, core.ContextSubmenuItem{
			ID:          item.ID,
			Title:       providerTruncateRunes(item.Content, 20),
			Description: "#" + providerItoa(index+1),
		})
	}
	return result, nil
}

// trimSpace / truncateRunes / itoa / toInt 供本包多个提供者共用的小工具。
func providerTrimSpace(value string) string { return strings.TrimSpace(value) }

func providerTruncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func providerItoa(value int) string { return strconv.Itoa(value) }

func providerToInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(v))
		return parsed, err == nil
	}
	return 0, false
}
