// 输入框的终端应答过滤器：暂存开头的 `]`/`P` 半截应答，把 OSC/DCS 应答挡在输入之外。
//
// 来源：extensions/cli/src/ui/utils/composerTerminalFilter.ts
package utils

import (
	"sync"
	"time"
)

// ComposerTerminalFilter 是输入框有状态的终端应答过滤器。
type ComposerTerminalFilter struct {
	filter     *TerminalResponseFilter
	mu         sync.Mutex
	flushTimer *time.Timer
	insertText func(string)
	onChange   func()
}

// NewComposerTerminalFilter 创建过滤器；回调可为 nil。
func NewComposerTerminalFilter(insertText func(string), onChange func()) *ComposerTerminalFilter {
	if insertText == nil {
		insertText = func(string) {}
	}
	if onChange == nil {
		onChange = func() {}
	}
	return &ComposerTerminalFilter{
		filter:     NewTerminalResponseFilter(500),
		insertText: insertText,
		onChange:   onChange,
	}
}

// Consume 消费一次 Ink 输入事件，返回应继续处理的文本；drop/hold 返回 nil。
func (f *ComposerTerminalFilter) Consume(input string, disabled bool) *string {
	if disabled {
		return nil
	}
	if input == "" {
		return &input
	}

	if input[0] == 0x1b {
		filtered := f.filter.Consume(input)
		f.cancelFlush()
		if filtered.Flush != "" {
			f.insertText(filtered.Flush)
			f.onChange()
		}
		if filtered.Kind == FilteredKindDrop {
			return nil
		}
		if filtered.Kind == FilteredKindHold {
			f.scheduleFlush()
			return nil
		}
		return &input
	}

	filtered := f.filter.Consume(input)
	f.cancelFlush()
	if filtered.Flush != "" {
		f.insertText(filtered.Flush)
		f.onChange()
	}
	if filtered.Kind == FilteredKindDrop {
		return nil
	}
	if filtered.Kind == FilteredKindHold {
		f.scheduleFlush()
		return nil
	}
	if filtered.Text != nil {
		text := *filtered.Text
		return &text
	}
	return &input
}

// Reset 丢弃所有半截应答。
func (f *ComposerTerminalFilter) Reset() {
	f.cancelFlush()
	f.filter.Reset()
}

func (f *ComposerTerminalFilter) cancelFlush() {
	f.mu.Lock()
	if f.flushTimer != nil {
		f.flushTimer.Stop()
		f.flushTimer = nil
	}
	f.mu.Unlock()
}

func (f *ComposerTerminalFilter) scheduleFlush() {
	f.mu.Lock()
	f.flushTimer = time.AfterFunc(0, func() {
		f.mu.Lock()
		f.flushTimer = nil
		f.mu.Unlock()
		if held := f.filter.FlushHeld(); held != "" {
			f.insertText(held)
			f.onChange()
		}
	})
	f.mu.Unlock()
}
