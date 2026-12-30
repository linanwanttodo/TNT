// 无头运行的超时配置：没有截止时间的运行会永远等 provider，CI 任务会挂住而不是失败。
// 截止时间做成设置而不是常量，因为长时间多工具运行和一句话总结不是同一种任务。
//
// 来源：extensions/cli/src/commands/headlessTimeout.ts
package commands

import (
	"strconv"
	"strings"
	"time"
)

// HEADLESS_DEFAULT_TIMEOUT_SECONDS 是无头运行的默认超时秒数。
const HEADLESS_DEFAULT_TIMEOUT_SECONDS = 300

// ResolveTimeoutSeconds 解析超时秒数：0 表示没有截止时间；
// 不是整数的输入回退默认值，这样打错字仍然有界。
func ResolveTimeoutSeconds(raw *string) int {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return HEADLESS_DEFAULT_TIMEOUT_SECONDS
	}
	parsed, err := parseLeadingInt(strings.TrimSpace(*raw))
	if err != nil || parsed < 0 {
		return HEADLESS_DEFAULT_TIMEOUT_SECONDS
	}
	return parsed
}

// parseLeadingInt 与 JS Number.parseInt(raw, 10) 对齐：忽略尾随非数字字符。
func parseLeadingInt(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	end := 0
	for end < len(trimmed) {
		ch := trimmed[end]
		if end == 0 && (ch == '-' || ch == '+') {
			end++
			continue
		}
		if ch < '0' || ch > '9' {
			break
		}
		end++
	}
	if end == 0 || (end == 1 && (trimmed[0] == '-' || trimmed[0] == '+')) {
		return 0, strconv.ErrSyntax
	}
	return strconv.Atoi(trimmed[:end])
}

// ArmTimeout 在 seconds 秒后调用 onFire 再取消 controller，让调用方能给手里
// 已有的部分答案标注；返回取消函数。seconds 非正时什么都不武装。
func ArmTimeout(cancel func(), seconds int, onFire func()) func() {
	if seconds <= 0 {
		return func() {}
	}
	timer := time.AfterFunc(time.Duration(seconds)*time.Second, func() {
		onFire()
		cancel()
	})
	return func() { timer.Stop() }
}
