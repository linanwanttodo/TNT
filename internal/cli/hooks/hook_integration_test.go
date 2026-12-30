// fire* 集成点测试：每个便捷函数拼出正确的 hook 输入并经由 hook 服务端口触发。
//
// 来源：extensions/cli/src/hooks/hookIntegration.test.ts
package hooks

import (
	"context"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

type capturePort struct {
	inputs []corehooks.HookInput
	result corehooks.HookEventResult
}

func (p *capturePort) IsReady() bool { return true }

func (p *capturePort) FireEvent(_ context.Context, input corehooks.HookInput) corehooks.HookEventResult {
	p.inputs = append(p.inputs, input)
	return p.result
}

func setupCapturePort(t *testing.T) *capturePort {
	t.Helper()
	port := &capturePort{result: corehooks.HookEventResult{}}
	corehooks.SetHooksPortProvider(func() corehooks.HookServicePort { return port })
	corehooks.SetSessionInfoProvider(func() (string, string, bool) {
		return "sess-1", "/sessions/sess-1.json", true
	})
	corehooks.SetCurrentPermissionModeProvider(func() string { return "default" })
	t.Cleanup(func() {
		corehooks.SetHooksPortProvider(nil)
		corehooks.SetSessionInfoProvider(nil)
		corehooks.SetCurrentPermissionModeProvider(nil)
	})
	return port
}

func TestFirePreToolUseWithToolNameAndInput(t *testing.T) {
	port := setupCapturePort(t)
	corehooks.FirePreToolUse(context.Background(), "Bash", map[string]any{"command": "ls"}, "tool-1")

	if len(port.inputs) != 1 {
		t.Fatalf("expected 1 call, got %d", len(port.inputs))
	}
	input, ok := port.inputs[0].(corehooks.PreToolUseInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[0])
	}
	if input.HookEventName != "PreToolUse" || input.ToolName != "Bash" || input.ToolUseID != "tool-1" {
		t.Errorf("PreToolUse input mismatch: %+v", input)
	}
	args, _ := input.ToolInput.(map[string]any)
	if args["command"] != "ls" {
		t.Errorf("tool_input = %#v", input.ToolInput)
	}
	if input.SessionID != "sess-1" || input.TranscriptPath != "/sessions/sess-1.json" {
		t.Errorf("common fields mismatch: %+v", input.HookInputBase)
	}
	validModes := map[string]bool{
		"default": true, "acceptEdits": true, "plan": true,
		"auto": true, "bypassPermissions": true, "dontAsk": true,
	}
	if input.PermissionMode != "default" || !validModes[input.PermissionMode] {
		t.Errorf("permission_mode = %q", input.PermissionMode)
	}
}

func TestFirePostToolUseWithToolResponse(t *testing.T) {
	port := setupCapturePort(t)
	corehooks.FirePostToolUse(context.Background(), "Read", map[string]any{"path": "a"}, "contents", "tool-2")

	input, ok := port.inputs[0].(corehooks.PostToolUseInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[0])
	}
	if input.HookEventName != "PostToolUse" || input.ToolResponse != "contents" {
		t.Errorf("PostToolUse input mismatch: %+v", input)
	}
}

func TestFirePostToolUseFailureWithError(t *testing.T) {
	port := setupCapturePort(t)
	interrupt := true
	corehooks.FirePostToolUseFailure(context.Background(), "Bash", map[string]any{}, "tool-3", "boom", &corehooks.PostToolUseFailureOptions{IsInterrupt: &interrupt})

	input, ok := port.inputs[0].(corehooks.PostToolUseFailureInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[0])
	}
	if input.HookEventName != "PostToolUseFailure" || input.Error != "boom" {
		t.Errorf("PostToolUseFailure input mismatch: %+v", input)
	}
	if input.IsInterrupt == nil || !*input.IsInterrupt {
		t.Errorf("is_interrupt = %v", input.IsInterrupt)
	}
}

func TestFirePermissionRequestBeforeAskingUser(t *testing.T) {
	port := setupCapturePort(t)
	corehooks.FirePermissionRequest(context.Background(), "Edit", map[string]any{"path": "a.ts"})

	input, ok := port.inputs[0].(corehooks.PermissionRequestInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[0])
	}
	if input.HookEventName != "PermissionRequest" || input.ToolName != "Edit" {
		t.Errorf("PermissionRequest input mismatch: %+v", input)
	}
}

func TestFireUserPromptSubmitWithPrompt(t *testing.T) {
	port := setupCapturePort(t)
	corehooks.FireUserPromptSubmit(context.Background(), "ship it")

	input, ok := port.inputs[0].(corehooks.UserPromptSubmitInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[0])
	}
	if input.HookEventName != "UserPromptSubmit" || input.Prompt != "ship it" {
		t.Errorf("UserPromptSubmit input mismatch: %+v", input)
	}
}

