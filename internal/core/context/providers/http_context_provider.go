// HTTP 上下文提供者：把 query/fullInput 以 POST 发给自定义服务并取其返回的上下文条目。
//
// 来源：core/context/providers/HttpContextProvider.ts
package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// HttpContextProvider 提供自定义 HTTP 服务返回的上下文。
type HttpContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var httpDescription = core.ContextProviderDescription{
	Title:          "http",
	DisplayTitle:   "HTTP",
	Description:    "Retrieve a context item from a custom server",
	Type:           core.ContextProviderTypeNormal,
	RenderInlineAs: "",
}

// NewHttpContextProvider 创建 http 提供者。
func NewHttpContextProvider(options map[string]any) *HttpContextProvider {
	return &HttpContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, httpDescription),
	}
}

// Description 允许通过 options 覆盖 title/displayTitle/description/renderInlineAs。
func (p *HttpContextProvider) Description() core.ContextProviderDescription {
	return core.ContextProviderDescription{
		Title:          providerStringOption(p.Options, "title", httpDescription.Title),
		DisplayTitle:   firstNonEmpty(providerStringOption(p.Options, "displayTitle", ""), providerStringOption(p.Options, "name", ""), httpDescription.DisplayTitle),
		Description:    providerStringOption(p.Options, "description", httpDescription.Description),
		Type:           httpDescription.Type,
		RenderInlineAs: providerStringOption(p.Options, "renderInlineAs", httpDescription.RenderInlineAs),
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// getWorkspacePath 仅当目标是本机地址时，返回包含当前文件的第一个工作区目录。
func (p *HttpContextProvider) getWorkspacePath(ctx context.Context, ide core.IDE, parsed *url.URL) *string {
	if ide == nil {
		return nil
	}
	currentFile, err := ide.GetCurrentFile(ctx)
	if err != nil {
		return nil
	}
	if !isLocalhostHost(parsed.Hostname()) {
		return nil
	}
	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil
	}
	if currentFile == nil {
		return nil
	}
	for _, workspaceDirectory := range workspaceDirs {
		if strings.HasPrefix(currentFile.Path, workspaceDirectory) {
			dir := workspaceDirectory
			return &dir
		}
	}
	return nil
}

// GetContextItems 调用自定义服务并把响应映射成上下文条目。
func (p *HttpContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	rawURL := providerStringOption(p.Options, "url", "")
	parsedURL, err := url.Parse(rawURL)
	if err != nil || parsedURL.Scheme == "" {
		// TS 的 new URL(...) 在非法/空地址上抛 TypeError，这里返回错误保持失败语义。
		return nil, fmt.Errorf("Invalid URL: %s", rawURL)
	}

	headers := map[string]string{"Content-Type": "application/json"}
	if customHeaders, ok := p.Options["headers"].(map[string]any); ok {
		for key, value := range customHeaders {
			if text, ok := value.(string); ok {
				headers[key] = text
			}
		}
	} else if customHeaders, ok := p.Options["headers"].(map[string]string); ok {
		for key, value := range customHeaders {
			headers[key] = value
		}
	}

	body := map[string]any{
		"query":     query,
		"fullInput": extras.FullInput,
		"options":   p.Options["options"],
	}
	if workspacePath := p.getWorkspacePath(ctx, extras.IDE, parsedURL); workspacePath != nil {
		body["workspacePath"] = *workspacePath
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	response, err := doFetch(ctx, extras.Fetch, rawURL, "POST", headers, payload)
	if err != nil {
		return nil, err
	}
	if !response.OK {
		return nil, fmt.Errorf("HTTP context provider request failed (%d): %s", response.Status, rawURL)
	}
	parsed, err := util.ParseJSONWithLimits[any](response.Text, util.JsonParseLimits{})
	if err != nil {
		return nil, fmt.Errorf("HTTP context provider returned invalid JSON from %s: %v", rawURL, err)
	}

	entries := []any{}
	switch value := parsed.(type) {
	case []any:
		entries = value
	default:
		entries = []any{value}
	}

	defaultName := firstNonEmpty(providerStringOption(p.Options, "title", ""), "HTTP")
	items := make([]core.ContextItem, 0, len(entries))
	for _, entry := range entries {
		rawItem, ok := entry.(map[string]any)
		if !ok {
			util.Logger.Warn("Failed to parse response from custom HTTP context provider.")
			return []core.ContextItem{}, nil
		}
		description := "HTTP Context Item"
		if value, ok := rawItem["description"].(string); ok {
			description = value
		}
		content := ""
		if value, ok := rawItem["content"].(string); ok {
			content = value
		}
		name := defaultName
		if value, ok := rawItem["name"].(string); ok {
			name = value
		}
		var uri *core.ContextItemUri
		if rawURI, exists := rawItem["uri"]; exists && rawURI != nil {
			if uriMap, ok := rawURI.(map[string]any); ok {
				uriType, _ := uriMap["type"].(string)
				uriValue, _ := uriMap["value"].(string)
				uri = &core.ContextItemUri{Type: uriType, Value: uriValue}
			}
		}
		items = append(items, core.ContextItem{
			Description: description,
			Content:     content,
			Name:        name,
			URI:         uri,
		})
	}
	return items, nil
}
