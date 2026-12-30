// 文件用途：MCP 工具命名测试：命名空间、同名服务器区分、字符归一、长度上限、碰撞编号、
// 未连接服务器不提供工具、按服务器原名调用、单工具转换与权限策略可见的命名。
//
// 来源：extensions/cli/src/tools/mcpToolNames.test.ts
package tools_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func t247MCPTool(name string) core.MCPTool {
	return core.MCPTool{
		Name:        name,
		Description: "the " + name + " tool",
		InputSchema: core.MCPInputSchema{Type: "object", Properties: map[string]any{}},
	}
}

func t247MCPServer(name string, toolNames []string, status string) tools.MCPConnectionInfo {
	items := make([]core.MCPTool, 0, len(toolNames))
	for _, toolName := range toolNames {
		items = append(items, t247MCPTool(toolName))
	}
	return tools.MCPConnectionInfo{
		Config: tools.MCPConnectionConfig{Name: name},
		Status: status,
		Tools:  items,
	}
}

type t247RecordingMcp struct {
	calls []map[string]any
}

func (m *t247RecordingMcp) RunTool(_ context.Context, name string, args map[string]any, serverName string) (any, error) {
	m.calls = append(m.calls, map[string]any{"name": name, "args": args, "server": serverName})
	return map[string]any{"content": []any{}}, nil
}
func (m *t247RecordingMcp) GetState() any { return nil }

func t247ToolNames(list []tools.Tool) []string {
	names := make([]string, 0, len(list))
	for _, tool := range list {
		names = append(names, tool.Name)
	}
	return names
}

func TestT247McpToolNames(t *testing.T) {
	t.Run("namespaces a tool with the server that owns it", func(t *testing.T) {
		list := tools.McpToolsFromConnections([]tools.MCPConnectionInfo{t247MCPServer("github", []string{"create_issue"}, "connected")})
		names := t247ToolNames(list)
		if len(names) != 1 || names[0] != "mcp__github__create_issue" {
			t.Fatalf("names = %v", names)
		}
	})

	t.Run("keeps two servers that export the same tool name apart", func(t *testing.T) {
		list := tools.McpToolsFromConnections([]tools.MCPConnectionInfo{
			t247MCPServer("search", []string{"fetch"}, "connected"),
			t247MCPServer("files", []string{"fetch"}, "connected"),
		})
		names := t247ToolNames(list)
		if len(names) != 2 || names[0] != "mcp__search__fetch" || names[1] != "mcp__files__fetch" {
			t.Fatalf("names = %v", names)
		}
	})

	t.Run("replaces characters a provider will not accept in a tool name", func(t *testing.T) {
		if got := tools.McpToolName("file system", "read.file"); got != "mcp__file_system__read_file" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("stays inside the length a provider allows", func(t *testing.T) {
		long := tools.McpToolName(strings.Repeat("a", 40), strings.Repeat("b", 60))
		if len(long) > 64 {
			t.Fatalf("length = %d, want <= 64", len(long))
		}
		if !strings.HasPrefix(long, "mcp__"+strings.Repeat("a", 40)+"__b") {
			t.Fatalf("long = %q", long)
		}
	})

	t.Run("numbers names that collide after sanitizing", func(t *testing.T) {
		list := tools.McpToolsFromConnections([]tools.MCPConnectionInfo{
			t247MCPServer("a.b", []string{"x"}, "connected"),
			t247MCPServer("a/b", []string{"x"}, "connected"),
		})
		names := t247ToolNames(list)
		if len(names) != 2 || names[0] != "mcp__a_b__x" || names[1] != "mcp__a_b__x_2" {
			t.Fatalf("names = %v", names)
		}
	})

	t.Run("offers nothing from a server that is not connected", func(t *testing.T) {
		list := tools.McpToolsFromConnections([]tools.MCPConnectionInfo{
			t247MCPServer("down", []string{"a"}, "error"),
			t247MCPServer("live", []string{"b"}, "connected"),
		})
		names := t247ToolNames(list)
		if len(names) != 1 || names[0] != "mcp__live__b" {
			t.Fatalf("names = %v", names)
		}
	})

	t.Run("calls the server with the name that server gave", func(t *testing.T) {
		port := &t247RecordingMcp{}
		services := &engine.EngineServices{MCP: port}
		list := tools.McpToolsFromConnections([]tools.MCPConnectionInfo{t247MCPServer("github", []string{"create"}, "connected")})
		if len(list) != 1 {
			t.Fatalf("tools = %d", len(list))
		}
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			if _, err := list[0].Run(map[string]any{"title": "x"}, &tools.ToolRunContext{Signal: ctx}); err != nil {
				t.Fatalf("run: %v", err)
			}
		})
		if len(port.calls) != 1 || port.calls[0]["name"] != "create" || port.calls[0]["server"] != "github" {
			t.Fatalf("calls = %#v", port.calls)
		}
	})

	t.Run("reaches each of two same-named tools through its own name", func(t *testing.T) {
		port := &t247RecordingMcp{}
		services := &engine.EngineServices{MCP: port}
		list := tools.McpToolsFromConnections([]tools.MCPConnectionInfo{
			t247MCPServer("search", []string{"fetch"}, "connected"),
			t247MCPServer("files", []string{"fetch"}, "connected"),
		})
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			if _, err := list[0].Run(map[string]any{"q": "1"}, &tools.ToolRunContext{Signal: ctx}); err != nil {
				t.Fatal(err)
			}
			if _, err := list[1].Run(map[string]any{"path": "/tmp"}, &tools.ToolRunContext{Signal: ctx}); err != nil {
				t.Fatal(err)
			}
		})
		if len(port.calls) != 2 {
			t.Fatalf("calls = %#v", port.calls)
		}
		if port.calls[0]["name"] != "fetch" || port.calls[0]["server"] != "search" {
			t.Fatalf("first call = %#v", port.calls[0])
		}
		if port.calls[1]["name"] != "fetch" || port.calls[1]["server"] != "files" {
			t.Fatalf("second call = %#v", port.calls[1])
		}
	})

	t.Run("still converts a single tool handed to it directly", func(t *testing.T) {
		converted := tools.ConvertMcpToolToInternalTool(t247MCPTool("x"), "srv", "mcp__srv__x")
		if converted.Name != "mcp__srv__x" || converted.Description != "the x tool" || converted.IsBuiltIn {
			t.Fatalf("converted = %#v", converted)
		}
	})

	t.Run("offers the namespaced name to the permission policy", func(t *testing.T) {
		services := t247PlanServices()
		tools.SetRegistryHooks(nil, nil, func() []tools.MCPConnectionInfo {
			return []tools.MCPConnectionInfo{t247MCPServer("github", []string{"push"}, "connected")}
		})
		t.Cleanup(func() { tools.SetRegistryHooks(nil, nil, func() []tools.MCPConnectionInfo { return nil }) })
		offered := engine.RunWithEngineServicesResult(context.Background(), services, func(ctx context.Context) []string {
			list, err := tools.GetAllAvailableTools(ctx, false, false)
			if err != nil {
				t.Fatalf("GetAllAvailableTools: %v", err)
			}
			return t247ToolNames(list)
		})
		found := false
		seen := map[string]bool{}
		for _, name := range offered {
			if name == "mcp__github__push" {
				found = true
			}
			if name == "push" {
				t.Fatalf("plain tool name leaked into offered tools: %v", offered)
			}
			if seen[name] {
				t.Fatalf("duplicate offered tool %q", name)
			}
			seen[name] = true
		}
		if !found {
			t.Fatalf("namespaced MCP tool not offered: %v", offered)
		}
	})
}
