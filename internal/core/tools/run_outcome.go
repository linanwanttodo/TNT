// 工具未正常结束时的原因报告 helper。
// 来源：core/tools/runOutcome.ts
package tools

// runOutcomeReasons 是各非正常结束状态对应的可读原因。
var runOutcomeReasons = map[ToolRunStatus]string{
	ToolRunStatusTimeout:    "the command timed out before it reported a result",
	ToolRunStatusAborted:    "the command was stopped before it reported a result",
	ToolRunStatusTerminated: "the command was terminated by a signal",
	ToolRunStatusBackground: "the command was started in the background and has not reported a result yet",
}

// ReportOutcome 告知调用方一次未完成的运行为何结束。
// 超时或被停止的命令仍会返回看似结果的文本，这里报告的是它并未验证任何东西。
func ReportOutcome(ctx *ToolRunContext, status ToolRunStatus) {
	if ctx == nil || ctx.ReportOutcome == nil {
		return
	}
	ctx.ReportOutcome(ToolRunOutcome{Status: status, Reason: runOutcomeReasons[status]})
}

// ReportShellOutcome 报告持久 shell 运行的结束方式。
func ReportShellOutcome(ctx *ToolRunContext, timedOut, aborted bool) {
	if timedOut {
		ReportOutcome(ctx, ToolRunStatusTimeout)
	} else if aborted {
		ReportOutcome(ctx, ToolRunStatusAborted)
	}
}
