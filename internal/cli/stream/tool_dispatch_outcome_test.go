// 工具派发结果观察者测试：参数、原始输出与未正常结束的原因都交给观察者。
//
// 来源：extensions/cli/src/stream/toolDispatch.outcome.test.ts
package stream_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

type captureOutcome struct {
	called    bool
	toolName  string
	succeeded bool
	err       error
	details   *corestream.ToolOutcomeDetails
}

func (c *captureOutcome) handler(toolName string, succeeded bool, err error, details *corestream.ToolOutcomeDetails) *string {
	c.called = true
	c.toolName = toolName
	c.succeeded = succeeded
	c.err = err
	c.details = details
	return nil
}

func outcomeBashCall(run func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error)) tools.PreprocessedToolCall {
	return tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID: "call-1", Name: "Bash",
			Arguments: map[string]any{"command": "npm test"}, ArgumentsStr: `{"command":"npm test"}`,
		},
		Tool: tools.Tool{Name: "Bash", Run: run},
	}
}

func dispatchOutcomeCall(run func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error)) *captureOutcome {
	capture := &captureOutcome{}
	call := outcomeBashCall(run)
	entries := map[int]corestream.ToolResultWithStatus{}
	corestream.DispatchApprovedCall(corestream.DispatchApprovedCallOptions{
		Ctx: context.Background(), Index: 0, Call: call, EffectiveCall: call,
		PlannedKeys: []string{}, ParallelCount: 1, EntriesByIndex: entries,
		OnToolOutcome: capture.handler,
	})
	return capture
}

func TestDispatchApprovedCallOutcomeDetails(t *testing.T) {
	t.Run("hands the arguments and raw output to the outcome observer", func(t *testing.T) {
		capture := dispatchOutcomeCall(func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return "PASS", nil
		})
		if !capture.called || capture.toolName != "Bash" || !capture.succeeded || capture.err != nil {
			t.Fatalf("capture = %+v", capture)
		}
		details := capture.details
		if details == nil {
			t.Fatal("details = nil")
		}
		if command, _ := details.Arguments["command"].(string); command != "npm test" {
			t.Fatalf("arguments = %#v", details.Arguments)
		}
		if details.Output == nil || *details.Output != "PASS" {
			t.Fatalf("output = %v, want PASS", details.Output)
		}
		if details.Outcome != nil {
			t.Fatalf("outcome = %+v, want nil", details.Outcome)
		}
	})

	t.Run("hands the failed command's text to the outcome observer", func(t *testing.T) {
		runErr := errors.New("Error (exit code 1): the command failed.")
		capture := dispatchOutcomeCall(func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return nil, runErr
		})
		if !capture.called || capture.succeeded || capture.err == nil {
			t.Fatalf("capture = %+v", capture)
		}
		if capture.err.Error() != runErr.Error() {
			t.Fatalf("err = %q, want %q", capture.err.Error(), runErr.Error())
		}
		details := capture.details
		if details == nil || details.Output == nil || *details.Output != runErr.Error() {
			t.Fatalf("details = %+v", details)
		}
		if command, _ := details.Arguments["command"].(string); command != "npm test" {
			t.Fatalf("arguments = %#v", details.Arguments)
		}
	})

	t.Run("hands the outcome of a run that did not finish to the observer", func(t *testing.T) {
		capture := dispatchOutcomeCall(func(_ map[string]any, runCtx *tools.ToolRunContext) (tools.ToolRunResult, error) {
			if runCtx != nil && runCtx.ReportOutcome != nil {
				runCtx.ReportOutcome(tools.ToolRunOutcome{
					Status: "timeout",
					Reason: "the command timed out before it reported a result",
				})
			}
			return "[Command timed out after 180 seconds of no output]", nil
		})
		if !capture.called || !capture.succeeded || capture.err != nil {
			t.Fatalf("capture = %+v", capture)
		}
		details := capture.details
		if details == nil || details.Outcome == nil {
			t.Fatalf("details = %+v", details)
		}
		if details.Outcome.Status != "timeout" || !strings.Contains(details.Outcome.Reason, "timed out") {
			t.Fatalf("outcome = %+v", details.Outcome)
		}
		if details.Output == nil || *details.Output != "[Command timed out after 180 seconds of no output]" {
			t.Fatalf("output = %v", details.Output)
		}
	})
}
