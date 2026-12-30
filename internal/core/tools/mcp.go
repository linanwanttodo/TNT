// MCP 工具桥接：`mcp__<server>__<tool>` 命名规则、连接工具转换、CallToolResult 渲染与图片落盘。
// 来源：core/tools/mcp.ts
package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/tools/specs"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MCP_TOOL_NAME_LIMIT 是组合后的 MCP 工具名最大长度。
const MCP_TOOL_NAME_LIMIT = 64

var mcpToolNameSegmentRe = regexp.MustCompile(`[^A-Za-z0-9_-]`)
var mcpSafeCallIDRe = regexp.MustCompile(`[^A-Za-z0-9._-]`)

func mcpNameSegment(value string) string {
	return mcpToolNameSegmentRe.ReplaceAllString(value, "_")
}

// McpToolName 生成模型可见的 MCP 工具名：`mcp__<server>__<tool>`，并截断到 64 字符。
func McpToolName(serverName, toolName string) string {
	composed := "mcp__" + mcpNameSegment(serverName) + "__" + mcpNameSegment(toolName)
	if len(composed) > MCP_TOOL_NAME_LIMIT {
		composed = composed[:MCP_TOOL_NAME_LIMIT]
	}
	return composed
}

// uniqueToolName 给被其它服务器先占用（清理后重名）的名称加数字后缀。
func uniqueToolName(base string, taken map[string]struct{}) string {
	name := base
	for n := 2; ; n++ {
		if _, exists := taken[name]; !exists {
			break
		}
		prefix := base
		if len(prefix) > MCP_TOOL_NAME_LIMIT-3 {
			prefix = prefix[:MCP_TOOL_NAME_LIMIT-3]
		}
		name = fmt.Sprintf("%s_%d", prefix, n)
	}
	taken[name] = struct{}{}
	return name
}

// MCPConnectionInfo 是 MCP 连接信息的最小视图（对应 services/types.ts 的 MCPConnectionInfo）。
type MCPConnectionInfo struct {
	Config MCPConnectionConfig `json:"config"`
	Status string              `json:"status"`
	Tools  []core.MCPTool      `json:"tools"`
}

// MCPConnectionConfig 是连接配置中工具层需要的字段。
type MCPConnectionConfig struct {
	Name string `json:"name,omitempty"`
}

// McpToolsFromConnections 返回所有已连接服务器的工具，每个工具带服务器命名空间。
func McpToolsFromConnections(connections []MCPConnectionInfo) []Tool {
	tools := []Tool{}
	taken := map[string]struct{}{}
	for _, connection := range connections {
		if connection.Status != "connected" {
			continue
		}
		serverName := connection.Config.Name
		for _, tool := range connection.Tools {
			tools = append(tools, ConvertMcpToolToInternalTool(
				tool,
				serverName,
				uniqueToolName(McpToolName(serverName, tool.Name), taken),
			))
		}
	}
	return tools
}

func mcpInputSchemaRequired(schema core.MCPInputSchema) []string {
	// core.MCPInputSchema 未声明 required 字段，通过 JSON 往返读取以保持协议字段一致。
	encoded, err := json.Marshal(schema)
	if err != nil {
		return nil
	}
	var parsed struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return nil
	}
	return parsed.Required
}

func mcpInputProperties(schema core.MCPInputSchema) map[string]ParameterSchema {
	out := map[string]ParameterSchema{}
	for name, raw := range schema.Properties {
		prop := ParameterSchema{Type: "string"}
		if m, ok := raw.(map[string]any); ok {
			if t, ok := m["type"].(string); ok {
				prop.Type = t
			}
			if d, ok := m["description"].(string); ok {
				prop.Description = d
			}
			if enum, ok := m["enum"].([]any); ok {
				for _, item := range enum {
					if s, ok := item.(string); ok {
						prop.Enum = append(prop.Enum, s)
					}
				}
			}
			if req, ok := m["required"].([]any); ok {
				for _, item := range req {
					if s, ok := item.(string); ok {
						prop.Required = append(prop.Required, s)
					}
				}
			}
		}
		out[name] = prop
	}
	return out
}

// ConvertMcpToolToInternalTool 把一个 MCP 工具转换为内部 Tool；只读提示会登记到并发规划表。
func ConvertMcpToolToInternalTool(mcpTool core.MCPTool, serverName, toolName string) Tool {
	readonly := false
	if hint, ok := mcpTool.Annotations["readOnlyHint"].(bool); ok && hint {
		readonly = true
	}
	if readonly {
		// 服务端声明只读的工具可与同批其它工具共享步骤，而非独占整批。
		specs.RegisterMcpSharedTool(toolName)
	}
	parameters := ToolParametersSchema{
		Type:       "object",
		Properties: mcpInputProperties(mcpTool.InputSchema),
		Required:   mcpInputSchemaRequired(mcpTool.InputSchema),
	}
	return Tool{
		Name:          toolName,
		DisplayName:   toolName,
		Description:   mcpTool.Description,
		Parameters:    parameters,
		Readonly:      readonly,
		IsBuiltIn:     false,
		Interruptible: ToolInterruptibilitySelf,
		EvaluateToolCallPolicy: func(basePolicy any, parsedArgs map[string]any) any {
			return basePolicy
		},
		Run: func(args map[string]any, ctx *ToolRunContext) (ToolRunResult, error) {
			runCtx := ctxSignal(ctx)
			if err := ThrowIfAborted(runCtx); err != nil {
				return nil, err
			}
			services, ok := engine.TryEngineServices(runCtx)
			var result any
			if ok && services.MCP != nil {
				raw, err := services.MCP.RunTool(runCtx, mcpTool.Name, args, serverName)
				if err != nil {
					return nil, err
				}
				result = raw
			}
			return renderMcpToolResult(result, mcpTool.Name, ctx)
		},
	}
}

