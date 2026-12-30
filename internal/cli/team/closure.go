// 文件用途：目标开发流程的六态收口词汇表（agent-discipline.md 8.6）。
// 流程内每份报告的首行以一个状态词收口，下游消费者只读状态词，不读正文。
//
// SPEC-ONLY：词汇表可执行且有测试，但当前尚无运行中的 agent 调用它——
// 流程的报告读取器还没建，PRD 状态也没有持久化。以后加消费者必须有意识：
// 本模块决定报告如何收口，接入会改变团队运行上报的内容而不只是格式。
//
// 来源：extensions/cli/src/team/closure.ts
package team

import (
	"strings"
	"unicode"
)

// ClosureStatus 是报告首行可用的收口状态词。
type ClosureStatus string

const (
	ClosureProgress ClosureStatus = "progress"
	ClosureWaiting  ClosureStatus = "waiting"
	ClosureReady    ClosureStatus = "ready"
	ClosureBlocked  ClosureStatus = "blocked"
	ClosureFailed   ClosureStatus = "failed"
	ClosureDropped  ClosureStatus = "dropped"
)

// ClosureStatuses 固定为设计里的六个状态词，顺序与 TS 一致。
var ClosureStatuses = []ClosureStatus{
	ClosureProgress,
	ClosureWaiting,
	ClosureReady,
	ClosureBlocked,
	ClosureFailed,
	ClosureDropped,
}

// closureStatusWords 是每个状态词及其中文写法；两者都合法地出现在报告首行。
var closureStatusWords = map[ClosureStatus][]string{
	ClosureProgress: {"progress", "进展"},
	ClosureWaiting:  {"waiting", "等待"},
	ClosureReady:    {"ready", "就绪"},
	ClosureBlocked:  {"blocked", "受阻"},
	ClosureFailed:   {"failed", "失败"},
	ClosureDropped:  {"dropped", "无需处理"},
}

// ClosureStatusOf 只从报告首行读收口状态；正文里埋着的状态词不收口，
// 没有状态词的报告等于没有收口，返回空串（对应 TS 的 undefined）。
// 词表按 ClosureStatuses 顺序匹配，任一写法出现在首行即命中该状态。
func ClosureStatusOf(report string) ClosureStatus {
	// JS 的 trimStart 也会去掉 BOM，这里补上。
	trimmed := strings.TrimLeftFunc(report, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\ufeff'
	})
	firstLine := trimmed
	if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
		firstLine = trimmed[:idx]
	}
	for _, status := range ClosureStatuses {
		for _, word := range closureStatusWords[status] {
			if strings.Contains(firstLine, word) {
				return status
			}
		}
	}
	return ""
}

// RequiresChangeRecord 报告该状态是否必须留下 PRD 变更记录。
// dropped 静默收口（不打断用户），变更记录是它唯一的痕迹；其他状态可以
// 单独呈现给用户，没有强制记录。
func RequiresChangeRecord(status ClosureStatus) bool {
	return status == ClosureDropped
}
