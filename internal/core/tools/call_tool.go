// 文件用途：调用工具：按 URI 调用 HTTP/MCP 工具，或把内置工具名分发给 implementations；
// 统一把失败转成 ContextItem 错误结果。
//
// 来源：core/tools/callTool.ts
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/context/mcp"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/tools/implementations"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// CallToolResult 是 callTool 的返回。
type CallToolResult struct {
	ContextItems []core.ContextItem
	ErrorMessage string
	ErrorReason  util.TntErrorReason
	McpUiState   *core.McpUiState
}

func callHTTPTool(ctx context.Context, targetURL string, args any, extras core.ToolExtras) ([]core.ContextItem, error) {
	payload, _ := json.Marshal(map[string]any{"arguments": args})
	var responseData any
	ok := false
	statusText := ""
	if extras.Fetch != nil {
		body, err := extras.Fetch(targetURL, map[string]any{
			"method": "POST",
			"headers": map[string]string{
				"Content-Type": "application/json",
			},
			"body": string(payload),
		})
		if err != nil {
			return nil, err
		}
		switch resp := body.(type) {
		case *http.Response:
			ok = resp.StatusCode >= 200 && resp.StatusCode < 300
			statusText = resp.Status
			raw, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			_ = json.Unmarshal(raw, &responseData)
		default:
			ok = true
			responseData = resp
		}
	} else {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		ok = resp.StatusCode >= 200 && resp.StatusCode < 300
		statusText = resp.Status
		raw, _ := io.ReadAll(resp.Body)
		_ = json.Unmarshal(raw, &responseData)
	}
	if !ok {
		encoded, _ := json.Marshal(responseData)
		return nil, fmt.Errorf("Failed to call tool at %s:\n%s", targetURL, string(encoded))
	}
	record, ok := responseData.(map[string]any)
	if !ok {
		return nil, errors.New("tool response was not an object")
	}
	output, _ := record["output"]
	encoded, _ := json.Marshal(output)
	var items []core.ContextItem
	if err := json.Unmarshal(encoded, &items); err != nil {
		return nil, err
	}
	if statusText == "" {
		statusText = "200 OK"
	}
	return items, nil
}

// EncodeMCPToolURI 构造 mcp://<server>/<tool> 的工具 URI。
func EncodeMCPToolURI(mcpID, toolName string) string {
	return fmt.Sprintf("mcp://%s/%s", url.PathEscape(mcpID), url.PathEscape(toolName))
}

// DecodeMCPToolURI 解析 mcp:// URI；非 mcp 协议或非法 URI 返回 false。
func DecodeMCPToolURI(uri string) (string, string, bool) {
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "mcp" {
		return "", "", false
	}
	mcpID, err := url.PathUnescape(parsed.Hostname())
	if err != nil {
		return "", "", false
	}
	path := strings.TrimPrefix(parsed.Path, "/")
	toolName, err := url.PathUnescape(path)
	if err != nil {
		return "", "", false
	}
	return mcpID, toolName, true
}

func callToolFromURI(ctx context.Context, uri string, args any, extras core.ToolExtras) ([]core.ContextItem, *core.McpUiState, error) {
	if !util.CanParseURL(uri) {
		return nil, nil, fmt.Errorf("Invalid URI: %s", uri)
	}
	parsed, err := url.Parse(uri)
	if err != nil {
		return nil, nil, fmt.Errorf("Invalid URI: %s", uri)
	}
	switch parsed.Scheme {
	case "http", "https":
		items, err := callHTTPTool(ctx, uri, args, extras)
		return items, nil, err
	case "mcp":
		mcpID, toolName, ok := DecodeMCPToolURI(uri)
		if !ok {
			return nil, nil, fmt.Errorf("Invalid MCP tool URI: %s", uri)
		}
		client := mcp.MCPManagerSingletonInstance().GetConnection(mcpID)
		if client == nil {
			return nil, nil, errors.New("MCP connection not found")
		}
		argsMap, _ := args.(map[string]any)
		if argsMap == nil {
			argsMap = map[string]any{}
		}
		coercedArgs := CoerceArgsToSchema(argsMap, extras.Tool.Function.Parameters)
		var response any
		if services, ok := engine.TryEngineServices(ctx); ok && services != nil && services.MCP != nil {
			response, err = services.MCP.RunTool(ctx, toolName, coercedArgs, mcpID)
			if err != nil {
				return nil, nil, err
			}
		} else {
			return nil, nil, errors.New("MCP connection not found")
		}
		responseRecord, _ := response.(map[string]any)
		if isError, _ := responseRecord["isError"].(bool); isError {
			encoded, _ := json.Marshal(responseRecord["content"])
			return nil, nil, errors.New(string(encoded))
		}
		var uiState *core.McpUiState
		uiResourceURI := ""
		if extras.Tool.McpMeta != nil {
			if extras.Tool.McpMeta.UI != nil && extras.Tool.McpMeta.UI.ResourceURI != "" {
				uiResourceURI = extras.Tool.McpMeta.UI.ResourceURI
			} else if extras.Tool.McpMeta.ResourceURIKey != "" {
				uiResourceURI = extras.Tool.McpMeta.ResourceURIKey
			}
		}
		if uiResourceURI != "" {
			resource, resourceErr := client.GetResource(ctx, uiResourceURI)
			if resourceErr == nil {
				if record, ok := resource.(map[string]any); ok {
					if contents, ok := record["contents"].([]any); ok {
						for _, entry := range contents {
							if item, ok := entry.(map[string]any); ok {
								if text, ok := item["text"].(string); ok {
									uiState = &core.McpUiState{Content: core.McpUiResourceContents{
										URI:      fmt.Sprint(item["uri"]),
										MimeType: fmt.Sprint(item["mimeType"]),
										Text:     text,
									}}
								}
							}
						}
					}
				}
			}
		}
		contextItems := make([]core.ContextItem, 0)
		displayTitle := extras.Tool.DisplayTitle
		favicon := extras.Tool.FaviconURL
		if rawContent, ok := responseRecord["content"].([]any); ok {
			for _, entry := range rawContent {
				item, ok := entry.(map[string]any)
				if !ok {
					continue
				}
				itemType, _ := item["type"].(string)
				switch itemType {
				case "text":
					text, _ := item["text"].(string)
					contextItems = append(contextItems, core.ContextItem{
						Name:        displayTitle,
						Description: "Tool output",
						Content:     text,
						Icon:        favicon,
					})
				case "resource":
					resourceRecord, _ := item["resource"].(map[string]any)
					if _, hasBlob := resourceRecord["blob"]; hasBlob {
						contextItems = append(contextItems, core.ContextItem{
							Name:        displayTitle,
							Description: "MCP Item Error",
							Content:     "Error: tool call received unsupported blob resource item",
							Icon:        favicon,
						})
					}
					text, _ := resourceRecord["text"].(string)
					contextItems = append(contextItems, core.ContextItem{
						Name:        displayTitle,
						Description: "Tool output",
						Content:     text,
						Icon:        favicon,
					})
				default:
					contextItems = append(contextItems, core.ContextItem{
						Name:        displayTitle,
						Description: "MCP Item Error",
						Content:     fmt.Sprintf(`Error: tool call received unsupported item of type "%s"`, itemType),
						Icon:        favicon,
					})
				}
			}
		}
		return contextItems, uiState, nil
	default:
		return nil, nil, fmt.Errorf("Unsupported protocol: %s", parsed.Scheme)
	}
}

