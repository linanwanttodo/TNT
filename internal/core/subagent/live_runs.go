// 进程内进行中的子 agent 派发计数。
// 运行时上下文注记告诉模型它当前并行运行着什么，唯一诚实的来源就是派发生命周期本身：
// executeSubAgent 在开始时记下运行，在 finally 里关闭，崩溃也能注销。
//
// 来源：core/subagent/liveRuns.ts
package subagent

import (
	"fmt"
	"sync"
	"time"
)

type liveRun struct {
	agentType string
	startedAt int64
	// sessionID 是派发创建或恢复后的子会话。
	sessionID string
}

var (
	liveRunsMu sync.Mutex
	liveRuns   = map[string]*liveRun{}
	liveSeq    int
	// liveNow 是时钟缝，测试可替换。
	liveNow = func() int64 { return time.Now().UnixMilli() }
)

// NoteSubagentRunStarted 记录一个开始的子 agent 运行并返回其 id。
func NoteSubagentRunStarted(agentType string) string {
	liveRunsMu.Lock()
	defer liveRunsMu.Unlock()
	liveSeq++
	id := fmt.Sprintf("live-run-%d", liveSeq)
	liveRuns[id] = &liveRun{agentType: agentType, startedAt: liveNow()}
	return id
}

// NoteSubagentRunFinished 注销一个运行。
func NoteSubagentRunFinished(id string) {
	liveRunsMu.Lock()
	defer liveRunsMu.Unlock()
	delete(liveRuns, id)
}

// NoteSubagentRunSession 把运行绑定到其子会话；保留清理靠它跳过运行中子会话的转录。
func NoteSubagentRunSession(id, sessionID string) {
	liveRunsMu.Lock()
	defer liveRunsMu.Unlock()
	if run, ok := liveRuns[id]; ok {
		run.sessionID = sessionID
	}
}

// ActiveSubagentSessionIds 返回本进程中正在运行的子会话 id。
func ActiveSubagentSessionIds() []string {
	liveRunsMu.Lock()
	defer liveRunsMu.Unlock()
	out := make([]string, 0, len(liveRuns))
	for _, run := range liveRuns {
		if run.sessionID != "" {
			out = append(out, run.sessionID)
		}
	}
	return out
}

// LiveRunSummary 是进行中运行摘要。
type LiveRunSummary struct {
	Count int `json:"count"`
	// ByType 按 agent 类型分组，只包含至少有一个运行的类型。
	ByType map[string]int `json:"byType"`
	// LongestMs 是最长运行时长；没有运行时为 nil。
	LongestMs *int64 `json:"longestMs,omitempty"`
}

// LiveSubagentRuns 返回当前进行中运行的摘要。
func LiveSubagentRuns() LiveRunSummary {
	liveRunsMu.Lock()
	defer liveRunsMu.Unlock()
	byType := map[string]int{}
	var longest *int64
	now := liveNow()
	for _, run := range liveRuns {
		byType[run.agentType]++
		alive := now - run.startedAt
		if longest == nil || alive > *longest {
			value := alive
			longest = &value
		}
	}
	return LiveRunSummary{Count: len(liveRuns), ByType: byType, LongestMs: longest}
}

// ClearLiveSubagentRuns 是测试缝：清空所有进行中运行。
func ClearLiveSubagentRuns() {
	liveRunsMu.Lock()
	defer liveRunsMu.Unlock()
	liveRuns = map[string]*liveRun{}
	liveSeq = 0
}
