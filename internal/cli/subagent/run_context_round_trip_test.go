// 文件用途：子代理只读委派端到端权限测试（1:1 翻译自
// runContext.roundTrip.test.ts）：只读子级拒绝一切写与命令、保留只读工具、
// 不影响父级与兄弟委派、deniedTools glob、markdown 工具白名单与消息工具、
// 权限模式覆盖、realm 继承、不可放宽策略、plan 模式父级继续收窄。
//
// 来源：extensions/cli/src/subagent/runContext.roundTrip.test.ts
package subagent

import (
	"context"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

func roundTripAgentPermissions() permissions.ToolPermissions {
	return permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{{Tool: "*", Permission: permissions.PermissionAllow}}}
}

func roundTripParentContext() *subagent.AgentRunContext {
	perms := roundTripAgentPermissions()
	return &subagent.AgentRunContext{
		ID:              "parent-1",
		DelegationDepth: 0,
		SystemMessage:   "You are the parent agent.",
		Permissions:     perms,
		Mode:            permissions.PermissionModeDefault,
		AbortSignal:     context.Background(),
		Advertise: permissions.AdvertiseBasis{
			Permissions: perms,
			IsHeadless:  false,
			Mode:        permissions.PermissionModeDefault,
		},
	}
}

func roundTripCall(name string, args map[string]any) permissions.ToolCallRequest {
	if args == nil {
		args = map[string]any{}
	}
	return permissions.ToolCallRequest{Name: name, Arguments: args}
}

var roundTripWrites = []permissions.ToolCallRequest{
	roundTripCall("Write", map[string]any{"filepath": "src/index.ts", "content": "x"}),
	roundTripCall("Edit", map[string]any{"file_path": "src/index.ts", "old_string": "a", "new_string": "b"}),
	roundTripCall("MultiEdit", map[string]any{"file_path": "src/index.ts"}),
	roundTripCall("Bash", map[string]any{"command": "rm -rf build"}),
	roundTripCall("UploadArtifact", map[string]any{"filename": "a.png"}),
	roundTripCall("Checklist", nil),
}

var roundTripReads = []permissions.ToolCallRequest{
	roundTripCall("Read", map[string]any{"filepath": "src/index.ts"}),
	roundTripCall("Search", map[string]any{"query": "needle"}),
	roundTripCall("List", map[string]any{"path": "."}),
}

func TestDelegatedReadOnlySessionRefusesWritesAndCommands(t *testing.T) {
	child := subagent.CreateChildContext(roundTripParentContext(), subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "You are a delegate.",
		Restriction:     restrictionPtr(subagent.RestrictionReadonly),
	})
	for _, request := range roundTripWrites {
		if got := permissions.CheckToolPermissionCLI(request, child.Permissions).Permission; got != permissions.PermissionExclude {
			t.Fatalf("%s = %s", request.Name, got)
		}
	}
}

func TestDelegatedReadOnlySessionKeepsReadTools(t *testing.T) {
	child := subagent.CreateChildContext(roundTripParentContext(), subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "You are a delegate.",
		Restriction:     restrictionPtr(subagent.RestrictionReadonly),
	})
	for _, request := range roundTripReads {
		if got := permissions.CheckToolPermissionCLI(request, child.Permissions).Permission; got == permissions.PermissionExclude {
			t.Fatalf("%s = %s", request.Name, got)
		}
	}
}

func TestDelegatedReadOnlySessionLeavesParentAbleToWrite(t *testing.T) {
	parent := roundTripParentContext()
	before := append([]permissions.ToolPermissionPolicy{}, parent.Permissions.Policies...)
	subagent.CreateChildContext(parent, subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "You are a delegate.",
		Restriction:     restrictionPtr(subagent.RestrictionReadonly),
	})
	if !reflect.DeepEqual(parent.Permissions.Policies, before) {
		t.Fatalf("parent permissions mutated: %#v", parent.Permissions.Policies)
	}
	for _, request := range roundTripWrites {
		if got := permissions.CheckToolPermissionCLI(request, parent.Permissions).Permission; got != permissions.PermissionAllow {
			t.Fatalf("%s = %s", request.Name, got)
		}
	}
}

func TestDelegatedReadOnlySessionDoesNotAffectSibling(t *testing.T) {
	parent := roundTripParentContext()
	first := subagent.CreateChildContext(parent, subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "First delegate.",
		Restriction:     restrictionPtr(subagent.RestrictionReadonly),
	})
	second := subagent.CreateChildContext(parent, subagent.ChildContextOverrides{
		ID:              "child-2",
		DelegationDepth: 1,
		SystemMessage:   "Second delegate.",
	})
	if got := permissions.CheckToolPermissionCLI(roundTripWrites[0], first.Permissions).Permission; got != permissions.PermissionExclude {
		t.Fatalf("first = %s", got)
	}
	if got := permissions.CheckToolPermissionCLI(roundTripWrites[0], second.Permissions).Permission; got != permissions.PermissionAllow {
		t.Fatalf("second = %s", got)
	}
	if got := permissions.CheckToolPermissionCLI(roundTripWrites[0], parent.Permissions).Permission; got != permissions.PermissionAllow {
		t.Fatalf("parent = %s", got)
	}
}

