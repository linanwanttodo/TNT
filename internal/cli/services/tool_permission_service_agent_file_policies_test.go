// agent 文件非空 tools 名单时：列出的工具允许、其余内置（含运行时注册的委派工具）排除，
// 兜底通配放最后，保证排除规则先命中。
// 来源：extensions/cli/src/services/ToolPermissionService.agentFilePolicies.test.ts
package services

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

func policiesFromDeclared(declared []string) []permissions.ToolPermissionPolicy {
	service := coreservices.NewToolPermissionService()
	tools := make([]markdown.AgentToolReference, len(declared))
	for index, name := range declared {
		tools[index] = markdown.AgentToolReference{ToolName: name}
	}
	return service.GenerateAgentFilePolicies(&coreservices.AgentFileServiceState{
		ParsedTools: &markdown.ParsedAgentTools{
			Tools:      tools,
			MCPServers: []string{},
			AllBuiltIn: false,
		},
	}, nil)
}

func TestAgentFileToolPolicies(t *testing.T) {
	t.Run("allows the named tool", func(t *testing.T) {
		policies := policiesFromDeclared([]string{"Read"})
		if !hasPolicy(policies, "Read", permissions.PermissionAllow) {
			t.Fatalf("expected Read allow")
		}
	})

	t.Run("excludes the built-ins it did not name", func(t *testing.T) {
		policies := policiesFromDeclared([]string{"Read"})
		if !hasPolicy(policies, "Write", permissions.PermissionExclude) {
			t.Fatalf("expected Write exclude")
		}
		if !hasPolicy(policies, "Bash", permissions.PermissionExclude) {
			t.Fatalf("expected Bash exclude")
		}
	})

	t.Run("excludes the delegation tools too, which are only built at runtime", func(t *testing.T) {
		policies := policiesFromDeclared([]string{"Read"})
		if !hasPolicy(policies, "Subagent", permissions.PermissionExclude) {
			t.Fatalf("expected Subagent exclude")
		}
		if !hasPolicy(policies, "ListSubagents", permissions.PermissionExclude) {
			t.Fatalf("expected ListSubagents exclude")
		}
	})

	t.Run("keeps the catch-all last so the exclusions win", func(t *testing.T) {
		policies := policiesFromDeclared([]string{"Read"})
		wildcardIndex := -1
		exclusionIndex := -1
		for index, policy := range policies {
			if policy.Tool == "*" && wildcardIndex == -1 {
				wildcardIndex = index
			}
			if policy.Tool == "Write" && exclusionIndex == -1 {
				exclusionIndex = index
			}
		}
		if wildcardIndex != len(policies)-1 {
			t.Fatalf("wildcard must be last, got %d of %d", wildcardIndex, len(policies))
		}
		if exclusionIndex >= wildcardIndex {
			t.Fatalf("Write exclusion must precede wildcard: %d >= %d", exclusionIndex, wildcardIndex)
		}
	})
}
