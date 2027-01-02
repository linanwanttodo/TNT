// 请求侧延后决策：MCP/情境内置工具何时被目录替代、目录条目格式与委托工具裁剪。
// 来源：extensions/cli/src/tools/selection/deferral.test.ts
package selection_test

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
)

func deferTool(name, description string, padding int) tools.Tool {
	if description == "" {
		description = "does something"
	}
	return tools.Tool{
		Name:          name,
		DisplayName:   name,
		Description:   description + strings.Repeat(" x", padding),
		Parameters:    tools.ToolParametersSchema{Type: "object", Properties: map[string]tools.ParameterSchema{}},
		Readonly:      true,
		IsBuiltIn:     false,
		Interruptible: tools.ToolInterruptibilityNever,
	}
}

func deferMcp(name, description string, padding int) tools.Tool {
	return deferTool("mcp__server__"+name, description, padding)
}

func intPtr(v int) *int { return &v }

func TestDeferralDecision(t *testing.T) {
	t.Run("recognises only namespaced MCP tools", func(t *testing.T) {
		if !selection.IsMcpTool("mcp__github__list_issues") {
			t.Error("mcp__github__list_issues should be MCP")
		}
		if selection.IsMcpTool("Read") || selection.IsMcpTool("mcp_github") {
			t.Error("non-namespaced names must not be MCP")
		}
	})

	t.Run("keeps a normal MCP setup inline in a large window", func(t *testing.T) {
		items := []tools.Tool{deferTool("Read", "", 0)}
		for _, name := range []string{"linear", "notion", "sentry", "github", "slack"} {
			items = append(items, deferMcp(name, "a short description of the server", 40))
		}
		if selection.ShouldDeferMcpTools(items, selection.DeferralOptions{ContextWindow: intPtr(200_000)}) {
			t.Fatal("modest MCP setup should stay inline")
		}
	})

	t.Run("defers once the hidden definitions reach a tenth of the window", func(t *testing.T) {
		items := []tools.Tool{deferMcp("wide", "a long description", 6_000)}
		if !selection.ShouldDeferMcpTools(items, selection.DeferralOptions{ContextWindow: intPtr(16_000)}) {
			t.Fatal("expected deferral in a 16k window")
		}
		if selection.ShouldDeferMcpTools(items, selection.DeferralOptions{ContextWindow: intPtr(200_000)}) {
			t.Fatal("expected inline in a 200k window")
		}
	})

	t.Run("treats the default window as a large one", func(t *testing.T) {
		items := []tools.Tool{deferMcp("wide", "a long description", 6_000)}
		if selection.ShouldDeferMcpTools(items, selection.DeferralOptions{}) {
			t.Fatal("default window should stay inline")
		}
	})

	t.Run("has nothing to defer without an MCP server", func(t *testing.T) {
		if selection.ShouldDeferMcpTools([]tools.Tool{deferTool("Read", "", 0), deferTool("Edit", "", 0)}, selection.DeferralOptions{}) {
			t.Fatal("no MCP tools means nothing to defer")
		}
	})

	t.Run("lets the operator force the decision either way", func(t *testing.T) {
		wide := make([]tools.Tool, 0, 6)
		for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
			wide = append(wide, deferMcp(name, "", 0))
		}
		t.Setenv("TNT_DEFER_MCP_TOOLS", "0")
		if selection.ShouldDeferMcpTools(wide, selection.DeferralOptions{}) {
			t.Fatal("=0 must disable deferral")
		}
		t.Setenv("TNT_DEFER_MCP_TOOLS", "1")
		if !selection.ShouldDeferMcpTools([]tools.Tool{deferMcp("only", "", 0)}, selection.DeferralOptions{}) {
			t.Fatal("=1 must force deferral")
		}
		t.Setenv("TNT_DEFER_MCP_TOOLS", "auto")
		if selection.ShouldDeferMcpTools(wide, selection.DeferralOptions{}) {
			t.Fatal("auto should keep a moderate surface inline")
		}
	})
}

