// 调试输出格式化测试（翻译自 core/dap/format.vitest.ts）。
//
// 来源：core/dap/format.vitest.ts
package dap

import (
	"strings"
	"testing"
)

func formatTestSummary() DebugSessionSummary {
	line := 12
	column := 5
	return DebugSessionSummary{
		ID:         "debug-1",
		Adapter:    "debugpy",
		Status:     "stopped",
		Cwd:        "/work",
		Program:    "/work/app.py",
		StopReason: "breakpoint",
		Location: &DebugLocation{
			File:         "/work/app.py",
			Line:         &line,
			Column:       &column,
			FunctionName: "compute",
		},
		Breakpoints: []DebugBreakpoint{
			{File: "/work/app.py", Line: 12, Verified: true},
			{File: "/work/app.py", Line: 40, Verified: false, Message: "no code"},
		},
		StartedAt:   0,
		OutputBytes: 10,
	}
}

func containsAll(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Fatalf("expected %q in %q", part, text)
		}
	}
}

func TestFormatSummary(t *testing.T) {
	text := FormatSummary(formatTestSummary())
	containsAll(t, text,
		"session debug-1: stopped",
		"adapter: debugpy",
		"location: /work/app.py:12:5 in compute",
		"reason: breakpoint",
		"breakpoints: 2 (1 verified, 1 pending)",
		"output: 10 bytes",
	)
}

func TestFormatBreakpoints(t *testing.T) {
	summary := formatTestSummary()
	text := FormatBreakpoints(summary.Breakpoints, "/work/app.py")
	containsAll(t, text, "Breakpoints for /work/app.py:", "line 12: verified", "line 40: pending (no code)")
	if !strings.Contains(FormatBreakpoints([]DebugBreakpoint{}, "/x.py"), "(none)") {
		t.Fatal("expected (none)")
	}
}

func TestFormatStackScopesVariables(t *testing.T) {
	stack := FormatStackFrames([]DapStackFrame{{
		ID: 7, Name: "compute", Source: &DapSource{Path: "/work/app.py"}, Line: 12, Column: 5,
	}})
	if !strings.Contains(stack, "#7 compute @ /work/app.py:12:5") {
		t.Fatalf("stack = %q", stack)
	}
	scopes := FormatScopes([]DapScope{{Name: "Locals", VariablesReference: 2000}})
	if !strings.Contains(scopes, "Locals: ref=2000") {
		t.Fatalf("scopes = %q", scopes)
	}
	tree := FormatVariableNodes([]DebugVariableNode{{
		Name: "items", Value: "list", Type: "list", Reference: 2001,
		Children: []DebugVariableNode{{Name: "0", Value: `"a"`, Reference: 0}},
	}})
	containsAll(t, tree, "items = list (list) [ref=2001]", `  0 = "a"`)
}

func TestFormatOutcome(t *testing.T) {
	summary := formatTestSummary()
	stopped := FormatOutcome(DebugRunOutcome{State: "stopped", TimedOut: false, Summary: summary}, "Resumed", 30_000)
	if stopped != "Resumed: stopped (breakpoint) at /work/app.py:12:5 in compute" {
		t.Fatalf("stopped = %q", stopped)
	}
	exitCode := 2
	exitedSummary := summary
	exitedSummary.Status = "exited"
	exitedSummary.ExitCode = &exitCode
	exited := FormatOutcome(DebugRunOutcome{State: "exited", TimedOut: false, Summary: exitedSummary}, "Resumed", 30_000)
	if exited != "Resumed: program exited with code 2" {
		t.Fatalf("exited = %q", exited)
	}
	timedOut := FormatOutcome(DebugRunOutcome{State: "running", TimedOut: true, Summary: summary}, "Resumed", 500)
	if timedOut != "Resumed: still running after 500ms (no stop event yet)." {
		t.Fatalf("timedOut = %q", timedOut)
	}
	terminated := FormatOutcome(DebugRunOutcome{State: "terminated", TimedOut: false, Summary: summary}, "Step over", 30_000)
	if terminated != "Step over: debug session terminated" {
		t.Fatalf("terminated = %q", terminated)
	}
}

func TestFormatEmptyAndEvaluation(t *testing.T) {
	if got := FormatSessionList([]DebugSessionSummary{}); got != "No debug session." {
		t.Fatalf("empty list = %q", got)
	}
	if got := FormatEvaluation(DapEvaluateResponse{Result: "42", Type: "int"}); got != "Result: 42 (int)" {
		t.Fatalf("eval typed = %q", got)
	}
	if got := FormatEvaluation(DapEvaluateResponse{Result: "hi"}); got != "Result: hi" {
		t.Fatalf("eval plain = %q", got)
	}
}
