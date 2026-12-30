// 调试输出格式化：会话摘要、断点、栈帧、作用域、变量树与运行结果。
//
// 来源：core/dap/format.ts
package dap

import (
	"fmt"
	"strings"
)

// FormatLocation 格式化暂停位置；没有文件时返回 false。
func FormatLocation(summary DebugSessionSummary) (string, bool) {
	if summary.Location == nil || summary.Location.File == "" {
		return "", false
	}
	location := summary.Location
	column := ""
	if location.Column != nil {
		column = fmt.Sprintf(":%d", *location.Column)
	}
	fn := ""
	if location.FunctionName != "" {
		fn = " in " + location.FunctionName
	}
	line := 0
	if location.Line != nil {
		line = *location.Line
	}
	return fmt.Sprintf("%s:%d%s%s", location.File, line, column, fn), true
}

// FormatSummary 输出会话摘要。
func FormatSummary(summary DebugSessionSummary) string {
	lines := []string{fmt.Sprintf("session %s: %s", summary.ID, summary.Status)}
	lines = append(lines, fmt.Sprintf("  adapter: %s", summary.Adapter))
	if summary.Program != "" {
		lines = append(lines, fmt.Sprintf("  program: %s", summary.Program))
	}
	lines = append(lines, fmt.Sprintf("  cwd: %s", summary.Cwd))
	if location, ok := FormatLocation(summary); ok {
		lines = append(lines, fmt.Sprintf("  location: %s", location))
	}
	if summary.StopReason != "" {
		lines = append(lines, fmt.Sprintf("  reason: %s", summary.StopReason))
	}
	if summary.ExitCode != nil {
		lines = append(lines, fmt.Sprintf("  exit code: %d", *summary.ExitCode))
	}
	lines = append(lines, fmt.Sprintf("  %s", FormatBreakpointCounts(summary.Breakpoints)))
	if summary.OutputBytes > 0 {
		lines = append(lines, fmt.Sprintf("  output: %d bytes", summary.OutputBytes))
	}
	return strings.Join(lines, "\n")
}

// FormatBreakpointCounts 输出断点统计文本。
func FormatBreakpointCounts(breakpoints []DebugBreakpoint) string {
	if len(breakpoints) == 0 {
		return "breakpoints: none"
	}
	verified := 0
	for _, entry := range breakpoints {
		if entry.Verified {
			verified++
		}
	}
	pending := len(breakpoints) - verified
	detail := fmt.Sprintf(" (%d verified)", verified)
	if pending > 0 {
		detail = fmt.Sprintf(" (%d verified, %d pending)", verified, pending)
	}
	return fmt.Sprintf("breakpoints: %d%s", len(breakpoints), detail)
}

// FormatBreakpoints 输出断点列表。
func FormatBreakpoints(breakpoints []DebugBreakpoint, file ...string) string {
	header := "Breakpoints:"
	if len(file) > 0 && file[0] != "" {
		header = fmt.Sprintf("Breakpoints for %s:", file[0])
	}
	if len(breakpoints) == 0 {
		return header + "\n(none)"
	}
	lines := make([]string, 0, len(breakpoints))
	for _, entry := range breakpoints {
		status := "pending"
		if entry.Verified {
			status = "verified"
		}
		line := fmt.Sprintf("  line %d: %s", entry.Line, status)
		if entry.Condition != "" {
			line += fmt.Sprintf(" if %s", entry.Condition)
		}
		if entry.Message != "" {
			line += fmt.Sprintf(" (%s)", entry.Message)
		}
		lines = append(lines, line)
	}
	return strings.Join(append([]string{header}, lines...), "\n")
}

// FormatStackFrames 输出栈帧列表。
func FormatStackFrames(frames []DapStackFrame) string {
	if len(frames) == 0 {
		return "Stack trace:\n(empty)"
	}
	lines := make([]string, 0, len(frames))
	for _, frame := range frames {
		file := "<unknown>"
		if frame.Source != nil && frame.Source.Path != "" {
			file = frame.Source.Path
		}
		lines = append(lines, fmt.Sprintf("  #%d %s @ %s:%d:%d", frame.ID, frame.Name, file, frame.Line, frame.Column))
	}
	return strings.Join(append([]string{"Stack trace:"}, lines...), "\n")
}

