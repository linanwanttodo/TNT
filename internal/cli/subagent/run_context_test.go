// 文件用途：子代理运行上下文测试（1:1 翻译自 runContext.test.ts）：deniedTools
// 排除与提示词、权限收窄（只读/no-writes/ask 降级/不可放宽/通配符展开）、
// createChildContext 的父子链接、模式与中止信号继承、子上下文相互独立，以及
// 受限制子级的写工具覆盖。
//
// 来源：extensions/cli/src/subagent/runContext.test.ts
package subagent

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

func runContextParent(perms permissions.ToolPermissions, overrides ...func(*subagent.AgentRunContext)) *subagent.AgentRunContext {
	ctx := &subagent.AgentRunContext{
		ID:              "root",
		DelegationDepth: 0,
		SystemMessage:   "base",
		Permissions:     perms,
		Mode:            permissions.PermissionModeDefault,
		AbortSignal:     context.Background(),
		Advertise: permissions.AdvertiseBasis{
			Permissions: perms,
			IsHeadless:  false,
			Mode:        permissions.PermissionModeDefault,
		},
	}
	for _, override := range overrides {
		override(ctx)
	}
	return ctx
}

func checkPermission(tool string, perms permissions.ToolPermissions) permissions.PermissionPolicy {
	return permissions.CheckToolPermissionCLI(permissions.ToolCallRequest{Name: tool, Arguments: map[string]any{}}, perms).Permission
}

func wildcardAllow() permissions.ToolPermissions {
	return permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{{Tool: "*", Permission: permissions.PermissionAllow}}}
}

func restrictionPtr(value subagent.SubagentRestriction) *subagent.SubagentRestriction {
	return &value
}

func hasPolicy(policies []permissions.ToolPermissionPolicy, want permissions.ToolPermissionPolicy) bool {
	for _, policy := range policies {
		if policy.Tool == want.Tool && policy.Permission == want.Permission {
			return true
		}
	}
	return false
}

func TestRunContextDeniedToolsExcludeNamedTool(t *testing.T) {
	result := subagent.NarrowPermissions(wildcardAllow(), subagent.NarrowPermissionsOptions{
		DeniedTools: []string{"AskQuestion", "Exit"},
	})
	for _, tool := range []string{"AskQuestion", "Exit"} {
		if got := checkPermission(tool, result); got != permissions.PermissionExclude {
			t.Fatalf("%s = %s", tool, got)
		}
	}
	if got := checkPermission("Read", result); got != permissions.PermissionAllow {
		t.Fatalf("Read = %s", got)
	}
}

func TestRunContextDeniedToolsAddsToRestriction(t *testing.T) {
	result := subagent.NarrowPermissions(wildcardAllow(), subagent.NarrowPermissionsOptions{
		Restriction: restrictionPtr(subagent.RestrictionNoWrites),
		DeniedTools: []string{"AskQuestion"},
	})
	if got := checkPermission("Write", result); got != permissions.PermissionExclude {
		t.Fatalf("Write = %s", got)
	}
	if got := checkPermission("AskQuestion", result); got != permissions.PermissionExclude {
		t.Fatalf("AskQuestion = %s", got)
	}
	if got := checkPermission("Bash", result); got != permissions.PermissionAllow {
		t.Fatalf("Bash = %s", got)
	}
}

func TestRunContextCutsDesktopControlFromRestrictedChild(t *testing.T) {
	for _, restriction := range []subagent.SubagentRestriction{subagent.RestrictionReadonly, subagent.RestrictionNoWrites} {
		result := subagent.NarrowPermissions(wildcardAllow(), subagent.NarrowPermissionsOptions{
			Restriction: restrictionPtr(restriction),
		})
		if got := checkPermission("Computer", result); got != permissions.PermissionExclude {
			t.Fatalf("%s Computer = %s", restriction, got)
		}
	}
}

func TestRunContextNamesMissingToolsInChildPrompt(t *testing.T) {
	child := subagent.CreateChildContext(
		runContextParent(wildcardAllow()),
		subagent.ChildContextOverrides{
			ID:              "child",
			DelegationDepth: 1,
			SystemMessage:   "base system",
			DeniedTools:     []string{"AskQuestion"},
		},
	)
	if !strings.Contains(child.SystemMessage, "These tools are not available to you: AskQuestion.") {
		t.Fatalf("systemMessage = %s", child.SystemMessage)
	}
	if got := checkPermission("AskQuestion", child.Permissions); got != permissions.PermissionExclude {
		t.Fatalf("AskQuestion = %s", got)
	}
}

