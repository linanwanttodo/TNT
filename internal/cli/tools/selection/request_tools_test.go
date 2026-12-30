// 请求的工具清单：情境内置工具被目录隐藏、目录描述列出隐藏名、被隐藏的工具仍可执行。
// 来源：extensions/cli/src/tools/selection/requestTools.test.ts
package selection_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
)

func requestTool(name, description string) tools.Tool {
	return tools.Tool{
		Name:          name,
		DisplayName:   name,
		Description:   description,
		Parameters:    tools.ToolParametersSchema{Type: "object", Properties: map[string]tools.ParameterSchema{}},
		Readonly:      true,
		IsBuiltIn:     true,
		Interruptible: tools.ToolInterruptibilityNever,
		Run:           func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) { return "ok", nil },
	}
}

func TestRequestDeferredCatalog(t *testing.T) {
	previousProvider := selection.AvailableToolsProvider
	previousPermission := selection.CheckToolPermissionFn
	defer func() {
		selection.AvailableToolsProvider = previousProvider
		selection.CheckToolPermissionFn = previousPermission
	}()
	selection.CheckToolPermissionFn = nil
	selection.AvailableToolsProvider = func(isHeadless bool, canDelegate bool) []tools.Tool {
		return []tools.Tool{
			requestTool("Computer", "operate the computer"),
			requestTool("WebSearch", "search the web"),
			requestTool("Read", "read a file"),
			requestTool("Edit", "edit a file"),
			selection.ToolSearchTool,
		}
	}

	t.Run("hides a situational built-in behind a catalog that names it", func(t *testing.T) {
		offered := selection.GetRequestTools(false, nil, true, nil)
		names := make(map[string]string, len(offered))
		for _, item := range offered {
			names[item.Function.Name] = item.Function.Description
		}
		if _, ok := names["Computer"]; ok {
			t.Fatal("Computer should be hidden")
		}
		if _, ok := names["WebSearch"]; ok {
			t.Fatal("WebSearch should be hidden")
		}
		if _, ok := names["Read"]; !ok {
			t.Fatal("Read should be offered")
		}
		if _, ok := names["Edit"]; !ok {
			t.Fatal("Edit should be offered")
		}
		catalog, ok := names[selection.ToolSearchName]
		if !ok {
			t.Fatal("ToolSearch should be offered")
		}
		for _, want := range []string{"Deferred tools", "Computer", "WebSearch"} {
			if !strings.Contains(catalog, want) {
				t.Fatalf("catalog description missing %q: %s", want, catalog)
			}
		}
	})

	t.Run("keeps a withheld tool executable once its name is known", func(t *testing.T) {
		previousHook := stream.GetAllAvailableToolsHook
		defer func() { stream.GetAllAvailableToolsHook = previousHook }()
		stream.GetAllAvailableToolsHook = func(ctx context.Context, isHeadless bool, canDelegate bool) []tools.Tool {
			return []tools.Tool{
				requestTool("Computer", "operate the computer"),
				selection.ToolSearchTool,
			}
		}
		result := stream.PreprocessStreamedToolCalls(context.Background(), false, []tools.ToolCall{{
			ID:            "call_hidden",
			Name:          "Computer",
			Arguments:     map[string]any{"action": "wait", "ms": float64(0)},
			ArgumentsStr:  `{"action":"wait","ms":0}`,
			StartNotified: false,
		}}, nil, true)
		if len(result.ErrorChatEntries) != 0 {
			t.Fatalf("unexpected error entries: %v", result.ErrorChatEntries)
		}
		if len(result.PreprocessedCalls) != 1 {
			t.Fatalf("preprocessed = %d, want 1", len(result.PreprocessedCalls))
		}
		if result.PreprocessedCalls[0].Name != "Computer" {
			t.Fatalf("name = %q, want Computer", result.PreprocessedCalls[0].Name)
		}
	})
}
