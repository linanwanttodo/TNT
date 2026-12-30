// 仅终端屏幕上的会话提示（不进入对话历史）：记录命令执行时的消息数量作为锚点，
// 让提示在后续消息到来时停留在原位置而不是跟随底部。
//
// 来源：extensions/cli/src/ui/sessionNotices.ts
package ui

import (
	"strings"
	"sync"
)

// SessionNotice 是一条终端提示。
type SessionNotice struct {
	ID            int
	Text          string
	HistoryLength int
}

const maxSessionNotices = 20

type sessionNoticeListener struct {
	fn func()
}

var (
	sessionNoticesMu sync.RWMutex
	sessionNotices   []SessionNotice
	sessionNoticeID  int
	noticeListeners  []*sessionNoticeListener
)

// AppendSessionNotice 追加一条锚定在命令执行时消息数量的提示。
// 监听器在锁外调用，避免回调重入锁。
func AppendSessionNotice(text string, historyLength int) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	sessionNoticesMu.Lock()
	sessionNoticeID++
	notice := SessionNotice{
		ID:            sessionNoticeID,
		Text:          trimmed,
		HistoryLength: max(0, historyLength),
	}
	next := append(append([]SessionNotice{}, sessionNotices...), notice)
	if len(next) > maxSessionNotices {
		next = next[len(next)-maxSessionNotices:]
	}
	sessionNotices = next
	listeners := append([]*sessionNoticeListener{}, noticeListeners...)
	sessionNoticesMu.Unlock()
	for _, listener := range listeners {
		listener.fn()
	}
}

// ClearSessionNotices 清空所有提示（新会话或切换会话时）。
func ClearSessionNotices() {
	sessionNoticesMu.Lock()
	if len(sessionNotices) == 0 {
		sessionNoticesMu.Unlock()
		return
	}
	sessionNotices = nil
	listeners := append([]*sessionNoticeListener{}, noticeListeners...)
	sessionNoticesMu.Unlock()
	for _, listener := range listeners {
		listener.fn()
	}
}

// GetSessionNotices 返回当前提示列表。
func GetSessionNotices() []SessionNotice {
	sessionNoticesMu.RLock()
	defer sessionNoticesMu.RUnlock()
	return append([]SessionNotice{}, sessionNotices...)
}

// SubscribeSessionNotices 注册提示变化监听，返回退订函数。
func SubscribeSessionNotices(listener func()) func() {
	entry := &sessionNoticeListener{fn: listener}
	sessionNoticesMu.Lock()
	noticeListeners = append(noticeListeners, entry)
	sessionNoticesMu.Unlock()
	return func() {
		sessionNoticesMu.Lock()
		for i, l := range noticeListeners {
			if l == entry {
				noticeListeners = append(noticeListeners[:i], noticeListeners[i+1:]...)
				break
			}
		}
		sessionNoticesMu.Unlock()
	}
}

// NoticesByHistoryIndex 把提示按应显示的历史索引分组。
// 超过当前历史的锚点夹到末尾，避免旧提示落进空槽。
func NoticesByHistoryIndex(source []SessionNotice, historyLength int) map[int][]SessionNotice {
	buckets := map[int][]SessionNotice{}
	for _, notice := range source {
		index := notice.HistoryLength
		if index > historyLength {
			index = historyLength
		}
		if index < 0 {
			index = 0
		}
		buckets[index] = append(buckets[index], notice)
	}
	return buckets
}