func TestRunContextNarrowPermissionsKeepsAllowWhenNotReadonly(t *testing.T) {
	result := subagent.NarrowPermissions(
		permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{{Tool: "Read", Permission: permissions.PermissionAllow}}},
		subagent.NarrowPermissionsOptions{},
	)
	want := []permissions.ToolPermissionPolicy{{Tool: "Read", Permission: permissions.PermissionAllow}}
	if !reflect.DeepEqual(result.Policies, want) {
		t.Fatalf("policies = %#v", result.Policies)
	}
}

func TestRunContextNarrowPermissionsSeparatesNoWritesFromNoCommands(t *testing.T) {
	noWrites := subagent.NarrowPermissions(wildcardAllow(), subagent.NarrowPermissionsOptions{
		Restriction: restrictionPtr(subagent.RestrictionNoWrites),
	})
	if got := checkPermission("Bash", noWrites); got != permissions.PermissionAllow {
		t.Fatalf("Bash = %s", got)
	}
	if got := checkPermission("Write", noWrites); got != permissions.PermissionExclude {
		t.Fatalf("Write = %s", got)
	}
	readOnly := subagent.NarrowPermissions(wildcardAllow(), subagent.NarrowPermissionsOptions{
		Restriction: restrictionPtr(subagent.RestrictionReadonly),
	})
	if got := checkPermission("Bash", readOnly); got != permissions.PermissionExclude {
		t.Fatalf("Bash = %s", got)
	}
}

func TestRunContextNarrowPermissionsDowngradesAskToExclude(t *testing.T) {
	result := subagent.NarrowPermissions(
		permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{{Tool: "Read", Permission: permissions.PermissionAsk}}},
		subagent.NarrowPermissionsOptions{},
	)
	want := []permissions.ToolPermissionPolicy{{Tool: "Read", Permission: permissions.PermissionExclude}}
	if !reflect.DeepEqual(result.Policies, want) {
		t.Fatalf("policies = %#v", result.Policies)
	}
}

func TestRunContextNarrowPermissionsDoesNotWidenParentExclusion(t *testing.T) {
	result := subagent.NarrowPermissions(
		permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{{Tool: "Bash", Permission: permissions.PermissionExclude}}},
		subagent.NarrowPermissionsOptions{},
	)
	want := []permissions.ToolPermissionPolicy{{Tool: "Bash", Permission: permissions.PermissionExclude}}
	if !reflect.DeepEqual(result.Policies, want) {
		t.Fatalf("policies = %#v", result.Policies)
	}
}

func TestRunContextNarrowPermissionsExcludesMutatingToolsInReadonly(t *testing.T) {
	result := subagent.NarrowPermissions(
		permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
			{Tool: "Read", Permission: permissions.PermissionAllow},
			{Tool: "Write", Permission: permissions.PermissionAllow},
			{Tool: "Bash", Permission: permissions.PermissionAllow},
		}},
		subagent.NarrowPermissionsOptions{Restriction: restrictionPtr(subagent.RestrictionReadonly)},
	)
	for _, want := range []permissions.ToolPermissionPolicy{
		{Tool: "Write", Permission: permissions.PermissionExclude},
		{Tool: "Bash", Permission: permissions.PermissionExclude},
		{Tool: "Read", Permission: permissions.PermissionAllow},
	} {
		if !hasPolicy(result.Policies, want) {
			t.Fatalf("policies missing %#v: %#v", want, result.Policies)
		}
	}
}

func TestRunContextNarrowPermissionsExpandsWildcardInReadonly(t *testing.T) {
	result := subagent.NarrowPermissions(wildcardAllow(), subagent.NarrowPermissionsOptions{
		Restriction: restrictionPtr(subagent.RestrictionReadonly),
	})
	for _, tool := range []string{"Write", "Edit", "Bash"} {
		if got := checkPermission(tool, result); got != permissions.PermissionExclude {
			t.Fatalf("%s = %s", tool, got)
		}
	}
	if got := checkPermission("Read", result); got == permissions.PermissionExclude {
		t.Fatalf("Read = %s", got)
	}
}

func TestRunContextNarrowPermissionsKeepsExcludedWildcardExcluded(t *testing.T) {
	result := subagent.NarrowPermissions(
		permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{{Tool: "*", Permission: permissions.PermissionExclude}}},
		subagent.NarrowPermissionsOptions{Restriction: restrictionPtr(subagent.RestrictionReadonly)},
	)
	for _, tool := range []string{"Write", "Read", "Bash"} {
		if got := checkPermission(tool, result); got != permissions.PermissionExclude {
			t.Fatalf("%s = %s", tool, got)
		}
	}
}

