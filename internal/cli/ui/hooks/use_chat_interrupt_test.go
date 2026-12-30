// 中断状态机测试：abort 轮次/压缩、二次 Esc force、仅运行无控制器时记意图、
// 空闲无动作；以及中止轮次收尾计划（回滚/保留部分输出/隐藏提醒）。
//
// 来源：extensions/cli/src/ui/hooks/useChat.interrupt.test.ts
package hooks

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type interruptEffectRecorder struct {
	clearQueue int
	reject     int
	record     int
}

func (r *interruptEffectRecorder) effects() InterruptEffects {
	return InterruptEffects{
		ClearQueue:              func() { r.clearQueue++ },
		RejectPendingPermission: func() { r.reject++ },
		RecordPendingIntent:     func() { r.record++ },
	}
}

func historyItem(role, content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: role, Content: content},
		ContextItems: []core.ContextItemWithID{},
	}
}

func TestApplyInterruptAbortsTurnController(t *testing.T) {
	turnController, _ := NewInterruptController()
	recorder := &interruptEffectRecorder{}

	outcome := ApplyInterrupt(InterruptInput{
		TurnController: turnController,
		TurnRunning:    true,
	}, recorder.effects())

	if outcome != InterruptOutcomeTurn {
		t.Fatalf("expected turn, got %s", outcome)
	}
	if !turnController.Aborted() {
		t.Fatalf("expected turn controller aborted")
	}
	if recorder.clearQueue != 1 {
		t.Fatalf("expected clearQueue once, got %d", recorder.clearQueue)
	}
	if recorder.reject != 0 {
		t.Fatalf("expected no reject, got %d", recorder.reject)
	}
}

func TestApplyInterruptSecondEscForces(t *testing.T) {
	turnController, _ := NewInterruptController()
	recorder := &interruptEffectRecorder{}
	input := InterruptInput{TurnController: turnController, TurnRunning: true}

	if got := ApplyInterrupt(input, recorder.effects()); got != InterruptOutcomeTurn {
		t.Fatalf("expected turn, got %s", got)
	}
	if got := ApplyInterrupt(input, recorder.effects()); got != InterruptOutcomeForce {
		t.Fatalf("expected force, got %s", got)
	}
	if recorder.reject != 1 {
		t.Fatalf("expected reject once, got %d", recorder.reject)
	}
	if recorder.clearQueue != 2 {
		t.Fatalf("expected clearQueue twice, got %d", recorder.clearQueue)
	}
}

func TestApplyInterruptCompactionOutranksTurn(t *testing.T) {
	compactionController, _ := NewInterruptController()
	turnController, _ := NewInterruptController()
	recorder := &interruptEffectRecorder{}
	input := InterruptInput{
		CompactionController: compactionController,
		TurnController:       turnController,
		TurnRunning:          true,
		CompactionRunning:    true,
	}

	if got := ApplyInterrupt(input, recorder.effects()); got != InterruptOutcomeCompaction {
		t.Fatalf("expected compaction, got %s", got)
	}
	if !compactionController.Aborted() || !turnController.Aborted() {
		t.Fatalf("expected both controllers aborted")
	}
	if got := ApplyInterrupt(input, recorder.effects()); got != InterruptOutcomeForce {
		t.Fatalf("expected force, got %s", got)
	}
}

func TestApplyInterruptRecordsPendingIntent(t *testing.T) {
	recorder := &interruptEffectRecorder{}
	outcome := ApplyInterrupt(InterruptInput{TurnRunning: true}, recorder.effects())
	if outcome != InterruptOutcomePending {
		t.Fatalf("expected pending, got %s", outcome)
	}
	if recorder.record != 1 {
		t.Fatalf("expected record once, got %d", recorder.record)
	}
}

func TestApplyInterruptIdleDoesNothing(t *testing.T) {
	recorder := &interruptEffectRecorder{}
	outcome := ApplyInterrupt(InterruptInput{}, recorder.effects())
	if outcome != InterruptOutcomeNone {
		t.Fatalf("expected none, got %s", outcome)
	}
	if recorder.clearQueue != 0 {
		t.Fatalf("expected no clearQueue, got %d", recorder.clearQueue)
	}
}

