// SessionStart 上下文投递测试：hook 写的备注按会话暂存，首个提示取走一次；transcript 路径指向会话文件。
//
// 来源：extensions/cli/src/hooks/sessionStartContext.test.ts
package hooks

import (
	"context"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

type stagedHookPort struct {
	inputs     []corehooks.HookInput
	nextResult corehooks.HookEventResult
}

func (p *stagedHookPort) IsReady() bool { return true }

func (p *stagedHookPort) FireEvent(_ context.Context, input corehooks.HookInput) corehooks.HookEventResult {
	p.inputs = append(p.inputs, input)
	result := corehooks.HookEventResult{Blocked: false, Results: []corehooks.HookExecutionResult{}}
	result.AdditionalContext = p.nextResult.AdditionalContext
	return result
}

func setupSessionStartPort(t *testing.T) *stagedHookPort {
	t.Helper()
	port := &stagedHookPort{}
	corehooks.SetHooksPortProvider(func() corehooks.HookServicePort { return port })
	corehooks.SetSessionInfoProvider(func() (string, string, bool) {
		return "sess-1", "/sessions/sess-1.json", true
	})
	corehooks.SetCurrentEngineSessionIDProvider(func() string { return "sess-1" })
	t.Cleanup(func() {
		corehooks.SetHooksPortProvider(nil)
		corehooks.SetSessionInfoProvider(nil)
		corehooks.SetCurrentEngineSessionIDProvider(nil)
	})
	// 清空上一个用例可能留下的备注。
	_ = corehooks.TakeSessionStartContext("sess-1")
	_ = corehooks.TakeSessionStartContext("")
	return port
}

func TestSessionStartContextHoldsTheNoteForTheSession(t *testing.T) {
	port := setupSessionStartPort(t)
	port.nextResult.AdditionalContext = "build with make"

	corehooks.FireSessionStart(context.Background(), corehooks.SessionStartSourceStartup, "test-model")

	if got := corehooks.TakeSessionStartContext(); got != "build with make" {
		t.Fatalf("TakeSessionStartContext = %q, want build with make", got)
	}
}

func TestSessionStartContextGivesTheNoteToTheFirstPromptOnly(t *testing.T) {
	port := setupSessionStartPort(t)
	port.nextResult.AdditionalContext = "note for the session"
	corehooks.FireSessionStart(context.Background(), corehooks.SessionStartSourceStartup, "")

	if got := corehooks.TakeSessionStartContext(); got != "note for the session" {
		t.Fatalf("first take = %q", got)
	}
	if got := corehooks.TakeSessionStartContext(); got != "" {
		t.Fatalf("second take = %q, want empty", got)
	}
}

func TestSessionStartContextHoldsNothingWhenHookHadNoNote(t *testing.T) {
	setupSessionStartPort(t)
	corehooks.FireSessionStart(context.Background(), corehooks.SessionStartSourceResume, "")
	if got := corehooks.TakeSessionStartContext(); got != "" {
		t.Fatalf("TakeSessionStartContext = %q, want empty", got)
	}
}

func TestSessionStartContextSendsSessionFileAsTranscriptPath(t *testing.T) {
	port := setupSessionStartPort(t)
	corehooks.FireUserPromptSubmit(context.Background(), "hello")

	if len(port.inputs) == 0 {
		t.Fatal("expected a hook input to be captured")
	}
	input, ok := port.inputs[len(port.inputs)-1].(corehooks.UserPromptSubmitInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[len(port.inputs)-1])
	}
	// 审计运行的 hook 会读这个路径；空串等于告诉它没有东西可读，而会话文件是存在的。
	if input.TranscriptPath != "/sessions/sess-1.json" {
		t.Errorf("transcript_path = %q, want /sessions/sess-1.json", input.TranscriptPath)
	}
	if input.SessionID != "sess-1" {
		t.Errorf("session_id = %q, want sess-1", input.SessionID)
	}
}
