// 仅在 isActive 时开启终端鼠标上报，退出时关闭以恢复读者正常的拖选。
// 序列需要缓冲，因为一次读取可能在序列中间结束。
//
// 保持开启是刻意的：1.2.9 尝试彻底关掉该模式时伴随各终端模拟器的输入回归
// （中文提交丢字、按键延迟）。该模式不是输入法切换，没有跨终端证据前维持原样。
//
// 来源：extensions/cli/src/ui/hooks/useMouseEvents.ts
package hooks

import (
	"io"
	"sync"

	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
)

// MouseEventsSession 是 useMouseEvents 的状态对象：负责开启/关闭序列与缓冲切分。
type MouseEventsSession struct {
	mu      sync.Mutex
	onEvent func(utils.MouseEvent)
	stdout  io.Writer
	buffer  string
	active  bool
}

// UseMouseEvents 创建会话；isActive 时立即向 stdout 写入开启序列。
func UseMouseEvents(onEvent func(utils.MouseEvent), isActive bool, stdout io.Writer) *MouseEventsSession {
	session := &MouseEventsSession{onEvent: onEvent, stdout: stdout}
	if isActive {
		session.activate()
	}
	return session
}

func (m *MouseEventsSession) activate() {
	if m.active {
		return
	}
	m.active = true
	if m.stdout != nil {
		_, _ = io.WriteString(m.stdout, utils.MouseEnable)
	}
}

// Feed 把一次 stdin 读取喂进缓冲，完整事件立即回调。
func (m *MouseEventsSession) Feed(data string) {
	m.mu.Lock()
	if !m.active {
		m.mu.Unlock()
		return
	}
	m.buffer += data
	events, rest := utils.DrainMouseEvents(m.buffer)
	m.buffer = rest
	onEvent := m.onEvent
	m.mu.Unlock()
	if onEvent != nil {
		for _, event := range events {
			onEvent(event)
		}
	}
}

// Close 关闭鼠标上报并清空缓冲（对应卸载清理）。
func (m *MouseEventsSession) Close() {
	m.mu.Lock()
	if !m.active {
		m.mu.Unlock()
		return
	}
	m.active = false
	m.buffer = ""
	stdout := m.stdout
	m.mu.Unlock()
	if stdout != nil {
		_, _ = io.WriteString(stdout, utils.MouseDisable)
	}
}
