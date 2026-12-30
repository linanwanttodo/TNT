// 控制台测试桩：记录调用次数与参数，替代 TS 的 vi.fn mock。
//
// 来源：core/utils/__mocks__/console.ts
package mocks

import "sync"

var (
	mu sync.Mutex

	logCalls   []any
	errorCalls []any
	infoCalls  []any
	warnCalls  []any
	loggerCall []string
)

// Log 记录一次 log 调用。
func Log(message any, _ ...bool) {
	mu.Lock()
	defer mu.Unlock()
	logCalls = append(logCalls, message)
}

// Error 记录一次 error 调用。
func Error(message any, _ ...bool) {
	mu.Lock()
	defer mu.Unlock()
	errorCalls = append(errorCalls, message)
}

// Info 记录一次 info 调用。
func Info(message any, _ ...bool) {
	mu.Lock()
	defer mu.Unlock()
	infoCalls = append(infoCalls, message)
}

// Warn 记录一次 warn 调用。
func Warn(message any, _ ...bool) {
	mu.Lock()
	defer mu.Unlock()
	warnCalls = append(warnCalls, message)
}

// Reset 清空所有记录。
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	logCalls, errorCalls, infoCalls, warnCalls, loggerCall = nil, nil, nil, nil, nil
}

// Calls 返回某类调用的记录（log/error/info/warn）。
func Calls(kind string) []any {
	mu.Lock()
	defer mu.Unlock()
	switch kind {
	case "log":
		return append([]any{}, logCalls...)
	case "error":
		return append([]any{}, errorCalls...)
	case "info":
		return append([]any{}, infoCalls...)
	case "warn":
		return append([]any{}, warnCalls...)
	}
	return nil
}

// ColoredLoggers 记录带颜色日志调用。
type ColoredLoggers struct{}

// Loggers 是颜色日志桩。
var Loggers ColoredLoggers

func recordColor(name string) {
	mu.Lock()
	defer mu.Unlock()
	loggerCall = append(loggerCall, name)
}

// Success 记录 success。
func (ColoredLoggers) Success(string, ...bool) { recordColor("success") }

// Info 记录 info。
func (ColoredLoggers) Info(string, ...bool) { recordColor("info") }

// Warning 记录 warning。
func (ColoredLoggers) Warning(string, ...bool) { recordColor("warning") }

// Error 记录 error。
func (ColoredLoggers) Error(string, ...bool) { recordColor("error") }

// Debug 记录 debug。
func (ColoredLoggers) Debug(string, ...bool) { recordColor("debug") }

// Command 记录 command。
func (ColoredLoggers) Command(string) { recordColor("command") }

// ColoredCalls 返回颜色日志调用记录。
func ColoredCalls() []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string{}, loggerCall...)
}
