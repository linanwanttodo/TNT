// Hook 输出协议守卫测试：回答别的事件的字段不被套用；PermissionRequest 决策形状不合法时跳过而非解引用。
//
// 来源：extensions/cli/src/hooks/hookProtocolGuard.test.ts
package hooks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func protocolGuardEvent(t *testing.T, workDir, eventName string, toolName string) corehooks.HookInput {
	t.Helper()
	base := corehooks.HookInputBase{
		SessionID:      "sess-1",
		TranscriptPath: filepath.Join(workDir, "transcript.jsonl"),
		Cwd:            workDir,
	}
	switch eventName {
	case "PreToolUse":
		return corehooks.PreToolUseInput{
			HookInputBase: base,
			HookEventName: "PreToolUse",
			ToolName:      toolName,
			ToolInput:     map[string]any{"command": "ls"},
			ToolUseID:     "tool-1",
		}
	case "PermissionRequest":
		return corehooks.PermissionRequestInput{
			HookInputBase: base,
			HookEventName: "PermissionRequest",
			ToolName:      toolName,
			ToolInput:     map[string]any{"command": "ls"},
		}
	default:
		t.Fatalf("unsupported event %s", eventName)
		return nil
	}
}

func protocolGuardConfig(t *testing.T, eventName string, commands ...string) corehooks.HooksConfig {
	t.Helper()
	handlers := make([]corehooks.HookHandler, 0, len(commands))
	for _, command := range commands {
		handlers = append(handlers, corehooks.HookHandler{Type: "command", Command: command})
	}
	return corehooks.HooksConfig{
		eventName: {{Matcher: "*", Hooks: handlers}},
	}
}

func captureSessionLog(t *testing.T) func() string {
	t.Helper()
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	util.SetSessionLogLevel("warn")
	t.Cleanup(func() { util.SetSessionLogLevel("info") })
	return func() string {
		raw, _ := os.ReadFile(filepath.Join(globalDir, "logs", "tnt.log"))
		return string(raw)
	}
}

// Hook 输出协议取决于 hook 的 stdout 恰好能解析成什么，所以聚合阶段必须自我保护：
// 指向别的事件的输出不会被当成当前事件的字段；形状不合法的 PermissionRequest 决策会被跳过。

func TestHookProtocolGuardIgnoresOtherEventFieldsButKeepsContext(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)
	logs := captureSessionLog(t)

	result := corehooks.RunHooks(
		protocolGuardConfig(t, "PreToolUse",
			fixtures.echo(`{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"still applies"}}`),
			fixtures.echo(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"legit","updatedInput":{"command":"rewritten"}}}`),
		),
		protocolGuardEvent(t, workDir, "PreToolUse", "Bash"),
		workDir, nil, context.Background(),
	)

	if !strings.Contains(result.AdditionalContext, "still applies") {
		t.Errorf("additionalContext = %q, want still applies", result.AdditionalContext)
	}
	if result.PermissionDecision != "deny" {
		t.Errorf("permissionDecision = %q, want deny", result.PermissionDecision)
	}
	if result.UpdatedInput["command"] != "rewritten" {
		t.Errorf("updatedInput = %#v", result.UpdatedInput)
	}
	log := logs()
	if !strings.Contains(log, "UserPromptSubmit") {
		t.Errorf("expected warning naming UserPromptSubmit, got %q", log)
	}
	if !strings.Contains(log, `"hook":"command:`) {
		t.Errorf("expected warning to carry hook source, got %q", log)
	}
}

func TestHookProtocolGuardDoesNotApplyPreToolUseFieldsToPermissionRequest(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)
	_ = captureSessionLog(t)

	result := corehooks.RunHooks(
		protocolGuardConfig(t, "PermissionRequest",
			fixtures.echo(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","updatedInput":{"tool_input":"nope"}}}`),
		),
		protocolGuardEvent(t, workDir, "PermissionRequest", "Bash"),
		workDir, nil, context.Background(),
	)

	if result.PermissionRequestDecision != nil {
		t.Errorf("permissionRequestDecision = %+v, want nil", result.PermissionRequestDecision)
	}
	if result.Blocked {
		t.Error("expected not blocked")
	}
	if result.UpdatedInput != nil {
		t.Errorf("updatedInput = %#v, want nil", result.UpdatedInput)
	}
}

func TestHookProtocolGuardSkipsUnusablePermissionRequestDecision(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)
	logs := captureSessionLog(t)

	result := corehooks.RunHooks(
		protocolGuardConfig(t, "PermissionRequest",
			fixtures.echo(`{"hookSpecificOutput":{"hookEventName":"PermissionRequest"}}`),
			fixtures.echo(`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":"allow"}}`),
		),
		protocolGuardEvent(t, workDir, "PermissionRequest", "Bash"),
		workDir, nil, context.Background(),
	)

	if result.PermissionRequestDecision != nil {
		t.Errorf("permissionRequestDecision = %+v, want nil", result.PermissionRequestDecision)
	}
	if result.Blocked {
		t.Error("expected not blocked")
	}
	if !strings.Contains(logs(), "no usable decision") {
		t.Errorf("expected no usable decision warning, got %q", logs())
	}
}

func TestHookProtocolGuardHonorsWellFormedPermissionRequestDecision(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)
	_ = captureSessionLog(t)

	result := corehooks.RunHooks(
		protocolGuardConfig(t, "PermissionRequest",
			fixtures.echo(`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"not on my machine"}}}`),
		),
		protocolGuardEvent(t, workDir, "PermissionRequest", "Bash"),
		workDir, nil, context.Background(),
	)

	if result.PermissionRequestDecision == nil {
		t.Fatal("expected a permission request decision")
	}
	if result.PermissionRequestDecision.Behavior != "deny" || result.PermissionRequestDecision.Message != "not on my machine" {
		t.Errorf("decision = %+v", result.PermissionRequestDecision)
	}
	if !result.Blocked || result.BlockReason != "not on my machine" {
		t.Errorf("blocked=%v reason=%q", result.Blocked, result.BlockReason)
	}
}