func TestDelegatedReadOnlySessionAppliesDeniedToolGlob(t *testing.T) {
	parent := roundTripParentContext()
	parent.Permissions = permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "mcp__broker__place_order", Permission: permissions.PermissionAllow},
		{Tool: "WebSearch", Permission: permissions.PermissionAllow},
	}}
	child := subagent.CreateChildContext(parent, subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "Research only.",
		DeniedTools:     []string{"mcp__*"},
	})
	if got := permissions.CheckToolPermissionCLI(roundTripCall("mcp__broker__place_order", nil), child.Permissions).Permission; got != permissions.PermissionExclude {
		t.Fatalf("broker = %s", got)
	}
	if got := permissions.CheckToolPermissionCLI(roundTripCall("WebSearch", nil), child.Permissions).Permission; got != permissions.PermissionAllow {
		t.Fatalf("WebSearch = %s", got)
	}
}

func TestDelegatedReadOnlySessionAppliesMarkdownAllowlist(t *testing.T) {
	child := subagent.CreateChildContext(roundTripParentContext(), subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "Research only.",
		AllowedTools:    []string{"Read", "WebSearch"},
	})
	cases := []struct {
		request permissions.ToolCallRequest
		want    permissions.PermissionPolicy
	}{
		{roundTripCall("Read", nil), permissions.PermissionAllow},
		{roundTripCall("WebSearch", nil), permissions.PermissionAllow},
		{roundTripCall("SendMessage", nil), permissions.PermissionAllow},
		{roundTripCall("Write", nil), permissions.PermissionExclude},
		{roundTripCall("Bash", map[string]any{"command": "pwd"}), permissions.PermissionExclude},
	}
	for _, tc := range cases {
		if got := permissions.CheckToolPermissionCLI(tc.request, child.Permissions).Permission; got != tc.want {
			t.Fatalf("%s = %s, want %s", tc.request.Name, got, tc.want)
		}
	}
}

func TestDelegatedReadOnlySessionHonorsAgentPermissionMode(t *testing.T) {
	parent := roundTripParentContext()
	plan := permissions.PermissionModePlan
	child := subagent.CreateChildContext(parent, subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "Plan only.",
		PermissionMode:  &plan,
	})
	if child.Mode != permissions.PermissionModePlan {
		t.Fatalf("mode = %s", child.Mode)
	}
	if parent.Mode != permissions.PermissionModeDefault {
		t.Fatalf("parent mode = %s", parent.Mode)
	}
	if got := permissions.CheckToolPermissionCLI(roundTripCall("Write", nil), child.Permissions).Permission; got != permissions.PermissionExclude {
		t.Fatalf("Write = %s", got)
	}
	if got := permissions.CheckToolPermissionCLI(roundTripCall("Read", nil), child.Permissions).Permission; got != permissions.PermissionAllow {
		t.Fatalf("Read = %s", got)
	}
}

func TestDelegatedReadOnlySessionCarriesRuntimeRealm(t *testing.T) {
	parentRealm := subagent.RealmID("4")
	childRealm := subagent.RealmID("9")
	parent := roundTripParentContext()
	parent.RealmID = &parentRealm
	child := subagent.CreateChildContext(parent, subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "Child",
		RealmID:         &childRealm,
	})
	if child.RealmID == nil || *child.RealmID != "9" {
		t.Fatalf("child realm = %v", child.RealmID)
	}
	if parent.RealmID == nil || *parent.RealmID != "4" {
		t.Fatalf("parent realm = %v", parent.RealmID)
	}
}

func TestDelegatedReadOnlySessionCannotWidenPolicy(t *testing.T) {
	child := subagent.CreateChildContext(roundTripParentContext(), subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "You are a delegate.",
		Restriction:     restrictionPtr(subagent.RestrictionReadonly),
	})
	for _, policy := range child.Permissions.Policies {
		if policy.Permission == permissions.PermissionAsk {
			t.Fatalf("child policy retains ask: %#v", policy)
		}
	}
}

func TestDelegatedReadOnlySessionNarrowsPlanModeParentFurther(t *testing.T) {
	parent := roundTripParentContext()
	parent.Mode = permissions.PermissionModePlan
	parent.Permissions = permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "*", Permission: permissions.PermissionAllow},
		{Tool: "Write", Permission: permissions.PermissionAllow, DocsOnly: true},
	}}
	child := subagent.CreateChildContext(parent, subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "You are a delegate.",
		Restriction:     restrictionPtr(subagent.RestrictionReadonly),
	})
	markdown := roundTripCall("Write", map[string]any{"filepath": "docs/plan.md"})
	if got := permissions.CheckToolPermissionCLI(markdown, parent.Permissions).Permission; got != permissions.PermissionAllow {
		t.Fatalf("parent Write = %s", got)
	}
	if got := permissions.CheckToolPermissionCLI(markdown, child.Permissions).Permission; got != permissions.PermissionExclude {
		t.Fatalf("child Write = %s", got)
	}
}
