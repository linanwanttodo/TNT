// 等待当前会话 id 出现：自动保留任务在 chat() 创建或恢复会话之前就已调度，
// 第一次读取几乎总是空，必须等到出现或超时后跳过。
//
// 来源：extensions/cli/src/commands/waitForCurrentSessionId.ts
package commands

import "time"

// WaitForCurrentSessionIDOptions 是等待参数；0 表示使用默认值。
type WaitForCurrentSessionIDOptions struct {
	TimeoutMs  int
	IntervalMs int
}

// WaitForCurrentSessionID 轮询解析器直到返回非空会话 id 或等待超时；超时返回空串。
func WaitForCurrentSessionID(resolve func() string, options ...WaitForCurrentSessionIDOptions) string {
	timeoutMs := 120_000
	intervalMs := 500
	if len(options) > 0 {
		if options[0].TimeoutMs > 0 {
			timeoutMs = options[0].TimeoutMs
		}
		if options[0].IntervalMs > 0 {
			intervalMs = options[0].IntervalMs
		}
	}
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	for {
		if sessionID := resolve(); sessionID != "" {
			return sessionID
		}
		if !time.Now().Before(deadline) {
			return ""
		}
		time.Sleep(time.Duration(intervalMs) * time.Millisecond)
	}
}