func TestRunContextNarrowPermissionsDoesNotTouchParent(t *testing.T) {
	parentPermissions := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "*", Permission: permissions.PermissionAsk},
		{Tool: "Write", Permission: permissions.PermissionAllow},
	}}
	snapshot := permissions.ToolPermissions{Policies: append([]permissions.ToolPermissionPolicy{}, parentPermissions.Policies...)}
	writeVerdict := checkPermission("Write", parentPermissions)

	child := subagent.NarrowPermissions(parentPermissions, subagent.NarrowPermissionsOptions{
		Restriction: restrictionPtr(subagent.RestrictionReadonly),
	})
	if !reflect.DeepEqual(parentPermissions, snapshot) {
		t.Fatalf("parent mutated: %#v", parentPermissions)
	}
	if got := checkPermission("Write", parentPermissions); got != writeVerdict {
		t.Fatalf("parent Write now %s", got)
	}
	if got := checkPermission("Write", child); got != permissions.PermissionExclude {
		t.Fatalf("child Write = %s", got)
	}
}

func TestRunContextCreateChildContextRecordsParentLinkAndDepth(t *testing.T) {
	p := runContextParent(permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{}})
	child := subagent.CreateChildContext(p, subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "child prompt",
	})
	if child.ParentContext != p {
		t.Fatal("parent link missing")
	}
	if child.DelegationDepth != 1 || child.SystemMessage != "child prompt" {
		t.Fatalf("child = %#v", child)
	}
}

func TestRunContextCreateChildContextInheritsModeAndAbortSignal(t *testing.T) {
	p := runContextParent(
		permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{}},
		func(ctx *subagent.AgentRunContext) {
			ctx.Mode = permissions.PermissionModePlan
			ctx.AbortSignal = context.WithValue(context.Background(), struct{}{}, "signal")
		},
	)
	child := subagent.CreateChildContext(p, subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "x",
	})
	if child.Mode != permissions.PermissionModePlan {
		t.Fatalf("mode = %s", child.Mode)
	}
	if child.AbortSignal != p.AbortSignal {
		t.Fatal("abort signal not inherited")
	}
}

func TestRunContextCreateChildContextNarrowsPermissions(t *testing.T) {
	p := runContextParent(permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "Read", Permission: permissions.PermissionAllow},
		{Tool: "Bash", Permission: permissions.PermissionAllow},
	}})
	child := subagent.CreateChildContext(p, subagent.ChildContextOverrides{
		ID:              "child-1",
		DelegationDepth: 1,
		SystemMessage:   "x",
		Restriction:     restrictionPtr(subagent.RestrictionReadonly),
	})
	if !hasPolicy(child.Permissions.Policies, permissions.ToolPermissionPolicy{Tool: "Bash", Permission: permissions.PermissionExclude}) {
		t.Fatalf("policies = %#v", child.Permissions.Policies)
	}
}

func TestRunContextCreateChildContextGivesIndependentContexts(t *testing.T) {
	p := runContextParent(permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{{Tool: "Read", Permission: permissions.PermissionAllow}}})
	a := subagent.CreateChildContext(p, subagent.ChildContextOverrides{ID: "a", DelegationDepth: 1, SystemMessage: "a"})
	b := subagent.CreateChildContext(p, subagent.ChildContextOverrides{ID: "b", DelegationDepth: 1, SystemMessage: "b"})
	if a.SystemMessage == b.SystemMessage {
		t.Fatal("system messages shared")
	}
	if a.Permissions.Policies[0].Tool == "" || len(b.Permissions.Policies) == 0 {
		t.Fatal("permissions missing")
	}
	// 修改 a 的权限切片不能影响 b。
	a.Permissions.Policies[0].Permission = permissions.PermissionExclude
	if b.Permissions.Policies[0].Permission != permissions.PermissionAllow {
		t.Fatalf("b permissions mutated: %#v", b.Permissions.Policies)
	}
}

func TestRunContextRestrictionWriteToolCoverage(t *testing.T) {
	for _, restriction := range []subagent.SubagentRestriction{subagent.RestrictionReadonly, subagent.RestrictionNoWrites} {
		result := subagent.NarrowPermissions(wildcardAllow(), subagent.NarrowPermissionsOptions{
			Restriction: restrictionPtr(restriction),
		})
		for _, tool := range []string{"Delete", "NotebookEdit", "Exit"} {
			if got := checkPermission(tool, result); got != permissions.PermissionExclude {
				t.Fatalf("%s:%s = %s", restriction, tool, got)
			}
		}
	}
}
