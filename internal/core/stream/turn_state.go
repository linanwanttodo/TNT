// 单个用户回合的全部计数：预算、工具失败、终止、待办提醒、上下文预算、
// 重复调用守卫、系统提示词轮次状态与两类恢复状态，全部只活在这个回合内。
//
// 来源：core/stream/turnState.ts
package stream

import "github.com/linanwanttodo/TNT/internal/core/loop"

// TurnState 是一个用户回合的计数与状态。
type TurnState struct {
	Budget             *loop.TurnBudget
	ToolFailures       *loop.ToolFailureTracker
	TerminalStops      *loop.TerminalStopTracker
	TodoReminder       *loop.TodoReminderTracker
	ContextBudget      *loop.ContextBudgetTracker
	Attachments        *loop.AttachmentsEngine
	RepeatCallGuard    *loop.RepeatCallGuard
	SystemPrompt       *SystemPromptRoundState
	ColdTurn           bool
	HistoryRewritten   bool
	CompactionOccurred bool
	// OverflowRecoveries 是本回合已从长度拒绝中恢复的次数。
	OverflowRecoveries int
	// ForceNextCompaction 由溢出拒绝置位，下一轮准备阶段消费。
	ForceNextCompaction bool
	// LengthRecovery 是本回合已用的长度恢复次数。
	LengthRecovery LengthRecoveryState
	// EmptyResponse 是本回合已用的空回复重试次数。
	EmptyResponse EmptyResponseRecoveryState
}

// CreateTurnState 创建新回合状态：计数器全部重置，系统提示词状态借用会话级序列。
func CreateTurnState(limits *loop.TurnBudgetLimits, promptCacheKey string, overrideSystemMessage string) *TurnState {
	return &TurnState{
		Budget:          loop.NewTurnBudget(limits),
		ToolFailures:    loop.NewToolFailureTracker(nil),
		TerminalStops:   loop.NewTerminalStopTracker(),
		TodoReminder:    &loop.TodoReminderTracker{},
		ContextBudget:   &loop.ContextBudgetTracker{},
		Attachments:     loop.NewAttachmentsEngine(),
		RepeatCallGuard: loop.NewRepeatCallGuard(nil),
		// 借用会话级序列而非新建：系统字段及其历史更新是 provider 已缓存的字节。
		SystemPrompt:        SystemPromptSeriesState(promptCacheKey, overrideSystemMessage),
		ColdTurn:            true,
		HistoryRewritten:    false,
		CompactionOccurred:  false,
		OverflowRecoveries:  0,
		ForceNextCompaction: false,
		LengthRecovery:      CreateLengthRecoveryState(),
		EmptyResponse:       CreateEmptyResponseRecoveryState(),
	}
}

// TakeForcedCompaction 读取并清除强制压缩标志，使其只作用于一轮。
func TakeForcedCompaction(state *TurnState) bool {
	forced := state.ForceNextCompaction
	state.ForceNextCompaction = false
	return forced
}

// NoteCompaction 记录某个检查点发生了压缩，同时意味着缓存前缀移动。
func NoteCompaction(state *TurnState) {
	state.CompactionOccurred = true
	state.HistoryRewritten = true
}

// NoteRequestCompleted 记录请求已发出，冷前缀阶段结束。
func NoteRequestCompleted(state *TurnState) {
	state.ColdTurn = false
	state.HistoryRewritten = false
}

// NoteOverflowRecovery 记录一次长度拒绝的恢复并报告预算是否耗尽。
func NoteOverflowRecovery(state *TurnState, maxRecoveries int) bool {
	if state.OverflowRecoveries >= maxRecoveries {
		return true
	}
	state.OverflowRecoveries++
	state.ForceNextCompaction = true
	return false
}
