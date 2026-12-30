// 团队生命周期 hook 测试：TaskCreated/TaskCompleted/TeammateIdle 组装出稳定身份字段。
//
// 来源：extensions/cli/src/hooks/fireHook.team.test.ts
package hooks

import (
	"context"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

type recordingHookPort struct {
	ready  bool
	inputs []corehooks.HookInput
	result corehooks.HookEventResult
}

func (p *recordingHookPort) IsReady() bool { return p.ready }

func (p *recordingHookPort) FireEvent(_ context.Context, input corehooks.HookInput) corehooks.HookEventResult {
	p.inputs = append(p.inputs, input)
	return p.result
}

func TestTeamLifecycleHooksEmitTaskCreationAndCompletion(t *testing.T) {
	port := &recordingHookPort{ready: true, result: corehooks.HookEventResult{}}
	corehooks.SetHooksPortProvider(func() corehooks.HookServicePort { return port })
	corehooks.SetSessionInfoProvider(func() (string, string, bool) {
		return "session-1", "/tmp/session-1.jsonl", true
	})
	t.Cleanup(func() {
		corehooks.SetHooksPortProvider(nil)
		corehooks.SetSessionInfoProvider(nil)
	})

	corehooks.FireTaskCreated(context.Background(), "task-1", "Implement endpoint", "Wire route", "implementer")
	corehooks.FireTaskCompleted(context.Background(), "task-1", "Implement endpoint", "Wire route", "implementer")

	if len(port.inputs) != 2 {
		t.Fatalf("expected 2 fireEvent calls, got %d", len(port.inputs))
	}
	created, ok := port.inputs[0].(corehooks.TaskCreatedInput)
	if !ok {
		t.Fatalf("first input type = %T", port.inputs[0])
	}
	if created.HookEventName != "TaskCreated" || created.SessionID != "session-1" ||
		created.TaskID != "task-1" || created.TaskSubject != "Implement endpoint" ||
		created.TeammateName != "implementer" {
		t.Errorf("TaskCreated input mismatch: %+v", created)
	}
	completed, ok := port.inputs[1].(corehooks.TaskCompletedInput)
	if !ok {
		t.Fatalf("second input type = %T", port.inputs[1])
	}
	if completed.HookEventName != "TaskCompleted" || completed.TaskID != "task-1" ||
		completed.TeammateName != "implementer" {
		t.Errorf("TaskCompleted input mismatch: %+v", completed)
	}
}

func TestTeamLifecycleHooksEmitTeammateIdleWithFinalAnswer(t *testing.T) {
	port := &recordingHookPort{ready: true, result: corehooks.HookEventResult{}}
	corehooks.SetHooksPortProvider(func() corehooks.HookServicePort { return port })
	corehooks.SetSessionInfoProvider(func() (string, string, bool) {
		return "session-1", "/tmp/session-1.jsonl", true
	})
	t.Cleanup(func() {
		corehooks.SetHooksPortProvider(nil)
		corehooks.SetSessionInfoProvider(nil)
	})

	corehooks.FireTeammateIdle(context.Background(), "tester", "All checks pass.")

	if len(port.inputs) != 1 {
		t.Fatalf("expected 1 fireEvent call, got %d", len(port.inputs))
	}
	idle, ok := port.inputs[0].(corehooks.TeammateIdleInput)
	if !ok {
		t.Fatalf("input type = %T", port.inputs[0])
	}
	if idle.HookEventName != "TeammateIdle" || idle.TeammateName != "tester" ||
		idle.LastAssistantMessage != "All checks pass." {
		t.Errorf("TeammateIdle input mismatch: %+v", idle)
	}
}
