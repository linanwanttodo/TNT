// 无头模式下的安全输出入口：绕开控制台包装层，把有意打印的内容直接写到 stdout/stderr。
// TS 在导入早期改写 console 与 process.stdout.write；Go 没有可改写的全局 console，
// 因此这里保留同样的状态与函数语义，输出直接写向 os.Stdout / os.Stderr。
//
// 来源：extensions/cli/src/startup/init.ts
package startup

import (
	"os"

	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// isHeadlessMode 在包加载时根据进程参数判定一次，对应 TS 的模块级常量。
var isHeadlessMode = coreutils.IsHeadlessMode()

// isHeadlessModeConfigured 由 ConfigureConsoleForHeadless 设置，兼容旧调用点。
var isHeadlessModeConfigured bool

// ConfigureConsoleForHeadless 记录无头模式开关；实际屏蔽已在包初始化阶段决定。
func ConfigureConsoleForHeadless(headless bool) {
	isHeadlessModeConfigured = headless
}

// SafeStdout 输出绕过包装层的消息，用于无头模式下仍需展示的内容。
func SafeStdout(message string) {
	_, _ = os.Stdout.WriteString(message)
}

// SafeStdoutRaw 原样写出字节（ACP 的 NDJSON 走这里），返回底层流的背压信号。
func SafeStdoutRaw(chunk []byte) bool {
	_, err := os.Stdout.Write(chunk)
	return err == nil
}

// SafeStdoutFlush 等待已写入 stdout 的字节刷出。Go 的 os.Stdout 无缓冲，
// 因此这里立即返回，超时语义由调用方兜底。
func SafeStdoutFlush(timeoutMs int) error {
	return nil
}

// SafeStderr 输出绕过包装层的错误消息，保证错误始终可见。
func SafeStderr(message string) {
	_, _ = os.Stderr.WriteString(message)
}

// ResetConsoleOverrides 重置无头状态标记（TS 里主要供测试使用）。
func ResetConsoleOverrides() {
	isHeadlessModeConfigured = false
}