// CallBuiltInTool 按内置工具名调用 implementations。
func CallBuiltInTool(ctx context.Context, functionName string, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	switch functionName {
	case BuiltInToolNamesReadFile:
		return implementations.ReadFileImpl(ctx, args, extras)
	case BuiltInToolNamesReadFileRange:
		return implementations.ReadFileRangeImpl(ctx, args, extras)
	case BuiltInToolNamesCreateNewFile:
		return implementations.CreateNewFileImpl(ctx, args, extras)
	case BuiltInToolNamesGrepSearch:
		return implementations.GrepSearchImpl(ctx, args, extras)
	case BuiltInToolNamesFileGlobSearch:
		return implementations.FileGlobSearchImpl(ctx, args, extras)
	case BuiltInToolNamesRunTerminalCommand:
		return implementations.RunTerminalCommandImpl(ctx, args, extras)
	case BuiltInToolNamesFetchURLContent:
		return implementations.FetchUrlContentImpl(ctx, args, extras)
	case BuiltInToolNamesViewDiff:
		return implementations.ViewDiffImpl(ctx, args, extras)
	case BuiltInToolNamesLSTool:
		return implementations.LSToolImpl(ctx, args, extras)
	case BuiltInToolNamesReadCurrentlyOpen:
		return implementations.ReadCurrentlyOpenFileImpl(ctx, args, extras)
	case BuiltInToolNamesCreateRuleBlock:
		return implementations.CreateRuleBlockImpl(ctx, args, extras)
	case BuiltInToolNamesRequestRule:
		return implementations.RequestRuleImpl(ctx, args, extras)
	case BuiltInToolNamesCodebaseTool:
		return implementations.CodebaseToolImpl(ctx, args, extras)
	case BuiltInToolNamesReadSkill:
		return implementations.ReadSkillImpl(ctx, args, extras)
	case BuiltInToolNamesViewRepoMap:
		return implementations.ViewRepoMapImpl(ctx, args, extras)
	case BuiltInToolNamesViewSubdirectory:
		return implementations.ViewSubdirectoryImpl(ctx, args, extras)
	default:
		return nil, fmt.Errorf(`Tool "%s" not found`, functionName)
	}
}

func callToolParseArgs(toolCall core.ToolCall) map[string]any {
	raw := strings.TrimSpace(toolCall.Function.Arguments)
	if raw == "" {
		return map[string]any{}
	}
	var parsed any
	if json.Unmarshal([]byte(raw), &parsed) != nil {
		return map[string]any{}
	}
	if obj, ok := parsed.(map[string]any); ok {
		return obj
	}
	return map[string]any{}
}

// CallTool 调用核心/非客户端工具；失败时返回错误文案而不是抛出。
func CallTool(ctx context.Context, tool core.Tool, toolCall core.ToolCall, extras core.ToolExtras) CallToolResult {
	args := callToolParseArgs(toolCall)
	var contextItems []core.ContextItem
	var mcpUiState *core.McpUiState
	var err error
	if tool.URI != "" {
		contextItems, mcpUiState, err = callToolFromURI(ctx, tool.URI, args, extras)
	} else {
		contextItems, err = CallBuiltInTool(ctx, tool.Function.Name, args, extras)
	}
	if err != nil {
		errorMessage := err.Error()
		var errorReason util.TntErrorReason
		var tntErr *util.TntError
		if errors.As(err, &tntErr) {
			errorMessage = tntErr.Message
			errorReason = tntErr.Reason
		}
		return CallToolResult{ContextItems: []core.ContextItem{}, ErrorMessage: errorMessage, ErrorReason: errorReason}
	}
	if tool.FaviconURL != "" {
		for index := range contextItems {
			contextItems[index].Icon = tool.FaviconURL
		}
	}
	return CallToolResult{ContextItems: contextItems, McpUiState: mcpUiState}
}