// ClearMcpSharedTools 清空只读 MCP 工具名登记表。
func ClearMcpSharedTools() { specs.ClearMcpSharedTools() }

// GetMcpSharedTools 返回只读 MCP 工具名集合。
func GetMcpSharedTools() map[string]struct{} { return specs.GetMcpSharedTools() }

func mcpImageExtension(mimeType string) string {
	switch mimeType {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpg"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	case "image/svg+xml":
		return "svg"
	}
	return "bin"
}

// shortcut: core/session（batch 14）尚未落盘，MCP 图片目录通过 hook 注入，默认落到全局目录。
var mcpToolResultsDirHook func() string

func mcpToolResultsDir() string {
	if mcpToolResultsDirHook != nil {
		return mcpToolResultsDirHook()
	}
	return filepath.Join(util.Env.ContinueHome(), "tool-results")
}

// saveMcpImage 把图片块解码后写到工具结果目录，返回路径；模型只能看到指针。
func saveMcpImage(data, mimeType, callID string, index int) *string {
	dir := mcpToolResultsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		util.SessionLog.Warn("Could not store MCP tool image", map[string]any{"mimeType": mimeType, "error": err.Error()})
		return nil
	}
	safeID := mcpSafeCallIDRe.ReplaceAllString(callID, "_")
	if len(safeID) > 64 {
		safeID = safeID[:64]
	}
	if safeID == "" {
		safeID = "mcp"
	}
	file := filepath.Join(dir, fmt.Sprintf("%s-image-%d.%s", safeID, index, mcpImageExtension(mimeType)))
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		util.SessionLog.Warn("Could not store MCP tool image", map[string]any{"mimeType": mimeType, "error": err.Error()})
		return nil
	}
	if err := os.WriteFile(file, decoded, 0o644); err != nil {
		util.SessionLog.Warn("Could not store MCP tool image", map[string]any{"mimeType": mimeType, "error": err.Error()})
		return nil
	}
	return &file
}

type mcpContentBlock struct {
	Type     string
	Text     string
	HasText  bool
	Data     string
	HasData  bool
	MimeType string
	HasMime  bool
	Resource *mcpResourceBlock
}

type mcpResourceBlock struct {
	URI      string
	MimeType string
}

func toMCPContentBlocks(raw any) []mcpContentBlock {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	blocks := make([]mcpContentBlock, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		block := mcpContentBlock{}
		if t, ok := m["type"].(string); ok {
			block.Type = t
		}
		if text, ok := m["text"].(string); ok {
			block.Text = text
			block.HasText = true
		}
		if data, ok := m["data"].(string); ok {
			block.Data = data
			block.HasData = true
		}
		if mime, ok := m["mimeType"].(string); ok {
			block.MimeType = mime
			block.HasMime = true
		}
		if resource, ok := m["resource"].(map[string]any); ok {
			rb := &mcpResourceBlock{}
			if uri, ok := resource["uri"].(string); ok {
				rb.URI = uri
			}
			if mime, ok := resource["mimeType"].(string); ok {
				rb.MimeType = mime
			}
			block.Resource = rb
		}
		blocks = append(blocks, block)
	}
	return blocks
}

// renderMcpToolResult 渲染 CallToolResult：text 内联、image 落盘后给指针、resource 给 URI 引用。
// 错误结果会返回 error，让管线把这次调用记为失败。
func renderMcpToolResult(result any, toolName string, ctx *ToolRunContext) (string, error) {
	isError := false
	var contentRaw any
	if m, ok := result.(map[string]any); ok {
		if v, ok := m["isError"].(bool); ok {
			isError = v
		}
		contentRaw = m["content"]
	}
	blocks := toMCPContentBlocks(contentRaw)

	if isError {
		details := make([]string, 0)
		for _, block := range blocks {
			if block.Type == "text" && block.HasText {
				details = append(details, block.Text)
			}
		}
		detail := strings.TrimSpace(strings.Join(details, "\n"))
		if detail != "" {
			return "", fmt.Errorf("MCP tool %q failed: %s", toolName, detail)
		}
		return "", fmt.Errorf("MCP tool %q failed", toolName)
	}

	parts := make([]string, 0, len(blocks))
	imageIndex := 0
	callID := "mcp"
	if ctx != nil && ctx.ToolCallID != "" {
		callID = ctx.ToolCallID
	}
	for _, block := range blocks {
		switch {
		case block.Type == "text" && block.HasText:
			parts = append(parts, block.Text)
		case block.Type == "image" && block.HasData:
			mimeType := "image/png"
			if block.HasMime && block.MimeType != "" {
				mimeType = block.MimeType
			}
			saved := saveMcpImage(block.Data, mimeType, callID, imageIndex)
			imageIndex++
			if saved != nil {
				parts = append(parts, fmt.Sprintf("[image saved to %s (%s)]", *saved, mimeType))
			} else {
				parts = append(parts, fmt.Sprintf("[image (%s) could not be saved]", mimeType))
			}
		case block.Type == "resource":
			uri := ""
			mimeType := ""
			if block.Resource != nil {
				uri = block.Resource.URI
				mimeType = block.Resource.MimeType
			}
			if mimeType != "" {
				parts = append(parts, fmt.Sprintf("[resource %s (%s)]", uri, mimeType))
			} else {
				parts = append(parts, fmt.Sprintf("[resource %s]", uri))
			}
		}
	}
	return strings.Join(parts, "\n"), nil
}

func ctxSignal(ctx *ToolRunContext) context.Context {
	if ctx != nil && ctx.Signal != nil {
		return ctx.Signal
	}
	return context.Background()
}
