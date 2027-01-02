package selection_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
)

func TestRequestToolsTiered(t *testing.T) {
	previousProvider := selection.AvailableToolsProvider
	previousPermission := selection.CheckToolPermissionFn
	defer func() {
		selection.AvailableToolsProvider = previousProvider
		selection.CheckToolPermissionFn = previousPermission
	}()
	selection.CheckToolPermissionFn = nil
	selection.AvailableToolsProvider = func(bool, bool) []tools.Tool {
		return []tools.Tool{
			requestTool("Read", "read"),
			requestTool("WebSearch", "search the web"),
			requestTool("Subagent", "delegate"),
			requestTool("Browser", "operate a browser"),
			requestTool("Computer", "operate the computer"),
			selection.ToolSearchTool,
		}
	}

	small := selection.GetRequestToolsTiered(false, nil, true, nil, false)
	if len(small) != 2 {
		t.Fatalf("small task tools = %d, want Read + ToolSearch", len(small))
	}
	large := selection.GetRequestToolsTiered(false, nil, true, nil, true)
	if len(large) != 4 {
		t.Fatalf("large task tools = %d, want Read, WebSearch, Subagent + ToolSearch", len(large))
	}
	full := selection.GetRequestToolsForMode(false, nil, true, nil, false, true)
	if len(full) != 5 {
		t.Fatalf("full mode tools = %d, want all five built-ins inline", len(full))
	}
}