// FormatScopes 输出作用域列表。
func FormatScopes(scopes []DapScope) string {
	if len(scopes) == 0 {
		return "Scopes:\n(none)"
	}
	lines := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		expensive := ""
		if scope.Expensive != nil && *scope.Expensive {
			expensive = " (expensive)"
		}
		lines = append(lines, fmt.Sprintf("  %s: ref=%d%s", scope.Name, scope.VariablesReference, expensive))
	}
	return strings.Join(append([]string{"Scopes:"}, lines...), "\n")
}

// FormatVariableNodes 输出变量树；indent 为缩进前缀。
func FormatVariableNodes(nodes []DebugVariableNode, indent ...string) string {
	prefix := ""
	if len(indent) > 0 {
		prefix = indent[0]
	}
	if len(nodes) == 0 {
		return prefix + "(none)"
	}
	lines := make([]string, 0)
	for _, node := range nodes {
		typeText := ""
		if node.Type != "" {
			typeText = fmt.Sprintf(" (%s)", node.Type)
		}
		ref := ""
		if node.Reference > 0 {
			ref = fmt.Sprintf(" [ref=%d]", node.Reference)
		}
		lines = append(lines, fmt.Sprintf("%s%s = %s%s%s", prefix, node.Name, node.Value, typeText, ref))
		if len(node.Children) > 0 {
			lines = append(lines, FormatVariableNodes(node.Children, prefix+"  "))
		}
	}
	return strings.Join(lines, "\n")
}

// FormatThreads 输出线程列表。
func FormatThreads(threads []DapThread) string {
	if len(threads) == 0 {
		return "Threads:\n(none)"
	}
	lines := make([]string, 0, len(threads))
	for _, thread := range threads {
		lines = append(lines, fmt.Sprintf("  %d: %s", thread.ID, thread.Name))
	}
	return strings.Join(append([]string{"Threads:"}, lines...), "\n")
}

// FormatEvaluation 输出求值结果。
func FormatEvaluation(evaluation DapEvaluateResponse) string {
	if evaluation.Type != "" {
		return fmt.Sprintf("Result: %s (%s)", evaluation.Result, evaluation.Type)
	}
	return fmt.Sprintf("Result: %s", evaluation.Result)
}

// FormatOutcome 描述 continue / step 的结果。
func FormatOutcome(outcome DebugRunOutcome, verb string, timeoutMs int) string {
	if outcome.TimedOut {
		return fmt.Sprintf("%s: still running after %dms (no stop event yet).", verb, timeoutMs)
	}
	switch outcome.State {
	case "stopped":
		location, ok := FormatLocation(outcome.Summary)
		reason := ""
		if outcome.Summary.StopReason != "" {
			reason = fmt.Sprintf(" (%s)", outcome.Summary.StopReason)
		}
		at := ""
		if ok {
			at = " at " + location
		}
		return fmt.Sprintf("%s: stopped%s%s", verb, reason, at)
	case "exited":
		if outcome.Summary.ExitCode != nil {
			return fmt.Sprintf("%s: program exited with code %d", verb, *outcome.Summary.ExitCode)
		}
		return fmt.Sprintf("%s: program exited", verb)
	default:
		return fmt.Sprintf("%s: debug session terminated", verb)
	}
}

// FormatSessionList 输出会话列表。
func FormatSessionList(summaries []DebugSessionSummary) string {
	if len(summaries) == 0 {
		return "No debug session."
	}
	parts := make([]string, 0, len(summaries))
	for _, summary := range summaries {
		parts = append(parts, FormatSummary(summary))
	}
	return strings.Join(parts, "\n\n")
}

// SessionLister 是 /debug 状态所需的最小接口。
type SessionLister interface {
	ListSessions() []DebugSessionSummary
}

// FormatDebugStatus 输出一行可读的调试状态。
func FormatDebugStatus(manager SessionLister) string {
	return FormatSessionList(manager.ListSessions())
}
