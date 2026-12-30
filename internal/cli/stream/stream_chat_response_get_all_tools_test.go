// 请求工具筛选测试：模式、headless、显式 allow/exclude 与稳定顺序。
//
// 来源：extensions/cli/src/stream/streamChatResponse.getAllTools.test.ts
package stream_test

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
)

func toolNamesOf(requestTools []toolNamed) []string {
	out := make([]string, 0, len(requestTools))
	for _, tool := range requestTools {
		out = append(out, tool.name)
	}
	return out
}

type toolNamed struct{ name string }

func containsName(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

func getAllToolsFixture(t *testing.T) {
	t.Helper()
	prevAvailable := selection.AvailableToolsProvider
	prevState := selection.EnginePermissionStateProvider
	prevCheck := selection.CheckToolPermissionFn
	prevContext := selection.EngineContextWindowProvider
	t.Cleanup(func() {
		selection.AvailableToolsProvider = prevAvailable
		selection.EnginePermissionStateProvider = prevState
		selection.CheckToolPermissionFn = prevCheck
		selection.EngineContextWindowProvider = prevContext
	})
	selection.AvailableToolsProvider = func(bool, bool) []tools.Tool {
		return []tools.Tool{
			{Name: "Bash", Readonly: false},
			{Name: "Read", Readonly: true},
			{Name: "List", Readonly: true},
			{Name: "Fetch", Readonly: true},
			{Name: "Checklist", Readonly: true},
			{Name: "Write", Readonly: false},
			{Name: "Edit", Readonly: false},
			{Name: "MultiEdit", Readonly: false},
		}
	}
	selection.EngineContextWindowProvider = func() int { return 200_000 }
	selection.CheckToolPermissionFn = func(call permissions.ToolCallRequest, perms permissions.ToolPermissions) permissions.PermissionCheckResult {
		return permissions.CheckToolPermission(call, perms, permissions.CliPermissionCheckContext)
	}
}

func setToolsPermissionState(mode permissions.PermissionMode, allow, exclude []string) {
	policies := []permissions.ToolPermissionPolicy{}
	if mode == permissions.PermissionModePlan {
		policies = append(policies,
			permissions.ToolPermissionPolicy{Tool: "Write", Permission: permissions.PermissionExclude},
			permissions.ToolPermissionPolicy{Tool: "Edit", Permission: permissions.PermissionExclude},
			permissions.ToolPermissionPolicy{Tool: "MultiEdit", Permission: permissions.PermissionExclude},
		)
		for _, name := range []string{"Read", "List", "Fetch", "Checklist", "Bash"} {
			policies = append(policies, permissions.ToolPermissionPolicy{Tool: name, Permission: permissions.PermissionAllow})
		}
	} else {
		for _, name := range exclude {
			policies = append(policies, permissions.ToolPermissionPolicy{Tool: name, Permission: permissions.PermissionExclude})
		}
		for _, name := range allow {
			policies = append(policies, permissions.ToolPermissionPolicy{Tool: name, Permission: permissions.PermissionAllow})
		}
		if mode == permissions.PermissionModeBypassPermissions || mode == permissions.PermissionModeAuto {
			policies = append(policies, permissions.ToolPermissionPolicy{Tool: "*", Permission: permissions.PermissionAllow})
		} else {
			for _, name := range []string{"Read", "List", "Fetch", "Checklist"} {
				policies = append(policies, permissions.ToolPermissionPolicy{Tool: name, Permission: permissions.PermissionAllow})
			}
			for _, name := range []string{"Write", "Edit", "MultiEdit", "Bash"} {
				policies = append(policies, permissions.ToolPermissionPolicy{Tool: name, Permission: permissions.PermissionAsk})
			}
		}
	}
	selection.EnginePermissionStateProvider = func() selection.EnginePermissionState {
		return selection.EnginePermissionState{
			Permissions: permissions.ToolPermissions{Policies: policies},
			Mode:        mode,
		}
	}
}

func requestToolNames(isHeadless bool) []string {
	requestTools := selection.GetRequestTools(isHeadless, nil, false, nil)
	out := make([]string, 0, len(requestTools))
	for _, tool := range requestTools {
		out = append(out, tool.Function.Name)
	}
	return out
}

func TestGetRequestToolsFiltersByModeAndHeadless(t *testing.T) {
	getAllToolsFixture(t)
	tests := []struct {
		name       string
		mode       permissions.PermissionMode
		isHeadless bool
		allow      []string
		exclude    []string
		wantIn     []string
		wantOut    []string
	}{
		{
			name:    "plan mode excludes write tools",
			mode:    permissions.PermissionModePlan,
			wantIn:  []string{"Bash", "Read", "List", "Fetch", "Checklist"},
			wantOut: []string{"Write", "Edit"},
		},
		{
			name:   "normal mode includes write tools",
			mode:   permissions.PermissionModeDefault,
			wantIn: []string{"Bash", "Read", "Write", "MultiEdit"},
		},
		{
			name:   "auto mode includes all tools",
			mode:   permissions.PermissionModeBypassPermissions,
			wantIn: []string{"Bash", "Read", "Write", "MultiEdit"},
		},
		{
			name:       "headless withholds ask tools",
			mode:       permissions.PermissionModeDefault,
			isHeadless: true,
			wantIn:     []string{"Read"},
			wantOut:    []string{"Edit", "Write", "MultiEdit", "Bash"},
		},
		{
			name:       "headless auto offers ask tools",
			mode:       permissions.PermissionModeAuto,
			isHeadless: true,
			wantIn:     []string{"Write", "Bash"},
		},
		{
			name:    "explicit exclude removes tool",
			mode:    permissions.PermissionModeDefault,
			exclude: []string{"Read"},
			wantIn:  []string{"Bash", "Write", "List"},
			wantOut: []string{"Read"},
		},
		{
			name:    "plan mode overrides allow flags",
			mode:    permissions.PermissionModePlan,
			allow:   []string{"Write", "Edit"},
			wantIn:  []string{"Bash", "Read", "List"},
			wantOut: []string{"Write", "Edit"},
		},
		{
			name:       "headless allow names write tool",
			mode:       permissions.PermissionModeDefault,
			isHeadless: true,
			allow:      []string{"Write"},
			wantIn:     []string{"Write"},
			wantOut:    []string{"Bash"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setToolsPermissionState(tt.mode, tt.allow, tt.exclude)
			names := requestToolNames(tt.isHeadless)
			for _, want := range tt.wantIn {
				if !containsName(names, want) {
					t.Fatalf("tools = %v, missing %q", names, want)
				}
			}
			for _, unwanted := range tt.wantOut {
				if containsName(names, unwanted) {
					t.Fatalf("tools = %v, unexpectedly contains %q", names, unwanted)
				}
			}
		})
	}
}

func TestGetRequestToolsReturnsStableOrder(t *testing.T) {
	getAllToolsFixture(t)
	setToolsPermissionState(permissions.PermissionModeDefault, nil, nil)
	first := requestToolNames(false)
	second := requestToolNames(false)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("tool order changed: %v vs %v", first, second)
	}
}
