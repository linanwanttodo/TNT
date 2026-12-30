// CLI 参数与运行环境判定，以及进程内事件总线（escape/bash 工具事件）。
//
// 来源：core/utils/cli.ts
package utils

import (
	"os"
	"sync"

	"golang.org/x/term"
)

func cliArgs() []string {
	if len(os.Args) > 2 {
		return os.Args[2:]
	}
	return nil
}

func allArgs() []string {
	if len(os.Args) > 1 {
		return os.Args[1:]
	}
	return nil
}

func isAppServerStdio(args []string) bool {
	commandIndex := -1
	for i, arg := range args {
		if arg == "app-server" {
			commandIndex = i
			break
		}
	}
	if commandIndex == -1 {
		return false
	}
	for _, arg := range args[commandIndex+1:] {
		if arg == "--stdio" {
			return true
		}
	}
	return false
}

// IsHeadlessMode 判断是否运行在无头模式（-p/--print、ACP 传输或 app-server stdio）。
// 这些协议往 stdout 写机器可读行，进程级控制台拦截必须先于依赖启动。
func IsHeadlessMode() bool {
	args := cliArgs()
	for _, arg := range args {
		switch arg {
		case "-p", "--print", "--acp", "--acp-worker":
			return true
		}
	}
	return isAppServerStdio(args)
}

// IsServe 判断是否为 serve 子命令。
func IsServe() bool {
	for _, arg := range allArgs() {
		if arg == "serve" {
			return true
		}
	}
	return false
}

// IsTTYless 判断 stdin/stdout/stderr 全部不是 TTY。
func IsTTYless() bool {
	return !term.IsTerminal(int(os.Stdin.Fd())) &&
		!term.IsTerminal(int(os.Stdout.Fd())) &&
		!term.IsTerminal(int(os.Stderr.Fd()))
}

// SupportsInteractive 判断环境是否支持交互式 TUI。
func SupportsInteractive() bool {
	return !IsTTYless() && !IsHeadlessMode()
}

var flagsWithValues = map[string]struct{}{
	"--config":   {},
	"--model":    {},
	"--output":   {},
	"--mode":     {},
	"--workflow": {},
	"--agent":    {},
	"-m":         {},
	"-c":         {},
	"-o":         {},
}

// HasSuppliedPrompt 判断提示词是否通过命令行参数提供，用来决定是否跳过 stdin 读取。
func HasSuppliedPrompt() bool {
	args := cliArgs()
	printIndex := -1
	for i, arg := range args {
		if arg == "-p" || arg == "--print" {
			printIndex = i
			break
		}
	}
	if printIndex == -1 {
		return false
	}
	for _, arg := range args {
		if arg == "--prompt" {
			return true
		}
	}
	argsAfterPrint := args[printIndex+1:]
	for i := 0; i < len(argsAfterPrint); i++ {
		arg := argsAfterPrint[i]
		if _, ok := flagsWithValues[arg]; ok {
			i++ // 跳过该 flag 的取值
			continue
		}
		if len(arg) > 0 && arg[0] == '-' {
			continue
		}
		return true
	}
	return false
}

// EventEmitter 是 Go 侧对 Node EventEmitter 的最小对应：按事件名注册/触发监听。
type EventEmitter struct {
	mu        sync.Mutex
	nextID    int
	listeners map[string][]listenerEntry
}

type listenerEntry struct {
	id int
	fn func(args ...any)
}

// NewEventEmitter 创建事件总线。
func NewEventEmitter() *EventEmitter {
	return &EventEmitter{listeners: map[string][]listenerEntry{}}
}

// On 注册监听并返回取消函数。
func (e *EventEmitter) On(event string, listener func(args ...any)) func() {
	e.mu.Lock()
	e.nextID++
	id := e.nextID
	e.listeners[event] = append(e.listeners[event], listenerEntry{id: id, fn: listener})
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		entries := e.listeners[event]
		for i, entry := range entries {
			if entry.id == id {
				e.listeners[event] = append(entries[:i], entries[i+1:]...)
				break
			}
		}
	}
}

// Emit 触发事件的全部监听。
func (e *EventEmitter) Emit(event string, args ...any) {
	e.mu.Lock()
	list := append([]listenerEntry{}, e.listeners[event]...)
	e.mu.Unlock()
	for _, entry := range list {
		entry.fn(args...)
	}
}

// ListenerCount 返回某事件的监听数量。
func (e *EventEmitter) ListenerCount(event string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.listeners[event])
}

// EscapeEvents 是 escape 键事件总线。
var EscapeEvents = NewEventEmitter()

// BashToolEvents 是 bash 工具开始/结束事件总线。
var BashToolEvents = NewEventEmitter()

// EmitBashToolStarted 触发 "started" 事件。
func EmitBashToolStarted() {
	BashToolEvents.Emit("started")
}

// EmitBashToolEnded 触发 "ended" 事件。
func EmitBashToolEnded() {
	BashToolEvents.Emit("ended")
}
