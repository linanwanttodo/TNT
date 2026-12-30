// 会话级的后台子 agent 运行注册表。
// 后台运行刻意不跟随派发轮次的 abort signal：它要活过那一轮。注册表是折中：
// 运行派发时按父会话注册，显式停止入口（轮次运行器的 requestStop、TUI 中断、
// 宿主暂停）对会话调用 StopAllBackgroundSubagents。除此之外只有自身完成或单次停止会结束它。
//
// 本文件不 import 其它任何东西，停止入口无需拖入 executor 及其整条依赖链。
//
// 来源：core/subagent/backgroundRuns.ts
package subagent

import "sync"

type backgroundRunEntry struct {
	parentSessionID string
	// stop 停止运行；已经到终态时返回 false。
	stop func() bool
}

var (
	backgroundRunsMu sync.Mutex
	backgroundRuns   = map[string]backgroundRunEntry{}
)

// RegisterBackgroundSubagentRun 注册一个后台运行。
func RegisterBackgroundSubagentRun(runID, parentSessionID string, stop func() bool) {
	backgroundRunsMu.Lock()
	defer backgroundRunsMu.Unlock()
	backgroundRuns[runID] = backgroundRunEntry{parentSessionID: parentSessionID, stop: stop}
}

// UnregisterBackgroundSubagentRun 注销一个后台运行。
func UnregisterBackgroundSubagentRun(runID string) {
	backgroundRunsMu.Lock()
	defer backgroundRunsMu.Unlock()
	delete(backgroundRuns, runID)
}

// BackgroundSubagentRunCount 返回会话（或整个进程）仍持有的后台运行数量。
func BackgroundSubagentRunCount(parentSessionID ...string) int {
	backgroundRunsMu.Lock()
	defer backgroundRunsMu.Unlock()
	if len(parentSessionID) == 0 {
		return len(backgroundRuns)
	}
	count := 0
	for _, entry := range backgroundRuns {
		if entry.parentSessionID == parentSessionID[0] {
			count++
		}
	}
	return count
}

// StopAllBackgroundSubagents 停止一个会话的全部后台运行；不传会话 id 时停止整个进程。
// 无论 stop 返回什么都会删除条目：已终态的运行不再可停止，留着只会泄漏条目。
func StopAllBackgroundSubagents(parentSessionID ...string) int {
	backgroundRunsMu.Lock()
	entries := make([]struct {
		id    string
		entry backgroundRunEntry
	}, 0, len(backgroundRuns))
	for id, entry := range backgroundRuns {
		if len(parentSessionID) > 0 && entry.parentSessionID != parentSessionID[0] {
			continue
		}
		entries = append(entries, struct {
			id    string
			entry backgroundRunEntry
		}{id, entry})
	}
	for _, item := range entries {
		delete(backgroundRuns, item.id)
	}
	backgroundRunsMu.Unlock()
	stopped := 0
	for _, item := range entries {
		if item.entry.stop != nil && item.entry.stop() {
			stopped++
		}
	}
	return stopped
}

// ClearBackgroundSubagentRegistry 是测试缝：清空所有注册的后台运行。
func ClearBackgroundSubagentRegistry() {
	backgroundRunsMu.Lock()
	defer backgroundRunsMu.Unlock()
	backgroundRuns = map[string]backgroundRunEntry{}
}
