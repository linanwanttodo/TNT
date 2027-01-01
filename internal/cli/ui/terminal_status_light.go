// 终端标题状态灯：标题标识 TNT、会话名与回合是否运行；运行中交替两个半填充圆，
// 让标签页像参考 CLI 一样显示进度。
//
// 来源：extensions/cli/src/ui/terminalStatusLight.ts
package ui

import (
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

// SessionStatus 是会话状态。
type SessionStatus string

const (
	SessionStatusIdle    SessionStatus = "idle"
	SessionStatusWorking SessionStatus = "working"
	SessionStatusWaiting SessionStatus = "waiting"
)

// TitleAnimationIntervalMs 是标题动画间隔（毫秒）。
const TitleAnimationIntervalMs = 480

// TitleMaxLength 是标题最大长度（码点数）。
const TitleMaxLength = 100

// TitleWorkingFrames 是回合运行时标题交替的两个半填充圆。
var TitleWorkingFrames = [2]string{"\u25D0", "\u25D1"}

// 测试可替换的输出钩子（TS 测试通过 spy console/stdout 实现）。
var (
	stdoutIsTTY = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }
	stdoutWrite = func(text string) { _, _ = os.Stdout.WriteString(text) }
)

// SessionTitle 生成终端标题。
func SessionTitle(status SessionStatus, sessionName string, elapsedMs ...int64) string {
	name := strings.TrimSpace(sessionName)
	label := "TNT"
	if name != "" {
		label = name + " \u2014 TNT"
	}
	if status != SessionStatusWorking {
		return label
	}
	elapsed := int64(0)
	if len(elapsedMs) > 0 {
		elapsed = elapsedMs[0]
	}
	frame := TitleWorkingFrames[(elapsed/TitleAnimationIntervalMs)%int64(len(TitleWorkingFrames))]
	return frame + " " + label
}

// WriteTerminalTitle 向终端写入 OSC 0 标题；stdout 不是终端时不写。
// 会话名可能由模型生成，BEL/ESC 都会结束 OSC 字符串，因此先剔除控制字符并限长。
func WriteTerminalTitle(text string) {
	if !stdoutIsTTY() {
		return
	}
	var clean strings.Builder
	count := 0
	for _, r := range text {
		if r <= 0x1f || r == 0x7f {
			continue
		}
		if count >= TitleMaxLength {
			break
		}
		clean.WriteRune(r)
		count++
	}
	stdoutWrite("\x1b]0;" + clean.String() + "\x07")
}

// TerminalStatusLight 是 useTerminalStatusLight 的 Go 控制器：
// 运行中按间隔刷新标题，结束或卸载时恢复 idle 标题。
type TerminalStatusLight struct {
	mu       sync.Mutex
	stop     chan struct{}
	lastName string
}

// NewTerminalStatusLight 创建状态灯。
func NewTerminalStatusLight() *TerminalStatusLight {
	return &TerminalStatusLight{}
}

// Update 应用新的状态与会话名（对应 React useEffect [status, sessionName]）。
func (l *TerminalStatusLight) Update(status SessionStatus, sessionName string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopLocked()
	l.lastName = sessionName
	if status != SessionStatusWorking {
		WriteTerminalTitle(SessionTitle(status, sessionName))
		return
	}
	startedAt := time.Now()
	WriteTerminalTitle(SessionTitle(status, sessionName, 0))
	stop := make(chan struct{})
	l.stop = stop
	go func() {
		ticker := time.NewTicker(TitleAnimationIntervalMs * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-ticker.C:
				elapsed := now.Sub(startedAt).Milliseconds()
				WriteTerminalTitle(SessionTitle(status, sessionName, elapsed))
			}
		}
	}()
}

// Stop 停止动画并恢复 idle 标题（对应卸载时的清理）。
func (l *TerminalStatusLight) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopLocked()
	WriteTerminalTitle(SessionTitle(SessionStatusIdle, l.lastName))
}

func (l *TerminalStatusLight) stopLocked() {
	if l.stop != nil {
		close(l.stop)
		l.stop = nil
	}
}

// Animating 报告当前是否有标题动画在运行。
func (l *TerminalStatusLight) Animating() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stop != nil
}
