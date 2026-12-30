// 从排队消息到 composer 的一次性草稿交接。
// 编辑排队消息时把文本放回输入框，这跨越 transcript 与 composer 两个兄弟组件，
// 所以用一个极小的外部存储而不是层层传参。
//
// 来源：extensions/cli/src/ui/composerDraft.ts
package ui

import "sync"

// ComposerDraft 是一次待消费的草稿。
type ComposerDraft struct {
	ID   int
	Text string
}

var (
	composerDraftMu        sync.Mutex
	composerDraftPending   *ComposerDraft
	composerDraftNextID    = 1
	composerDraftListeners = map[int]func(){}
	composerDraftNextSub   int
)

func emitComposerDraftLocked() {
	for _, listener := range composerDraftListeners {
		listener()
	}
}

// SubscribeComposerDraft 订阅草稿变化，返回取消订阅函数。
func SubscribeComposerDraft(listener func()) func() {
	composerDraftMu.Lock()
	id := composerDraftNextSub
	composerDraftNextSub++
	composerDraftListeners[id] = listener
	composerDraftMu.Unlock()
	return func() {
		composerDraftMu.Lock()
		delete(composerDraftListeners, id)
		composerDraftMu.Unlock()
	}
}

// RequestComposerDraft 写入一条新草稿并通知订阅者。
func RequestComposerDraft(text string) {
	composerDraftMu.Lock()
	composerDraftPending = &ComposerDraft{ID: composerDraftNextID, Text: text}
	composerDraftNextID++
	emitComposerDraftLocked()
	composerDraftMu.Unlock()
}

// ConsumeComposerDraft 仅当草稿仍是 composer 消费的那一条时才清除。
func ConsumeComposerDraft(id int) {
	composerDraftMu.Lock()
	if composerDraftPending == nil || composerDraftPending.ID != id {
		composerDraftMu.Unlock()
		return
	}
	composerDraftPending = nil
	emitComposerDraftLocked()
	composerDraftMu.Unlock()
}

// GetComposerDraft 返回当前待消费的草稿（副本），没有时返回 nil。
func GetComposerDraft() *ComposerDraft {
	composerDraftMu.Lock()
	defer composerDraftMu.Unlock()
	if composerDraftPending == nil {
		return nil
	}
	copy := *composerDraftPending
	return &copy
}

// ResetComposerDraft 丢弃没人消费的草稿（测试与会话清理用）。
func ResetComposerDraft() {
	composerDraftMu.Lock()
	if composerDraftPending == nil {
		composerDraftMu.Unlock()
		return
	}
	composerDraftPending = nil
	emitComposerDraftLocked()
	composerDraftMu.Unlock()
}
