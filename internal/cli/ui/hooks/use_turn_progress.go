// 一轮用户回合到目前为止做了什么，流式期间读取。
// provider 的数字权威、在每轮结束时到达；两轮之间可见输出是当前轮的唯一信号，
// 所以 streamingTokens 让输出计数保持移动，又不虚构从未测量的输入 token。
//
// 来源：extensions/cli/src/ui/hooks/useTurnProgress.ts
package hooks

import (
	"github.com/linanwanttodo/TNT/internal/core"
	corecache "github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/stream"
)

// TurnProgress 是一轮回合的进度读数。
type TurnProgress struct {
	// ToolCalls 是本轮开始以来的工具调用数。
	ToolCalls int
	// Steps 是已完成的 provider 轮数（每个是一个模型步骤）。
	Steps        int
	InputTokens  int
	OutputTokens int
	// CacheRate 是本轮提示词中 provider 已持有的比例（0..1）。
	CacheRate *float64
	Cost      float64
}

// TurnProgressInput 是进度输入。
type TurnProgressInput struct {
	IsWaiting bool
	// ResponseStartTime 每轮变化一次，用作边界标记。
	ResponseStartTime *int64
	ChatHistory       []core.ChatHistoryItem
	// StreamingTokens 是仍在流式的这一轮的估算输出 token。
	StreamingTokens int
}

// TurnProgressTracker 保存 useTurnProgress 的两个 ref（historyStart / seenStart）。
type TurnProgressTracker struct {
	historyStart int
	seenStart    *int64
	hasSeen      bool
}

// UseTurnProgress 是 useTurnProgress 的直接对应：state 为 nil 时新建一个。
func UseTurnProgress(state *TurnProgressTracker, input TurnProgressInput) *TurnProgress {
	if state == nil {
		state = &TurnProgressTracker{}
	}
	return state.Update(input)
}

func int64PtrEqual(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Update 计算本轮进度；isWaiting 为假时返回 nil。
func (t *TurnProgressTracker) Update(input TurnProgressInput) *TurnProgress {
	// 回合在终端收到一个没见过的开始时间时开始；检查在渲染期间进行，
	// 让第一个绘制的画面就从正确的历史偏移开始计数。
	if !input.IsWaiting {
		t.seenStart = nil
		t.hasSeen = false
	} else if !t.hasSeen || !int64PtrEqual(t.seenStart, input.ResponseStartTime) {
		t.seenStart = input.ResponseStartTime
		t.hasSeen = true
		t.historyStart = len(input.ChatHistory)
	}

	if !input.IsWaiting {
		return nil
	}

	usage := stream.PeekTurnUsage()
	toolCalls := 0
	start := t.historyStart
	if start > len(input.ChatHistory) {
		start = len(input.ChatHistory)
	}
	for _, item := range input.ChatHistory[start:] {
		toolCalls += len(item.ToolCallStates)
	}
	inputTokens, outputTokens := 0, 0
	cacheRead, cacheWrite := 0, 0
	steps := 0
	cost := 0.0
	if usage != nil {
		inputTokens = usage.InputTokens
		outputTokens = usage.OutputTokens
		cacheRead = usage.CacheReadTokens
		cacheWrite = usage.CacheWriteTokens
		steps = usage.Rounds
		cost = usage.Cost
	}
	outputTokens += input.StreamingTokens
	var cacheRate *float64
	if inputTokens > 0 {
		rate := corecache.CacheHitRateFromTotal(inputTokens, cacheRead, cacheWrite)
		cacheRate = &rate
	}
	return &TurnProgress{
		ToolCalls:    toolCalls,
		Steps:        steps,
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		CacheRate:    cacheRate,
		Cost:         cost,
	}
}
