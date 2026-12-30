// 延后工具目录的排序、回答格式与 select: 精确匹配。
// 来源：extensions/cli/src/tools/selection/search.test.ts
package selection_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
)

func mcpTool(name, description string, padding int) tools.Tool {
	if description == "" {
		description = "does something"
	}
	return tools.Tool{
		Name:          "mcp__server__" + name,
		DisplayName:   name,
		Description:   description + strings.Repeat(" x", padding),
		Parameters:    tools.ToolParametersSchema{Type: "object", Properties: map[string]tools.ParameterSchema{}},
		Readonly:      true,
		IsBuiltIn:     false,
		Interruptible: tools.ToolInterruptibilityNever,
		Run:           func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) { return "", nil },
	}
}

func toolNames(items []tools.Tool) []string {
	names := make([]string, len(items))
	for i, tool := range items {
		names[i] = tool.Name
	}
	return names
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSelectionSearchRanking(t *testing.T) {
	catalog := []tools.Tool{
		mcpTool("list_issues", "List the issues in a project", 0),
		mcpTool("create_issue", "Create an issue with a title and body", 0),
		mcpTool("search_documents", "Search documents and create excerpts", 0),
	}

	t.Run("puts a name match ahead of a description match", func(t *testing.T) {
		ranked := selection.RankTools(catalog, "create", 2)
		want := []string{"mcp__server__create_issue", "mcp__server__search_documents"}
		if got := toolNames(ranked); !equalStrings(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("returns name order for an empty query", func(t *testing.T) {
		ranked := selection.RankTools(catalog, "", 2)
		want := []string{"mcp__server__create_issue", "mcp__server__list_issues"}
		if got := toolNames(ranked); !equalStrings(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("drops tools that match nothing instead of padding the answer", func(t *testing.T) {
		if got := selection.RankTools(catalog, "billing", 5); len(got) != 0 {
			t.Fatalf("got %v, want empty", toolNames(got))
		}
	})
}

func TestSelectionSearchCatalogAnswer(t *testing.T) {
	t.Run("says when nothing is deferred", func(t *testing.T) {
		answer := selection.FormatToolMatches(nil, 0, "x")
		if !strings.Contains(answer, "No deferred tools are available") {
			t.Fatalf("unexpected answer: %s", answer)
		}
	})

	t.Run("names the total so a miss does not read as an empty server", func(t *testing.T) {
		answer := selection.FormatToolMatches(nil, 9, "x")
		if !strings.Contains(answer, "9 tools are deferred") || !strings.Contains(answer, "empty one") {
			t.Fatalf("unexpected answer: %s", answer)
		}
	})

	t.Run("carries the parameter schema the model has to call with", func(t *testing.T) {
		answer := selection.FormatToolMatches([]tools.Tool{mcpTool("create_issue", "Create an issue", 0)}, 1, "create")
		if !strings.Contains(answer, "mcp__server__create_issue") || !strings.Contains(answer, `"type":"object"`) {
			t.Fatalf("unexpected answer: %s", answer)
		}
	})

	t.Run("caps a large answer and points at the way to narrow it", func(t *testing.T) {
		wide := make([]tools.Tool, 20)
		for i := range wide {
			wide[i] = mcpTool("tool_"+itoa(i), "does something", 600)
		}
		answer := selection.FormatToolMatches(wide, len(wide), "")
		if len(answer) > 12_200 {
			t.Fatalf("answer length = %d, want <= 12200", len(answer))
		}
		if !strings.Contains(answer, "narrow the query") {
			t.Fatalf("unexpected answer: %s", answer)
		}
	})
}

func TestSelectionMatchDeferredTools(t *testing.T) {
	catalog := []tools.Tool{
		mcpTool("list_issues", "List the issues in a project", 0),
		mcpTool("create_issue", "Create an issue with a title", 0),
	}

	t.Run("selects exact names, case-insensitively", func(t *testing.T) {
		matched := selection.MatchDeferredTools(catalog, "select:MCP__SERVER__CREATE_ISSUE, missing", 5)
		want := []string{"mcp__server__create_issue"}
		if got := toolNames(matched); !equalStrings(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("caps a select list at the requested limit", func(t *testing.T) {
		matched := selection.MatchDeferredTools(catalog, "select:mcp__server__list_issues,mcp__server__create_issue", 1)
		if len(matched) != 1 {
			t.Fatalf("len = %d, want 1", len(matched))
		}
	})

	t.Run("falls back to ranking for a normal query", func(t *testing.T) {
		matched := selection.MatchDeferredTools(catalog, "create", 5)
		want := []string{"mcp__server__create_issue"}
		if got := toolNames(matched); !equalStrings(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