func TestSelectRequestTools(t *testing.T) {
	t.Run("leaves the list untouched when nothing is hidden", func(t *testing.T) {
		items := []tools.Tool{deferTool("Read", "", 0), deferTool("Edit", "", 0), deferMcp("one", "", 0)}
		selected := toolNames(selection.SelectRequestTools(items, selection.DeferralOptions{}))
		want := []string{"Edit", "Read", "mcp__server__one"}
		if !reflect.DeepEqual(selected, want) {
			t.Fatalf("got %v, want %v", selected, want)
		}
	})

	buildDeferredSurface := func() []tools.Tool {
		items := []tools.Tool{deferTool("Write", "", 0), deferTool("Read", "", 0), selection.ToolSearchTool}
		for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
			items = append(items, deferMcp(name, "a description", 2_000))
		}
		return items
	}

	t.Run("replaces a deferred surface with the catalog, in name order", func(t *testing.T) {
		selected := toolNames(selection.SelectRequestTools(buildDeferredSurface(), selection.DeferralOptions{ContextWindow: intPtr(10_000)}))
		want := []string{"Read", selection.ToolSearchName, "Write"}
		if !reflect.DeepEqual(selected, want) {
			t.Fatalf("got %v, want %v", selected, want)
		}
		for _, name := range selected {
			if selection.IsMcpTool(name) {
				t.Fatalf("MCP tool %s leaked into selection", name)
			}
		}
	})

	t.Run("leaves the same surface inline when the window is large", func(t *testing.T) {
		selected := toolNames(selection.SelectRequestTools(buildDeferredSurface(), selection.DeferralOptions{ContextWindow: intPtr(200_000)}))
		joined := strings.Join(selected, ",")
		if !strings.Contains(joined, "mcp__server__a") || strings.Contains(joined, selection.ToolSearchName) {
			t.Fatalf("unexpected selection %v", selected)
		}
	})

	t.Run("never advertises a catalog when there is nothing behind it", func(t *testing.T) {
		items := []tools.Tool{deferTool("Read", "", 0), deferTool(selection.ToolSearchName, "", 0)}
		selected := toolNames(selection.SelectRequestTools(items, selection.DeferralOptions{}))
		if !reflect.DeepEqual(selected, []string{"Read"}) {
			t.Fatalf("got %v, want [Read]", selected)
		}
	})

	t.Run("keeps MCP tools visible when the catalog was not permitted", func(t *testing.T) {
		items := []tools.Tool{deferTool("Read", "", 0)}
		for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
			items = append(items, deferMcp(name, "a description", 2_000))
		}
		selected := toolNames(selection.SelectRequestTools(items, selection.DeferralOptions{ContextWindow: intPtr(1_000)}))
		joined := strings.Join(selected, ",")
		if !strings.Contains(joined, "mcp__server__a") || strings.Contains(joined, selection.ToolSearchName) {
			t.Fatalf("unexpected selection %v", selected)
		}
	})
}

func builtinTool(name, description string, padding int) tools.Tool {
	tool := deferTool(name, description, padding)
	tool.IsBuiltIn = true
	return tool
}

