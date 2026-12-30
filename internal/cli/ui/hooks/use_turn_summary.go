// 基于会话累计用量增量的回合结束行：provider 数字权威，不用 chars/4 估算做回合记账。
//
// 来源：extensions/cli/src/ui/hooks/useTurnSummary.ts
package hooks

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

type turnSummaryTotals struct {
	promptTokens     int
	completionTokens int
	cachedTokens     int
	cacheWriteTokens int
	cost             float64
	rounds           int
}

func totalsNow() turnSummaryTotals {
	usage := session.GetSessionUsage()
	cached, cacheWrite := 0, 0
	if usage.PromptTokensDetails != nil {
		cached = usage.PromptTokensDetails.CachedTokens
		cacheWrite = usage.PromptTokensDetails.CacheWriteTokens
	}
	return turnSummaryTotals{
		promptTokens:     usage.PromptTokens,
		completionTokens: usage.CompletionTokens,
		cachedTokens:     cached,
		cacheWriteTokens: cacheWrite,
		cost:             usage.TotalCost,
		rounds:           usage.ReportedUsageRequests,
	}
}

func elapsedLabel(milliseconds int64) string {
	seconds := int64(math.Max(0, math.Round(float64(milliseconds)/1000)))
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// TurnSummaryState 保存 useTurnSummary 的 refs 与上一次等待状态。
type TurnSummaryState struct {
	mu              sync.Mutex
	summary         *string
	baseline        *turnSummaryTotals
	turnStart       *int64
	historyStart    int
	previousWaiting bool
}

// UseTurnSummary 更新并返回回合结束行；无摘要时返回 nil。
func UseTurnSummary(state *TurnSummaryState, isWaiting bool, responseStartTime *int64, chatHistory []core.ChatHistoryItem) *string {
	if state == nil {
		state = &TurnSummaryState{}
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	now := time.Now().UnixMilli()
	if isWaiting && !state.previousWaiting {
		baseline := totalsNow()
		state.baseline = &baseline
		start := now
		if responseStartTime != nil {
			start = *responseStartTime
		}
		state.turnStart = &start
		state.historyStart = len(chatHistory)
		state.summary = nil
	} else if !isWaiting && state.previousWaiting && state.baseline != nil {
		current := totalsNow()
		before := *state.baseline
		input := turnSummaryMaxInt(0, current.promptTokens-before.promptTokens)
		output := turnSummaryMaxInt(0, current.completionTokens-before.completionTokens)
		cached := turnSummaryMaxInt(0, current.cachedTokens-before.cachedTokens)
		cacheWrite := turnSummaryMaxInt(0, current.cacheWriteTokens-before.cacheWriteTokens)
		cost := math.Max(0, current.cost-before.cost)
		rounds := turnSummaryMaxInt(0, current.rounds-before.rounds)
		tools := 0
		start := state.historyStart
		if start > len(chatHistory) {
			start = len(chatHistory)
		}
		for _, item := range chatHistory[start:] {
			tools += len(item.ToolCallStates)
		}
		// promptTokens 统计每轮的完整请求（含缓存读）；标题用净消耗
		// （未缓存 prompt + 输出），缓存读写单独列出，避免读成“三个问题花了 27k”。
		fresh := turnSummaryMaxInt(0, input-cached-cacheWrite)
		turnStart := now
		if state.turnStart != nil {
			turnStart = *state.turnStart
		}
		parts := []string{
			fmt.Sprintf("%s tokens", utils.FormatTokens(float64(fresh+output))),
			elapsedLabel(now - turnStart),
			fmt.Sprintf("%d 轮", rounds),
			fmt.Sprintf("%d 工具", tools),
		}
		if cached > 0 {
			parts = append(parts, "缓存读 "+utils.FormatTokens(float64(cached)))
		}
		if cacheWrite > 0 {
			parts = append(parts, "缓存写 "+utils.FormatTokens(float64(cacheWrite)))
		}
		if cost > 0 {
			parts = append(parts, fmt.Sprintf("$%.4f", cost))
		}
		summary := strings.Join(parts, " · ")
		state.summary = &summary
		state.baseline = nil
		state.turnStart = nil
	}
	state.previousWaiting = isWaiting
	if state.summary == nil {
		return nil
	}
	value := *state.summary
	return &value
}

func turnSummaryMaxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
