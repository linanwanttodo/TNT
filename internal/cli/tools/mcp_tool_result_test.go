// 文件用途：MCP 工具结果处理测试：isError 抛错、图片块落盘只留占位、落盘失败占位、
// 资源块渲染、纯文本直通、readOnlyHint 的只读与并发共享登记、只读允许规则不升级。
//
// 来源：extensions/cli/src/tools/mcpToolResult.test.ts
package tools_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/specs"
)

type t247ResultMcp struct {
	result any
}

func (m t247ResultMcp) RunTool(context.Context, string, map[string]any, string) (any, error) {
	return m.result, nil
}
func (m t247ResultMcp) GetState() any { return nil }

func t247McpToolWith(overrides func(*core.MCPTool)) core.MCPTool {
	tool := core.MCPTool{
		Name:        "render_thing",
		Description: "a tool the server offers",
		InputSchema: core.MCPInputSchema{Type: "object", Properties: map[string]any{}},
	}
	if overrides != nil {
		overrides(&tool)
	}
	return tool
}

func t247RunMcpResult(t *testing.T, result any, tool core.MCPTool, toolName string) (string, error) {
	t.Helper()
	converted := tools.ConvertMcpToolToInternalTool(tool, "srv", toolName)
	var out tools.ToolRunResult
	var err error
	engine.RunWithEngineServices(context.Background(), &engine.EngineServices{MCP: t247ResultMcp{result: result}}, func(ctx context.Context) {
		out, err = converted.Run(map[string]any{}, &tools.ToolRunContext{ToolCallID: "call_1", ParallelToolCallCount: 1, Signal: ctx})
	})
	if err != nil {
		return "", err
	}
	return tools.ToolResultContent(out), nil
}

func TestT247McpToolRunResultHandling(t *testing.T) {
	t.Run("throws on an isError result instead of recording its text", func(t *testing.T) {
		_, err := t247RunMcpResult(t, map[string]any{
			"isError": true,
			"content": []any{map[string]any{"type": "text", "text": "disk full on the server"}},
		}, t247McpToolWith(nil), "mcp__srv__render_thing")
		if err == nil || err.Error() != `MCP tool "render_thing" failed: disk full on the server` {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("writes an image block to disk and keeps only the placeholder", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", root)
		data := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNgYGBgAAAABQABh6FO1AAAAABJRU5ErkJggg=="
		rendered, err := t247RunMcpResult(t, map[string]any{
			"content": []any{
				map[string]any{"type": "text", "text": "screenshot attached"},
				map[string]any{"type": "image", "data": data, "mimeType": "image/png"},
			},
		}, t247McpToolWith(nil), "mcp__srv__render_thing")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(rendered, "screenshot attached") {
			t.Fatalf("rendered = %q", rendered)
		}
		match := regexp.MustCompile(`\[image saved to (.+) \(image/png\)\]`).FindStringSubmatch(rendered)
		if match == nil {
			t.Fatalf("rendered = %q, missing image placeholder", rendered)
		}
		if _, statErr := os.Stat(match[1]); statErr != nil {
			t.Fatalf("saved image missing: %v", statErr)
		}
		if strings.Contains(rendered, data) {
			t.Fatalf("base64 payload leaked into conversation: %q", rendered)
		}
	})

	t.Run("replaces an image it cannot store with a failed-save placeholder", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", root)
		blocker := filepath.Join(root, "tool-results")
		if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
			t.Fatal(err)
		}
		rendered, err := t247RunMcpResult(t, map[string]any{
			"content": []any{map[string]any{"type": "image", "data": "aW1hZ2U=", "mimeType": "image/png"}},
		}, t247McpToolWith(nil), "mcp__srv__render_thing")
		if err != nil {
			t.Fatal(err)
		}
		if rendered != "[image (image/png) could not be saved]" {
			t.Fatalf("rendered = %q", rendered)
		}
	})

	t.Run("renders a resource block as its uri and mime type", func(t *testing.T) {
		rendered, err := t247RunMcpResult(t, map[string]any{
			"content": []any{map[string]any{
				"type": "resource",
				"resource": map[string]any{
					"uri":      "file:///tmp/report.pdf",
					"mimeType": "application/pdf",
				},
			}},
		}, t247McpToolWith(nil), "mcp__srv__render_thing")
		if err != nil {
			t.Fatal(err)
		}
		if rendered != "[resource file:///tmp/report.pdf (application/pdf)]" {
			t.Fatalf("rendered = %q", rendered)
		}
	})

	t.Run("keeps passing plain text results through", func(t *testing.T) {
		rendered, err := t247RunMcpResult(t, map[string]any{
			"content": []any{map[string]any{"type": "text", "text": "hello"}},
		}, t247McpToolWith(nil), "mcp__srv__render_thing")
		if err != nil {
			t.Fatal(err)
		}
		if rendered != "hello" {
			t.Fatalf("rendered = %q", rendered)
		}
	})
}

