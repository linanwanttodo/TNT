// 终端子进程状态表：记录后台运行的工具调用与前台运行中的终端进程，
// 支持取出输出与取消（SIGTERM，5 秒后仍未退出则 SIGKILL）。
//
// 来源：core/util/processTerminalStates.ts
package util

import (
	"sync"
	"syscall"
	"time"
)

// TerminalProcess 是终端子进程的最小抽象，便于测试注入假进程。
type TerminalProcess interface {
	Kill(signal syscall.Signal) error
	IsRunning() bool
	OnExit(callback func())
}

// RunningProcessInfo 是前台进程条目。
type RunningProcessInfo struct {
	Process         TerminalProcess
	OnPartialOutput func(toolCallID string, contextItems []any)
	CurrentOutput   string
}

var (
	processTerminalMu               sync.Mutex
	processTerminalBackgroundStates = map[string]bool{}
	processTerminalForegroundStates = map[string]*RunningProcessInfo{}
)

// processKillGracePeriod 是 SIGTERM 到 SIGKILL 的等待时间。
var processKillGracePeriod = 5 * time.Second

// MarkProcessAsBackgrounded 标记某个工具调用已转入后台。
func MarkProcessAsBackgrounded(toolCallID string) {
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	processTerminalBackgroundStates[toolCallID] = true
}

// IsProcessBackgrounded 报告该工具调用是否处于后台。
func IsProcessBackgrounded(toolCallID string) bool {
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	return processTerminalBackgroundStates[toolCallID]
}

// RemoveBackgroundedProcess 移除后台标记。
func RemoveBackgroundedProcess(toolCallID string) {
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	delete(processTerminalBackgroundStates, toolCallID)
}

// MarkProcessAsRunning 记录一个前台运行中的终端进程。
func MarkProcessAsRunning(
	toolCallID string,
	process TerminalProcess,
	onPartialOutput func(toolCallID string, contextItems []any),
	currentOutput ...string,
) {
	output := ""
	if len(currentOutput) > 0 {
		output = currentOutput[0]
	}
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	processTerminalForegroundStates[toolCallID] = &RunningProcessInfo{
		Process:         process,
		OnPartialOutput: onPartialOutput,
		CurrentOutput:   output,
	}
}

// IsProcessRunning 报告该工具调用是否有前台进程。
func IsProcessRunning(toolCallID string) bool {
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	_, ok := processTerminalForegroundStates[toolCallID]
	return ok
}

// GetRunningProcess 返回前台进程，不存在返回 nil。
func GetRunningProcess(toolCallID string) TerminalProcess {
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	if info, ok := processTerminalForegroundStates[toolCallID]; ok {
		return info.Process
	}
	return nil
}

// UpdateProcessOutput 更新前台进程的当前输出。
func UpdateProcessOutput(toolCallID, output string) {
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	if info, ok := processTerminalForegroundStates[toolCallID]; ok {
		info.CurrentOutput = output
	}
}

// RemoveRunningProcess 删除前台进程条目。
func RemoveRunningProcess(toolCallID string) {
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	delete(processTerminalForegroundStates, toolCallID)
}

// KillTerminalProcess 取消一个运行中的终端进程：
// 已退出则只清理条目；否则发送 SIGTERM，并注册退出回调清理条目。
func KillTerminalProcess(toolCallID string) error {
	processTerminalMu.Lock()
	info, ok := processTerminalForegroundStates[toolCallID]
	processTerminalMu.Unlock()
	if !ok {
		return nil
	}
	process := info.Process
	if !process.IsRunning() {
		RemoveRunningProcess(toolCallID)
		return nil
	}

	_ = process.Kill(syscall.SIGTERM)

	// 5 秒后仍存活则强制终止。
	time.AfterFunc(processKillGracePeriod, func() {
		if process.IsRunning() {
			_ = process.Kill(syscall.SIGKILL)
		}
	})

	// 等进程真正退出后再删条目，方便重复取消仍能触达它。
	process.OnExit(func() {
		RemoveRunningProcess(toolCallID)
	})
	return nil
}

// KillMultipleTerminalProcesses 并发取消多个终端进程。
func KillMultipleTerminalProcesses(toolCallIDs []string) error {
	var wg sync.WaitGroup
	for _, toolCallID := range toolCallIDs {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_ = KillTerminalProcess(id)
		}(toolCallID)
	}
	wg.Wait()
	return nil
}

// KillAllRunningTerminalProcesses 取消所有前台终端进程并返回被取消的 id。
func KillAllRunningTerminalProcesses() []string {
	runningIDs := GetAllRunningProcessIDs()
	if len(runningIDs) > 0 {
		_ = KillMultipleTerminalProcesses(runningIDs)
	}
	return runningIDs
}

// GetAllRunningProcessIDs 返回所有前台进程 id。
func GetAllRunningProcessIDs() []string {
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	ids := make([]string, 0, len(processTerminalForegroundStates))
	for id := range processTerminalForegroundStates {
		ids = append(ids, id)
	}
	return ids
}

// GetAllBackgroundedProcessIDs 返回所有后台进程 id。
func GetAllBackgroundedProcessIDs() []string {
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	ids := make([]string, 0, len(processTerminalBackgroundStates))
	for id := range processTerminalBackgroundStates {
		ids = append(ids, id)
	}
	return ids
}

// ClearAllBackgroundProcesses 清空后台状态（测试辅助）。
func ClearAllBackgroundProcesses() {
	processTerminalMu.Lock()
	defer processTerminalMu.Unlock()
	processTerminalBackgroundStates = map[string]bool{}
}
