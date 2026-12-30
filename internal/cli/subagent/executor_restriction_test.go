// 文件用途：内置 agent 限制测试（1:1 翻译自 executor.restriction.test.ts）：
// verification 内置角色自带 no-writes 与受限工具，限制落在子上下文权限与
// 系统提示词上；配置 agent 保持会话权限不受额外限制。
//
// 来源：extensions/cli/src/subagent/executor.restriction.test.ts
package subagent

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

type exRunResult struct {
	permissions   permissions.ToolPermissions
	systemMessage string
}

func exRunAs(t *testing.T, agentName string) exRunResult {
	t.Helper()
	installExecEventsHarness(t)
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	var captured *subagent.AgentTurnRequest
	subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
		copied := request
		captured = &copied
		request.ChatHistory.AddAssistantMessage("checked\nVERDICT: PASS", nil, nil, "")
		return nil
	}
	var agent *subagent.ModelServiceState
	if agentName == subagent.VERIFICATION_AGENT.Name {
		agent = exTestStateWithBuiltIns(&subagent.SubAgentModel{
			Name:        agentName,
			ChatOptions: &subagent.ChatOptions{BaseSystemMessage: "do the work"},
		})
	} else {
		agent = &subagent.ModelServiceState{
			Model: &subagent.SubAgentModel{
				Name:        agentName,
				ChatOptions: &subagent.ChatOptions{BaseSystemMessage: "do the work"},
			},
		}
	}
	subagent.ExecuteSubAgent(exTestEngineContext(), subagent.SubAgentExecutionOptions{
		Agent:           agent,
		Prompt:          "verify the parser change",
		ParentSessionID: "parent",
		ParentContext:   exTestParentContext(),
		AbortContext:    context.Background(),
	})
	if captured == nil {
		t.Fatal("the delegated run never reached the engine")
	}
	return exRunResult{
		permissions:   captured.Overrides.Permissions,
		systemMessage: captured.Overrides.SystemMessage,
	}
}

func exTestPermission(tool string, perms permissions.ToolPermissions) permissions.PermissionPolicy {
	return permissions.CheckToolPermissionCLI(permissions.ToolCallRequest{Name: tool, Arguments: map[string]any{}}, perms).Permission
}

func TestBuiltInAgentRestrictionKeepsShellDropsWritesForVerifier(t *testing.T) {
	overrides := exRunAs(t, subagent.VERIFICATION_AGENT.Name)
	if got := exTestPermission("Bash", overrides.permissions); got != permissions.PermissionAllow {
		t.Fatalf("Bash = %s", got)
	}
	if got := exTestPermission("Write", overrides.permissions); got != permissions.PermissionExclude {
		t.Fatalf("Write = %s", got)
	}
	if got := exTestPermission("Edit", overrides.permissions); got != permissions.PermissionExclude {
		t.Fatalf("Edit = %s", got)
	}
	if !strings.Contains(overrides.systemMessage, "base prompt") || !strings.Contains(overrides.systemMessage, "cannot create or modify files") {
		t.Fatalf("systemMessage = %s", overrides.systemMessage)
	}
}

func TestBuiltInAgentRestrictionLeavesConfiguredAgentUnrestricted(t *testing.T) {
	overrides := exRunAs(t, "code-explorer")
	if got := exTestPermission("Write", overrides.permissions); got != permissions.PermissionAllow {
		t.Fatalf("Write = %s", got)
	}
	if strings.Contains(overrides.systemMessage, "restricted tool set") {
		t.Fatalf("systemMessage = %s", overrides.systemMessage)
	}
}

func TestBuiltInAgentRestrictionDeniesAskQuestionAndExitForVerifier(t *testing.T) {
	overrides := exRunAs(t, subagent.VERIFICATION_AGENT.Name)
	for _, tool := range []string{"AskQuestion", "Exit"} {
		if got := exTestPermission(tool, overrides.permissions); got != permissions.PermissionExclude {
			t.Fatalf("%s = %s", tool, got)
		}
	}
	if got := exTestPermission("Read", overrides.permissions); got != permissions.PermissionAllow {
		t.Fatalf("Read = %s", got)
	}
	if !strings.Contains(overrides.systemMessage, "These tools are not available to you: AskQuestion, Exit.") {
		t.Fatalf("systemMessage = %s", overrides.systemMessage)
	}
}

func TestBuiltInAgentRestrictionDeniesNothingExtraForConfiguredAgent(t *testing.T) {
	overrides := exRunAs(t, "code-explorer")
	if got := exTestPermission("AskQuestion", overrides.permissions); got != permissions.PermissionAllow {
		t.Fatalf("AskQuestion = %s", got)
	}
	if strings.Contains(overrides.systemMessage, "not available to you") {
		t.Fatalf("systemMessage = %s", overrides.systemMessage)
	}
}