func TestFireSessionStartAndEndWithSourceAndReason(t *testing.T) {
	port := setupCapturePort(t)
	corehooks.FireSessionStart(context.Background(), corehooks.SessionStartSourceResume, "deepseek-chat")
	corehooks.FireSessionEnd(context.Background(), corehooks.SessionEndReasonClear)

	start, ok := port.inputs[0].(corehooks.SessionStartInput)
	if !ok {
		t.Fatalf("first input type = %T", port.inputs[0])
	}
	if start.HookEventName != "SessionStart" || start.Source != "resume" || start.Model != "deepseek-chat" {
		t.Errorf("SessionStart input mismatch: %+v", start)
	}
	end, ok := port.inputs[1].(corehooks.SessionEndInput)
	if !ok {
		t.Fatalf("second input type = %T", port.inputs[1])
	}
	if end.HookEventName != "SessionEnd" || end.Reason != "clear" {
		t.Errorf("SessionEnd input mismatch: %+v", end)
	}
}

func TestFireStopWithLastAssistantMessage(t *testing.T) {
	port := setupCapturePort(t)
	corehooks.FireStop(context.Background(), "all done")

	input, ok := port.inputs[0].(corehooks.StopInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[0])
	}
	if input.HookEventName != "Stop" || input.StopHookActive ||
		input.LastAssistantMessage != "all done" {
		t.Errorf("Stop input mismatch: %+v", input)
	}
}

func TestFireSubagentStartAndStopWithAgentIdentity(t *testing.T) {
	port := setupCapturePort(t)
	corehooks.FireSubagentStart(context.Background(), "agent-1", "explore")
	corehooks.FireSubagentStop(context.Background(), "agent-1", "explore", "found it")

	start, ok := port.inputs[0].(corehooks.SubagentStartInput)
	if !ok {
		t.Fatalf("first input type = %T", port.inputs[0])
	}
	if start.HookEventName != "SubagentStart" || start.AgentID != "agent-1" || start.AgentType != "explore" {
		t.Errorf("SubagentStart input mismatch: %+v", start)
	}
	stop, ok := port.inputs[1].(corehooks.SubagentStopInput)
	if !ok {
		t.Fatalf("second input type = %T", port.inputs[1])
	}
	if stop.HookEventName != "SubagentStop" || stop.AgentID != "agent-1" || stop.StopHookActive ||
		stop.LastAssistantMessage != "found it" {
		t.Errorf("SubagentStop input mismatch: %+v", stop)
	}
}

func TestFirePreCompactWithTrigger(t *testing.T) {
	port := setupCapturePort(t)
	corehooks.FirePreCompact(context.Background(), "auto", nil)

	input, ok := port.inputs[0].(corehooks.PreCompactInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[0])
	}
	if input.HookEventName != "PreCompact" || input.Trigger != "auto" || input.CustomInstructions != nil {
		t.Errorf("PreCompact input mismatch: %+v", input)
	}
}

func TestFireNotificationWithTypeAndTitle(t *testing.T) {
	port := setupCapturePort(t)
	corehooks.FireNotification(context.Background(), "TNT needs your permission to use Bash", "permission_prompt", "Bash")

	input, ok := port.inputs[0].(corehooks.NotificationInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[0])
	}
	if input.HookEventName != "Notification" ||
		input.Message != "TNT needs your permission to use Bash" ||
		input.NotificationType != "permission_prompt" || input.Title != "Bash" {
		t.Errorf("Notification input mismatch: %+v", input)
	}
}

func TestFireConfigChangeWithSource(t *testing.T) {
	port := setupCapturePort(t)
	corehooks.FireConfigChange(context.Background(), "reload", "/tmp/config.yaml")

	input, ok := port.inputs[0].(corehooks.ConfigChangeInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[0])
	}
	if input.HookEventName != "ConfigChange" || input.Source != "reload" || input.FilePath != "/tmp/config.yaml" {
		t.Errorf("ConfigChange input mismatch: %+v", input)
	}
}

func TestFireHookPropagatesHookServiceFailure(t *testing.T) {
	// Go 的 hook 端口没有 error 返回值：HookService 内部失败会记录日志并返回 no-op 结果，
	// 只有端口自身的 panic 会向上传播（对应 TS 的 rejects.toThrow）。
	corehooks.SetHooksPortProvider(func() corehooks.HookServicePort { return panickingPort{} })
	corehooks.SetSessionInfoProvider(func() (string, string, bool) { return "sess-1", "", true })
	t.Cleanup(func() {
		corehooks.SetHooksPortProvider(nil)
		corehooks.SetSessionInfoProvider(nil)
	})
	defer func() {
		if recovered := recover(); recovered == nil || recovered != "hook crashed" {
			t.Fatalf("expected panic hook crashed, got %v", recovered)
		}
	}()
	corehooks.FirePreToolUse(context.Background(), "Bash", map[string]any{}, "t")
}

type panickingPort struct{}

func (panickingPort) IsReady() bool { return true }

func (panickingPort) FireEvent(context.Context, corehooks.HookInput) corehooks.HookEventResult {
	panic("hook crashed")
}
