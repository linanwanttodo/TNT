// 最近一次会话保存失败的状态：saveSession 记录失败，TUI 与 headless 退出前可检查。
// 来源：core/session/saveStatus.ts
package session

import (
	"errors"
	"sync"
)

// SessionSaveFailure 是一次保存失败。
type SessionSaveFailure struct {
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
}

// SaveSessionResult 是保存结果：成功可跳过 no-session/empty，失败带错误与尝试次数。
type SaveSessionResult struct {
	OK       bool
	Skipped  string
	Error    error
	Attempts int
}

var (
	saveStatusMu    sync.Mutex
	lastFailure     *SessionSaveFailure
	saveStatusHooks = map[int]func(){}
	saveStatusSeq   int
)

func notifySaveStatus() {
	saveStatusMu.Lock()
	listeners := make([]func(), 0, len(saveStatusHooks))
	for _, listener := range saveStatusHooks {
		listeners = append(listeners, listener)
	}
	saveStatusMu.Unlock()
	for _, listener := range listeners {
		// 监听器自身出错不能把保存失败藏起来。
		func() {
			defer func() { _ = recover() }()
			listener()
		}()
	}
}

// GetLastSessionSaveFailure 返回最近一次保存失败（无则 nil）。
func GetLastSessionSaveFailure() *SessionSaveFailure {
	saveStatusMu.Lock()
	defer saveStatusMu.Unlock()
	if lastFailure == nil {
		return nil
	}
	copied := *lastFailure
	return &copied
}

func errorCode(err error) string {
	var coded interface{ ErrorCode() string }
	if errors.As(err, &coded) {
		return coded.ErrorCode()
	}
	return ""
}

// RecordSessionSaveFailure 记录一次保存失败并通知订阅者。
func RecordSessionSaveFailure(err error) {
	if err == nil {
		err = errors.New("unknown error")
	}
	failure := &SessionSaveFailure{Message: err.Error(), Code: errorCode(err)}
	saveStatusMu.Lock()
	lastFailure = failure
	saveStatusMu.Unlock()
	notifySaveStatus()
}

// ClearLastSessionSaveFailure 清除保存失败状态（若本就为空则不通知）。
func ClearLastSessionSaveFailure() {
	saveStatusMu.Lock()
	if lastFailure == nil {
		saveStatusMu.Unlock()
		return
	}
	lastFailure = nil
	saveStatusMu.Unlock()
	notifySaveStatus()
}

// SubscribeSessionSaveStatus 订阅保存状态变化；返回取消函数。
func SubscribeSessionSaveStatus(listener func()) func() {
	saveStatusMu.Lock()
	saveStatusSeq++
	id := saveStatusSeq
	saveStatusHooks[id] = listener
	saveStatusMu.Unlock()
	return func() {
		saveStatusMu.Lock()
		delete(saveStatusHooks, id)
		saveStatusMu.Unlock()
	}
}
