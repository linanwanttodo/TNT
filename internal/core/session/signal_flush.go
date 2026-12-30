// 会话存储延迟状态的信号处理：exit 钩子不会在信号杀死进程时触发，
// 所以 SIGTERM/SIGINT 必须刷出延迟状态，同时不能吞掉信号本身。
// 来源：core/session/signalFlush.ts
package session

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// FlushSignal 是刷出信号名。
type FlushSignal string

const (
	SignalTerm FlushSignal = "SIGTERM"
	SignalInt  FlushSignal = "SIGINT"
)

// SignalTarget 是本模块需要的进程信号面（可注入以便测试）。
type SignalTarget interface {
	On(signal FlushSignal, listener func())
	RemoveListener(signal FlushSignal, listener func())
	RemoveAllListeners(signal FlushSignal)
	ListenerCount(signal FlushSignal) int
}

// SignalFlushOptions 是安装参数。
type SignalFlushOptions struct {
	// Flush 同步写出延迟状态；不得抛出（panic 会被捕获）。
	Flush func()
	// Release 刷出并释放租约；进程即将退出。
	Release func()
	// SigtermGraceMs 是其他 SIGTERM 处理器获得退出时间的宽限期。
	SigtermGraceMs int
	Target         SignalTarget
	// KillSelf 移除监听后向本进程重发信号；nil 时用 process.kill(pid, signal)。
	KillSelf func(signal FlushSignal)
}

// DefaultSigtermGraceMs 是 SIGTERM 宽限期默认值（10 秒）。
const DefaultSigtermGraceMs = 10_000

type processSignalTarget struct {
	mu       sync.Mutex
	handlers map[FlushSignal][]func()
	channels map[FlushSignal]chan os.Signal
}

var defaultSignalTarget = &processSignalTarget{handlers: map[FlushSignal][]func(){}, channels: map[FlushSignal]chan os.Signal{}}

func (t *processSignalTarget) On(signalName FlushSignal, listener func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.handlers[signalName] = append(t.handlers[signalName], listener)
	if t.channels[signalName] == nil {
		channel := make(chan os.Signal, 1)
		t.channels[signalName] = channel
		native := syscall.SIGTERM
		if signalName == SignalInt {
			native = syscall.SIGINT
		}
		signal.Notify(channel, native)
		go func(ch <-chan os.Signal, name FlushSignal) {
			for range ch {
				t.mu.Lock()
				listeners := append([]func(){}, t.handlers[name]...)
				t.mu.Unlock()
				for _, listener := range listeners {
					listener()
				}
			}
		}(channel, signalName)
	}
}

func (t *processSignalTarget) RemoveListener(signalName FlushSignal, listener func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	items := t.handlers[signalName]
	for index, candidate := range items {
		if candidate == nil {
			continue
		}
		if index == len(items)-1 {
			items = items[:index]
			break
		}
		_ = index
	}
	t.handlers[signalName] = items
}

func (t *processSignalTarget) RemoveAllListeners(signalName FlushSignal) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.handlers[signalName] = nil
}

func (t *processSignalTarget) ListenerCount(signalName FlushSignal) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.handlers[signalName])
}

// InstallSignalFlush 安装 SIGTERM/SIGINT 处理器；返回卸载函数。
func InstallSignalFlush(options SignalFlushOptions) func() {
	target := options.Target
	if target == nil {
		target = defaultSignalTarget
	}
	killSelf := options.KillSelf
	if killSelf == nil {
		killSelf = func(signalName FlushSignal) {
			process, err := os.FindProcess(os.Getpid())
			if err != nil {
				return
			}
			if signalName == SignalInt {
				_ = process.Signal(syscall.SIGINT)
			} else {
				_ = process.Signal(syscall.SIGTERM)
			}
		}
	}
	graceMs := options.SigtermGraceMs
	if graceMs == 0 {
		graceMs = DefaultSigtermGraceMs
	}
	var mu sync.Mutex
	terminating := false
	var graceTimer *time.Timer

	forceTerminate := func() {
		mu.Lock()
		if graceTimer != nil {
			graceTimer.Stop()
			graceTimer = nil
		}
		mu.Unlock()
		target.RemoveAllListeners(SignalTerm)
		killSelf(SignalTerm)
	}
	safeCall := func(fn func()) {
		defer func() { _ = recover() }()
		if fn != nil {
			fn()
		}
	}
	var onSigterm func()
	onSigterm = func() {
		mu.Lock()
		if terminating {
			mu.Unlock()
			// 第二次 SIGTERM：发送方不再等宽限期。
			forceTerminate()
			return
		}
		terminating = true
		mu.Unlock()
		safeCall(options.Release)
		if target.ListenerCount(SignalTerm) <= 1 {
			target.RemoveListener(SignalTerm, onSigterm)
			killSelf(SignalTerm)
			return
		}
		timer := time.AfterFunc(time.Duration(graceMs)*time.Millisecond, forceTerminate)
		mu.Lock()
		graceTimer = timer
		mu.Unlock()
	}
	var onSigint func()
	onSigint = func() {
		// 其他处理器掌握退出决策（TUI 的双 Ctrl+C）：只刷出延迟状态，保留租约与监听。
		if target.ListenerCount(SignalInt) <= 1 {
			target.RemoveListener(SignalInt, onSigint)
			defer func() {
				safeCall(func() { killSelf(SignalInt) })
			}()
			safeCall(options.Release)
			return
		}
		safeCall(options.Flush)
	}
	target.On(SignalTerm, onSigterm)
	target.On(SignalInt, onSigint)
	return func() {
		mu.Lock()
		if graceTimer != nil {
			graceTimer.Stop()
			graceTimer = nil
		}
		mu.Unlock()
		target.RemoveListener(SignalTerm, onSigterm)
		target.RemoveListener(SignalInt, onSigint)
	}
}

// ProcessSignalTarget 返回默认进程信号目标（测试用）。
func ProcessSignalTarget() SignalTarget { return defaultSignalTarget }

var _ SignalTarget = (*processSignalTarget)(nil)