func TestDeferredBuiltins(t *testing.T) {
	situational := []string{"WebSearch", "Browser", "Computer", "NotebookEdit", "Search", "Glob", "Todo"}
	core := []string{"Read", "Edit", "Bash"}

	t.Run("withholds the situational set behind the catalog", func(t *testing.T) {
		items := []tools.Tool{}
		for _, name := range core {
			items = append(items, builtinTool(name, "", 0))
		}
		for _, name := range situational {
			items = append(items, builtinTool(name, "", 0))
		}
		items = append(items, selection.ToolSearchTool)
		selected := toolNames(selection.SelectRequestTools(items, selection.DeferralOptions{}))
		want := append(append([]string{}, core...), selection.ToolSearchName)
		sort.Strings(want)
		if !reflect.DeepEqual(selected, want) {
			t.Fatalf("got %v, want %v", selected, want)
		}
		for _, name := range situational {
			for _, got := range selected {
				if got == name {
					t.Fatalf("situational %s should be withheld", name)
				}
			}
		}
	})

	t.Run("keeps everything inline when the catalog is not permitted", func(t *testing.T) {
		items := []tools.Tool{}
		for _, name := range append(append([]string{}, core...), situational...) {
			items = append(items, builtinTool(name, "", 0))
		}
		selected := toolNames(selection.SelectRequestTools(items, selection.DeferralOptions{}))
		want := append(append([]string{}, core...), situational...)
		sort.Strings(want)
		if !reflect.DeepEqual(selected, want) {
			t.Fatalf("got %v, want %v", selected, want)
		}
	})

	t.Run("lets the operator turn built-in deferral off", func(t *testing.T) {
		t.Setenv("TNT_DEFER_BUILTIN_TOOLS", "0")
		items := []tools.Tool{}
		for _, name := range core {
			items = append(items, builtinTool(name, "", 0))
		}
		items = append(items, builtinTool("WebSearch", "", 0), selection.ToolSearchTool)
		selected := toolNames(selection.SelectRequestTools(items, selection.DeferralOptions{}))
		joined := strings.Join(selected, ",")
		if !strings.Contains(joined, "WebSearch") || strings.Contains(joined, selection.ToolSearchName) {
			t.Fatalf("unexpected selection %v", selected)
		}
	})

	t.Run("builds a compact entry with a signature and one sentence", func(t *testing.T) {
		search := builtinTool("WebSearch", "Search the web. More detail follows.", 0)
		search.Parameters = tools.ToolParametersSchema{
			Type:     "object",
			Required: []string{"query"},
			Properties: map[string]tools.ParameterSchema{
				"query":       {Type: "string", Description: "query"},
				"max_results": {Type: "number", Description: "limit"},
			},
		}
		// Go 端参数 schema 用 map，签名字段按名称排序；内容与 TS 一致。
		want := "- WebSearch{max_results?: number, query: string}: Search the web."
		if got := selection.BuildDeferredCatalog([]tools.Tool{search}); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("classifies MCP and the situational set, not core tools", func(t *testing.T) {
		if !selection.IsDeferredTool(deferMcp("x", "", 0)) {
			t.Error("MCP tool should be deferred")
		}
		if !selection.IsDeferredTool(builtinTool("WebSearch", "", 0)) {
			t.Error("WebSearch should be deferred")
		}
		if selection.IsDeferredTool(builtinTool("Read", "", 0)) {
			t.Error("Read must not be deferred")
		}
	})

	t.Run("attaches search, glob and todo at the engineering level", func(t *testing.T) {
		items := []tools.Tool{}
		for _, name := range []string{"Read", "Edit", "Bash", "Search", "Glob", "Todo"} {
			items = append(items, builtinTool(name, "", 0))
		}
		items = append(items, selection.ToolSearchTool)
		selected := toolNames(selection.SelectRequestTools(items, selection.DeferralOptions{LargeTask: true}))
		want := []string{"Bash", "Edit", "Glob", "Read", "Search", "Todo"}
		if !reflect.DeepEqual(selected, want) {
			t.Fatalf("got %v, want %v", selected, want)
		}
	})

	t.Run("withholds delegation tools at the depth limit, keeping SendMessage", func(t *testing.T) {
		items := []tools.Tool{
			builtinTool("Read", "", 0),
			builtinTool("Subagent", "", 0),
			builtinTool("TaskOutput", "", 0),
			builtinTool("SendMessage", "", 0),
		}
		got := toolNames(selection.WithoutDelegationTools(items, false))
		if !reflect.DeepEqual(got, []string{"Read", "SendMessage"}) {
			t.Fatalf("got %v", got)
		}
		if len(selection.WithoutDelegationTools(items, true)) != 4 {
			t.Fatal("canDelegate=true must keep all tools")
		}
	})
}
