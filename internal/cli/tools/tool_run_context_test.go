// executeToolCall 的运行取消信号：开始前已取消的调用不得启动工具，并返回 Not executed。
// 来源：extensions/cli/src/tools/toolRunContext.test.ts
package tools_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestExecuteToolCallRunSignal(t *testing.T) {
	called := false
	tool := tools.Tool{
		Name:          "Fake",
		DisplayName:   "Fake",
		Description:   "records its run context",
		Parameters:    tools.ToolParametersSchema{Type: "object", Properties: map[string]tools.ParameterSchema{}},
		IsBuiltIn:     true,
		Interruptible: tools.ToolInterruptibilityNever,
		Run: func(args map[string]any, ctx *tools.ToolRunContext) (tools.ToolRunResult, error) {
			called = true
			return "ran", nil
		},
	}
	call := tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{ID: "call-1", Name: "Fake", Arguments: map[string]any{}},
		Tool:     tool,
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := tools.ExecuteToolCall(call, &tools.ExecuteToolCallOptions{
		ParallelToolCallCount: 1,
		Signal:                ctx,
	})
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("tool must not run when the run already gave up")
	}
	if !strings.Contains(tools.ToolResultContent(result), "Not executed") {
		t.Fatalf("result = %v", result)
	}
}
