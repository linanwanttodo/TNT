// 工具运行期间的实时输出发布：按定时器重新发布当前文本，避免每个 chunk 都重绘整段对话。
//
// 来源：core/tools/liveOutput.ts
package tools

import (
	"context"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/engine"
)

// liveOutputIntervalMs 是工具仍在运行时重新发布输出的最短间隔（毫秒）。
const liveOutputIntervalMs = 100

// MaxLiveOutputChars 是实时文本上限；超出时丢弃较旧的字符。
const MaxLiveOutputChars = 200_000

// liveOutputSink 允许测试或宿主覆盖实时文本发布；默认写入引擎的对话历史。
var liveOutputSink func(toolCallID, text string)

func capLiveText(text string) string {
	if len(text) > MaxLiveOutputChars {
		return text[len(text)-MaxLiveOutputChars:]
	}
	return text
}

// LiveToolOutput 在工具仍在运行时发布其输出。
type LiveToolOutput struct {
	context *ToolRunContext

	mu          sync.Mutex
	text        string
	dirty       bool
	closed      bool
	timer       *time.Timer
	lastPublish int64
}

// NewLiveToolOutput 创建实时输出发布器。
func NewLiveToolOutput(context *ToolRunContext) *LiveToolOutput {
	return &LiveToolOutput{context: context}
}

// Append 追加文本到已发布内容末尾。
func (l *LiveToolOutput) Append(chunk string) {
	if chunk == "" {
		return
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.text = capLiveText(l.text + chunk)
	l.dirty = true
	l.mu.Unlock()
	l.markDirty()
}

// Replace 替换已发布内容。
func (l *LiveToolOutput) Replace(text string) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.text = capLiveText(text)
	l.dirty = true
	l.mu.Unlock()
	l.markDirty()
}

// Flush 立即发布自上次发布后有变化的文本。
func (l *LiveToolOutput) Flush() {
	l.clearTimer()
	l.mu.Lock()
	if l.closed || !l.dirty {
		l.mu.Unlock()
		return
	}
	l.dirty = false
	l.lastPublish = nowMillis(nil)
	text := l.text
	l.mu.Unlock()
	l.publish(text)
}

// Dispose 丢弃尚未发送的发布，并关闭发布器：工具已给出最终结果后，
// 迟到的定时器或写入不能再把增量文本盖到对话历史的同一工具结果上。
func (l *LiveToolOutput) Dispose() {
	l.clearTimer()
	l.mu.Lock()
	l.closed = true
	l.dirty = false
	l.mu.Unlock()
}

func (l *LiveToolOutput) markDirty() {
	if l.context == nil || l.context.ToolCallID == "" {
		return
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	if nowMillis(nil)-l.lastPublish >= liveOutputIntervalMs {
		l.mu.Unlock()
		l.Flush()
		return
	}
	if l.timer == nil {
		l.timer = time.AfterFunc(liveOutputIntervalMs*time.Millisecond, func() {
			l.mu.Lock()
			l.timer = nil
			l.mu.Unlock()
			l.Flush()
		})
	}
	l.mu.Unlock()
}

func (l *LiveToolOutput) clearTimer() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.timer == nil {
		return
	}
	l.timer.Stop()
	l.timer = nil
}

func (l *LiveToolOutput) publish(text string) {
	if l.context == nil || l.context.ToolCallID == "" {
		return
	}
	if liveOutputSink != nil {
		liveOutputSink(l.context.ToolCallID, text)
		return
	}
	ctx := context.Background()
	if l.context.Signal != nil {
		ctx = l.context.Signal
	}
	services, ok := engine.TryEngineServices(ctx)
	if !ok || services.ChatHistory == nil {
		return
	}
	// 实时文本只是附加信息，失败不影响工具自身结果。
	defer func() { _ = recover() }()
	services.ChatHistory.AddToolResult(l.context.ToolCallID, text, "calling")
}