func TestPlanInterruptedSettleRollsBackEmptyTurn(t *testing.T) {
	history := []core.ChatHistoryItem{
		historyItem("system", "sys"),
		historyItem("user", "hello"),
	}
	plan := PlanInterruptedSettle(history, Accumulated{}, strPtr("hello"))
	if plan.KeepPartial || plan.RollbackText == nil || *plan.RollbackText != "hello" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	rolled := ApplyRollback(history)
	expected := []core.ChatHistoryItem{historyItem("system", "sys")}
	if !reflect.DeepEqual(rolled, expected) {
		t.Fatalf("unexpected rollback: %+v", rolled)
	}
}

func TestPlanInterruptedSettleRollsBackEmptyAssistantPlaceholder(t *testing.T) {
	history := []core.ChatHistoryItem{
		historyItem("user", "hello"),
		historyItem("assistant", ""),
	}
	plan := PlanInterruptedSettle(history, Accumulated{}, nil)
	if plan.RollbackText == nil || *plan.RollbackText != "hello" {
		t.Fatalf("unexpected rollback text: %+v", plan)
	}
	if rolled := ApplyRollback(history); len(rolled) != 0 {
		t.Fatalf("expected empty rollback, got %+v", rolled)
	}
}

func TestPlanInterruptedSettleRollsBackHiddenReminder(t *testing.T) {
	reminder := historyItem("user", "[time reminder]")
	reminder.Hidden = true
	history := []core.ChatHistoryItem{
		historyItem("system", "sys"),
		historyItem("user", "hello"),
		reminder,
	}
	plan := PlanInterruptedSettle(history, Accumulated{}, strPtr("hello"))
	if plan.KeepPartial || plan.RollbackText == nil || *plan.RollbackText != "hello" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	rolled := ApplyRollback(history)
	expected := []core.ChatHistoryItem{historyItem("system", "sys")}
	if !reflect.DeepEqual(rolled, expected) {
		t.Fatalf("unexpected rollback: %+v", rolled)
	}
}

func TestPlanInterruptedSettleRollsBackPlaceholderPastHiddenReminder(t *testing.T) {
	reminder := historyItem("user", "[time reminder]")
	reminder.Hidden = true
	history := []core.ChatHistoryItem{
		historyItem("system", "sys"),
		historyItem("user", "hello"),
		reminder,
		historyItem("assistant", ""),
	}
	plan := PlanInterruptedSettle(history, Accumulated{}, strPtr("hello"))
	if plan.RollbackText == nil || *plan.RollbackText != "hello" {
		t.Fatalf("unexpected rollback text: %+v", plan)
	}
	rolled := ApplyRollback(history)
	expected := []core.ChatHistoryItem{historyItem("system", "sys")}
	if !reflect.DeepEqual(rolled, expected) {
		t.Fatalf("unexpected rollback: %+v", rolled)
	}
}

func TestPlanInterruptedSettleKeepsPartialAnswer(t *testing.T) {
	history := []core.ChatHistoryItem{
		historyItem("user", "hello"),
		historyItem("assistant", "partial"),
	}
	plan := PlanInterruptedSettle(history, Accumulated{Text: "partial"}, strPtr("hello"))
	if !plan.KeepPartial || plan.RollbackText != nil {
		t.Fatalf("unexpected plan: %+v", plan)
	}
}

func TestPlanInterruptedSettleKeepsToolOnlyTurn(t *testing.T) {
	assistant := historyItem("assistant", "")
	assistant.ToolCallStates = []core.ToolCallState{{ToolCallID: "t1"}}
	history := []core.ChatHistoryItem{historyItem("user", "hello"), assistant}
	plan := PlanInterruptedSettle(history, Accumulated{}, strPtr("hello"))
	if !plan.KeepPartial {
		t.Fatalf("expected keepPartial, got %+v", plan)
	}
}

func strPtr(value string) *string { return &value }