func TestT247McpAnnotationsReadOnlyHint(t *testing.T) {
	t.Cleanup(func() { tools.ClearMcpSharedTools() })

	t.Run("marks the converted tool readonly and registers it as shareable", func(t *testing.T) {
		tools.ClearMcpSharedTools()
		hinted := tools.ConvertMcpToolToInternalTool(
			t247McpToolWith(func(tool *core.MCPTool) {
				tool.Annotations = map[string]any{"readOnlyHint": true}
			}),
			"srv",
			"mcp__srv__read_only_thing",
		)
		unhinted := tools.ConvertMcpToolToInternalTool(t247McpToolWith(nil), "srv", "mcp__srv__normal_thing")
		if !hinted.Readonly || unhinted.Readonly {
			t.Fatalf("readonly flags: hinted=%v unhinted=%v", hinted.Readonly, unhinted.Readonly)
		}
		tools.McpToolsFromConnections([]tools.MCPConnectionInfo{{
			Config: tools.MCPConnectionConfig{Name: "srv"},
			Status: "connected",
			Tools: []core.MCPTool{
				t247McpToolWith(func(tool *core.MCPTool) {
					tool.Name = "read_only_thing"
					tool.Annotations = map[string]any{"readOnlyHint": true}
				}),
				t247McpToolWith(func(tool *core.MCPTool) { tool.Name = "normal_thing" }),
			},
		}})

		readOnlyClaim := specs.ClaimForToolCall("mcp__srv__read_only_thing", map[string]any{})
		if readOnlyClaim.Exclusive || len(readOnlyClaim.Keys) != 0 {
			t.Fatalf("read-only claim = %#v", readOnlyClaim)
		}
		normalClaim := specs.ClaimForToolCall("mcp__srv__normal_thing", map[string]any{})
		if !normalClaim.Exclusive || len(normalClaim.Keys) != 0 {
			t.Fatalf("normal claim = %#v", normalClaim)
		}
	})

	t.Run("runs an allow rule through the read-only narrowing without escalation", func(t *testing.T) {
		tools.ClearMcpSharedTools()
		hinted := tools.ConvertMcpToolToInternalTool(
			t247McpToolWith(func(tool *core.MCPTool) {
				tool.Name = "read_only_thing"
				tool.Annotations = map[string]any{"readOnlyHint": true}
			}),
			"srv",
			"mcp__srv__read_only_thing",
		)
		// checkToolPermission 通过 CLI 目录查询该工具；注册一个最小目录让只读收窄可见。
		readonlyFlag := true
		hintedInfo := &permissions.PermissionToolInfo{Readonly: &readonlyFlag}
		_ = hinted
		permissions.RegisterCliToolCatalog(func(toolName string) *permissions.PermissionToolInfo {
			if toolName == "mcp__srv__read_only_thing" {
				return hintedInfo
			}
			return nil
		}, func(string) []string { return nil })

		allowed := permissions.CheckToolPermissionCLI(
			permissions.ToolCallRequest{Name: "mcp__srv__read_only_thing", Arguments: map[string]any{}},
			permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
				{Tool: "mcp__srv__read_only_thing", Permission: permissions.PermissionAllow},
			}},
		)
		if allowed.Permission != permissions.PermissionAllow {
			t.Fatalf("allow result = %#v", allowed)
		}
		asked := permissions.CheckToolPermissionCLI(
			permissions.ToolCallRequest{Name: "mcp__srv__read_only_thing", Arguments: map[string]any{}},
			permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
				{Tool: "mcp__srv__read_only_thing", Permission: permissions.PermissionAsk},
			}},
		)
		if asked.Permission != permissions.PermissionAsk {
			t.Fatalf("ask result = %#v", asked)
		}
	})
}

var _ = errors.New
