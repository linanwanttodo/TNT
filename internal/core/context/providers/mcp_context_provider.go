// MCP 上下文提供者：把 MCP 资源（支持 {query} 模板）作为上下文条目读取。
//
// 来源：core/context/providers/MCPContextProvider.ts
package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/context/mcp"
)

// MCPContextProvider 提供 MCP 资源。
type MCPContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var mcpDescription = core.ContextProviderDescription{
	Title:          "mcp",
	DisplayTitle:   "MCP",
	Description:    "MCP Resources",
	Type:           core.ContextProviderTypeSubmenu,
	RenderInlineAs: "",
}

// NewMCPContextProvider 创建 mcp 提供者。
func NewMCPContextProvider(options map[string]any) *MCPContextProvider {
	return &MCPContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, mcpDescription),
	}
}

// Description 按 mcpId / serverName 生成动态标题。
func (p *MCPContextProvider) Description() core.ContextProviderDescription {
	mcpID := providerStringOption(p.Options, "mcpId", "")
	displayTitle := "MCP"
	if serverName := providerStringOption(p.Options, "serverName", ""); serverName != "" {
		displayTitle = serverName + " resources"
	}
	return core.ContextProviderDescription{
		Title:          "mcp-" + mcpID,
		DisplayTitle:   displayTitle,
		RenderInlineAs: "",
		Description:    "MCP Resources",
		Type:           core.ContextProviderTypeSubmenu,
	}
}

// EncodeMCPResourceID 把 mcpId 与资源 uri 编成 JSON 字符串。
func EncodeMCPResourceID(mcpID, uri string) string {
	encoded, _ := json.Marshal(map[string]any{"mcpId": mcpID, "uri": uri})
	return string(encoded)
}

// DecodeMCPResourceID 解析 EncodeMCPResourceID 生成的字符串。
func DecodeMCPResourceID(raw string) (mcpID, uri string, err error) {
	var decoded struct {
		MCPID string `json:"mcpId"`
		URI   string `json:"uri"`
	}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return "", "", err
	}
	return decoded.MCPID, decoded.URI, nil
}

func providerEncodeURIComponent(value string) string {
	const hex = "0123456789ABCDEF"
	var builder strings.Builder
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			strings.IndexByte("-_.!~*'()", c) >= 0 {
			builder.WriteByte(c)
			continue
		}
		builder.WriteByte('%')
		builder.WriteByte(hex[c>>4])
		builder.WriteByte(hex[c&0x0f])
	}
	return builder.String()
}

// insertInputToURITemplate 只支持 {query} 变量：把用户完整输入编码后填入。
func (p *MCPContextProvider) insertInputToURITemplate(uri, query string) string {
	const templateVar = "query"
	placeholder := "{" + templateVar + "}"
	if !strings.Contains(uri, placeholder) {
		return uri
	}
	// 发送空串会让服务端报错，因此空输入改成 "null"。
	queryOrNull := "null"
	if strings.TrimSpace(query) != "" {
		queryOrNull = query
	}
	return strings.Replace(uri, placeholder, providerEncodeURIComponent(queryOrNull), 1)
}

// GetContextItems 读取 MCP 资源内容（仅支持文本资源）。
func (p *MCPContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	mcpID, uri, err := DecodeMCPResourceID(query)
	if err != nil {
		return nil, err
	}
	connection := mcp.MCPManagerSingletonInstance().GetConnection(mcpID)
	if connection == nil {
		return nil, fmt.Errorf("No MCP connection found for %s", mcpID)
	}
	resourceURI := p.insertInputToURITemplate(uri, extras.FullInput)
	rawResult, err := connection.GetResource(ctx, resourceURI)
	if err != nil {
		return nil, err
	}
	resultMap, ok := rawResult.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("TNT currently only supports text resources from MCP")
	}
	contents, _ := resultMap["contents"].([]any)
	items := make([]core.ContextItem, 0, len(contents))
	for _, entry := range contents {
		resource, ok := entry.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("TNT currently only supports text resources from MCP")
		}
		text, hasText := resource["text"].(string)
		if !hasText {
			return nil, fmt.Errorf("TNT currently only supports text resources from MCP")
		}
		resourceURI, _ := resource["uri"].(string)
		items = append(items, core.ContextItem{
			Name:        resourceURI,
			Description: resourceURI,
			Content:     text,
			URI:         &core.ContextItemUri{Type: "url", Value: resourceURI},
		})
	}
	return items, nil
}

// submenuItemsOption 把配置传入的 submenuItems 统一成切片。
func (p *MCPContextProvider) submenuItemsOption() []core.ContextSubmenuItem {
	switch value := p.Options["submenuItems"].(type) {
	case []core.ContextSubmenuItem:
		return value
	case []any:
		items := make([]core.ContextSubmenuItem, 0, len(value))
		for _, entry := range value {
			if itemMap, ok := entry.(map[string]any); ok {
				encoded, _ := json.Marshal(itemMap)
				var item core.ContextSubmenuItem
				if json.Unmarshal(encoded, &item) == nil {
					items = append(items, item)
				}
			}
		}
		return items
	default:
		return nil
	}
}

// LoadSubmenuItems 把每个条目的 id 包成带 mcpId 的 JSON。
func (p *MCPContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	mcpID := providerStringOption(p.Options, "mcpId", "")
	submenuItems := p.submenuItemsOption()
	items := make([]core.ContextSubmenuItem, 0, len(submenuItems))
	for _, item := range submenuItems {
		copied := item
		copied.ID = EncodeMCPResourceID(mcpID, item.ID)
		items = append(items, copied)
	}
	return items, nil
}
