// 流式中切换权限模式测试：每次请求工具清单按当前模式即时重算。
//
// 来源：extensions/cli/src/stream/streamChatResponse.modeSwitch.test.ts
package stream_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
)

func switchMode(mode permissions.PermissionMode) {
	selection.EnginePermissionStateProvider = func() selection.EnginePermissionState {
		policies := []permissions.ToolPermissionPolicy{}
		if mode == permissions.PermissionModePlan {
			policies = append(policies,
				permissions.ToolPermissionPolicy{Tool: "Write", Permission: permissions.PermissionExclude},
				permissions.ToolPermissionPolicy{Tool: "MultiEdit", Permission: permissions.PermissionExclude},
			)
		} else {
			policies = append(policies, permissions.ToolPermissionPolicy{Tool: "*", Permission: permissions.PermissionAllow})
		}
		return selection.EnginePermissionState{
			Permissions: permissions.ToolPermissions{Policies: policies},
			Mode:        mode,
		}
	}
}

func TestModeSwitchDemonstratesFreshToolLists(t *testing.T) {
	getAllToolsFixture(t)
	switchMode(permissions.PermissionModeDefault)
	if !containsName(requestToolNames(false), "Write") {
		t.Fatal("default mode missing Write")
	}
	switchMode(permissions.PermissionModePlan)
	if containsName(requestToolNames(false), "Write") {
		t.Fatal("plan mode stale tool list still has Write")
	}
}

func TestModeSwitchDuringStreamingRecomputesTools(t *testing.T) {
	getAllToolsFixture(t)
	switchMode(permissions.PermissionModeDefault)
	names := requestToolNames(false)
	if !containsName(names, "Write") || !containsName(names, "MultiEdit") {
		t.Fatalf("default tools = %v", names)
	}

	switchMode(permissions.PermissionModePlan)
	names = requestToolNames(false)
	if containsName(names, "Write") || containsName(names, "MultiEdit") {
		t.Fatalf("plan tools still contain write tools: %v", names)
	}
	for _, want := range []string{"Read", "Bash", "List"} {
		if !containsName(names, want) {
			t.Fatalf("plan tools = %v, missing %q", names, want)
		}
	}

	switchMode(permissions.PermissionModeBypassPermissions)
	names = requestToolNames(false)
	for _, want := range []string{"Write", "MultiEdit", "Read"} {
		if !containsName(names, want) {
			t.Fatalf("bypass tools = %v, missing %q", names, want)
		}
	}
}
