// 文件用途：子代理执行器裁决与宿主引擎上下文测试（1:1 翻译自
// executor.verdict.test.ts）：执行器在报告拼装处解析子代理末尾的裁决行，
// 没有裁决行时保持未设置；同时提供其它执行器测试共享的宿主引擎端口。
//
// 来源：extensions/cli/src/subagent/executor.verdict.test.ts
package subagent

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

type exTestSystemMessagePort struct{ text string }

func (p exTestSystemMessagePort) GetSystemMessage(mode string) (string, error) {
	return p.text, nil
}

func (p exTestSystemMessagePort) GetSystemMessageSections(mode string) ([]engine.SystemMessageSection, error) {
	return nil, nil
}

type exTestToolPermissionsPort struct {
	policies permissions.ToolPermissions
}

func (p exTestToolPermissionsPort) IsHeadless() bool { return false }
func (p exTestToolPermissionsPort) GetState() engine.ToolPermissionsState {
	return engine.ToolPermissionsState{
		Permissions: p.policies,
		CurrentMode: permissions.PermissionModeDefault,
	}
}
func (p exTestToolPermissionsPort) GetCurrentMode() permissions.PermissionMode {
	return permissions.PermissionModeDefault
}
func (p exTestToolPermissionsPort) RefreshFromEngine()                    {}
func (p exTestToolPermissionsPort) SwitchMode(permissions.PermissionMode) {}

func exTestAllowAll() permissions.ToolPermissions {
	return permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{{Tool: "*", Permission: permissions.PermissionAllow}}}
}

// exTestEngineContext 模拟 CLI services 的 systemMessage 与 toolPermissions。
func exTestEngineContext() context.Context {
	return engine.WithEngineServices(context.Background(), &engine.EngineServices{
		SystemMessage:   exTestSystemMessagePort{text: "base prompt"},
		ToolPermissions: exTestToolPermissionsPort{policies: exTestAllowAll()},
	})
}

func exTestParentContext() *subagent.AgentRunContext {
	return &subagent.AgentRunContext{
		ID:              "parent",
		DelegationDepth: 0,
		SystemMessage:   "base prompt",
		Permissions:     exTestAllowAll(),
		Mode:            permissions.PermissionModeDefault,
		AbortSignal:     context.Background(),
		Advertise: permissions.AdvertiseBasis{
			Permissions: exTestAllowAll(),
			IsHeadless:  false,
			Mode:        permissions.PermissionModeDefault,
		},
	}
}

func exTestChildWithBuiltIns(states ...*subagent.ModelServiceState) *subagent.ModelServiceState {
	if len(states) > 0 && states[0] != nil {
		return states[0]
	}
	return &subagent.ModelServiceState{}
}

func exTestStateWithBuiltIns(model *subagent.SubAgentModel) *subagent.ModelServiceState {
	state := &subagent.ModelServiceState{Model: model}
	for _, builtIn := range subagent.BUILT_IN_AGENTS {
		state.SubagentModels = append(state.SubagentModels, &subagent.ModelServiceState{
			Model: &subagent.SubAgentModel{Name: builtIn.Name},
		})
	}
	return state
}

func TestExecuteSubAgentReportsVerdictChildEndedWith(t *testing.T) {
	installExecEventsHarness(t)
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
		request.ChatHistory.AddAssistantMessage("tests fail on the boundary input\nVERDICT: FAIL", nil, nil, "")
		return nil
	}
	agent := &subagent.ModelServiceState{
		Model: &subagent.SubAgentModel{
			Name:        "verification",
			ChatOptions: &subagent.ChatOptions{BaseSystemMessage: "check the work"},
		},
	}
	result := subagent.ExecuteSubAgent(exTestEngineContext(), subagent.SubAgentExecutionOptions{
		Agent:           agent,
		Prompt:          "verify the parser change",
		ParentSessionID: "parent",
		ParentContext:   exTestParentContext(),
		AbortContext:    context.Background(),
	})
	if result == nil || !result.Success {
		t.Fatalf("result = %+v", result)
	}
	if result.Verdict == nil || *result.Verdict != subagent.VerdictFail {
		t.Fatalf("verdict = %v", result.Verdict)
	}
}

func TestExecuteSubAgentLeavesVerdictUnsetWithoutVerdictLine(t *testing.T) {
	installExecEventsHarness(t)
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
		request.ChatHistory.AddAssistantMessage("the change looks fine to me", nil, nil, "")
		return nil
	}
	agent := &subagent.ModelServiceState{
		Model: &subagent.SubAgentModel{
			Name:        "verification",
			ChatOptions: &subagent.ChatOptions{BaseSystemMessage: "check the work"},
		},
	}
	result := subagent.ExecuteSubAgent(exTestEngineContext(), subagent.SubAgentExecutionOptions{
		Agent:           agent,
		Prompt:          "verify the parser change",
		ParentSessionID: "parent",
		ParentContext:   exTestParentContext(),
		AbortContext:    context.Background(),
	})
	if result == nil {
		t.Fatal("result nil")
	}
	if result.Verdict != nil {
		t.Fatalf("verdict = %v", *result.Verdict)
	}
}
