// handleToolCallBuffer 的行解析行为测试（逐例对齐 TS vitest）。
// 来源：core/tools/systemMessageTools/toolCodeblocks/parseSystemToolCall.vitest.ts
package toolcodeblocks

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	smt "github.com/linanwanttodo/TNT/internal/core/tools/systemmessagetools"
)

func newParseState() *smt.ToolCallParseState {
	return smt.GetInitialToolCallParseState()
}

func requireDelta(t *testing.T, got *core.ToolCallDelta, name, args string, state *smt.ToolCallParseState) {
	t.Helper()
	if got == nil {
		t.Fatalf("expected delta, got nil")
	}
	if got.Type != "function" {
		t.Errorf("delta.Type = %q, want function", got.Type)
	}
	if got.Function == nil {
		t.Fatalf("delta.Function = nil")
	}
	if got.Function.Name != name {
		t.Errorf("delta.Function.Name = %q, want %q", got.Function.Name, name)
	}
	if got.Function.Arguments != args {
		t.Errorf("delta.Function.Arguments = %q, want %q", got.Function.Arguments, args)
	}
	if got.ID == "" {
		t.Errorf("delta.ID is empty, want non-empty string")
	}
	if got.ID != state.ToolCallID {
		t.Errorf("delta.ID = %q, want state.ToolCallID %q", got.ID, state.ToolCallID)
	}
}

func handle(t *testing.T, chunk string, state *smt.ToolCallParseState) *core.ToolCallDelta {
	t.Helper()
	delta, err := HandleToolCallBuffer(chunk, state)
	if err != nil {
		t.Fatalf("HandleToolCallBuffer(%q) unexpected error: %v", chunk, err)
	}
	return delta
}

func TestHandleToolCallBuffer_HandlesInlineToolAndName(t *testing.T) {
	state := newParseState()

	if delta := handle(t, "```tool\ntool_name: my_name", state); delta != nil {
		t.Fatalf("expected nil delta for inline start, got %+v", delta)
	}
	if state.CurrentLineIndex != 1 {
		t.Errorf("CurrentLineIndex = %d, want 1", state.CurrentLineIndex)
	}

	result := handle(t, "\n", state)
	requireDelta(t, result, "my_name", "", state)
	if state.CurrentLineIndex != 2 {
		t.Errorf("CurrentLineIndex = %d, want 2", state.CurrentLineIndex)
	}
}

func TestHandleToolCallBuffer_HandlesToolNameLine(t *testing.T) {
	state := newParseState()
	// Line 0 (```tool) is skipped internally
	state.CurrentLineIndex = 1

	if result := handle(t, "TOOL_NAME: test_tool", state); result != nil {
		t.Fatalf("expected nil delta, got %+v", result)
	}

	newLineResult := handle(t, "\n", state)
	requireDelta(t, newLineResult, "test_tool", "", state)
	if state.CurrentLineIndex != 2 {
		t.Errorf("CurrentLineIndex = %d, want 2", state.CurrentLineIndex)
	}
}

func TestHandleToolCallBuffer_HandlesCaseInsensitiveToolName(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 1

	if result := handle(t, "tool_name: test_tool", state); result != nil {
		t.Fatalf("expected nil delta, got %+v", result)
	}

	newLineResult := handle(t, "\n", state)
	requireDelta(t, newLineResult, "test_tool", "", state)
}

func TestHandleToolCallBuffer_BeginsArgument(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 2

	if result := handle(t, "BEGIN_ARG: test_arg", state); result != nil {
		t.Fatalf("expected nil delta, got %+v", result)
	}
	if !state.IsWithinArgStart {
		t.Errorf("IsWithinArgStart = false, want true")
	}

	newLineResult := handle(t, "\n", state)
	requireDelta(t, newLineResult, "", `{"test_arg":`, state)
	if state.CurrentArgName != "test_arg" {
		t.Errorf("CurrentArgName = %q, want test_arg", state.CurrentArgName)
	}
	if state.IsWithinArgStart {
		t.Errorf("IsWithinArgStart = true, want false")
	}
}

func TestHandleToolCallBuffer_HandlesCaseInsensitiveBeginArg(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 2

	if result := handle(t, "begin_arg: test_arg", state); result != nil {
		t.Fatalf("expected nil delta, got %+v", result)
	}
	if !state.IsWithinArgStart {
		t.Errorf("IsWithinArgStart = false, want true")
	}

	newLineResult := handle(t, "\n", state)
	requireDelta(t, newLineResult, "", `{"test_arg":`, state)
}

func TestHandleToolCallBuffer_CollectsArgValueLines(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 3
	state.CurrentArgName = "test_arg"

	handle(t, "line 1", state)
	if result := handle(t, "\n", state); result != nil {
		t.Fatalf("expected nil delta, got %+v", result)
	}

	handle(t, "line 2", state)
	if result := handle(t, "\n", state); result != nil {
		t.Fatalf("expected nil delta, got %+v", result)
	}

	want := []string{"line 1\n", "line 2\n"}
	if !reflect.DeepEqual(state.CurrentArgChunks, want) {
		t.Errorf("CurrentArgChunks = %#v, want %#v", state.CurrentArgChunks, want)
	}
}

func TestHandleToolCallBuffer_EndsArgumentWithStringValue(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 3
	state.CurrentArgName = "test_arg"
	state.CurrentArgChunks = []string{"string value"}

	if result := handle(t, "END_ARG", state); result != nil {
		t.Fatalf("expected nil delta, got %+v", result)
	}

	newLineResult := handle(t, "\n", state)
	requireDelta(t, newLineResult, "", `"string value"`, state)
	if state.CurrentArgName != "" {
		t.Errorf("CurrentArgName = %q, want empty", state.CurrentArgName)
	}
	if _, ok := state.ProcessedArgNames["test_arg"]; !ok {
		t.Errorf("ProcessedArgNames missing test_arg: %#v", state.ProcessedArgNames)
	}
}

func TestHandleToolCallBuffer_HandlesCaseInsensitiveEndArg(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 3
	state.CurrentArgName = "test_arg"
	state.CurrentArgChunks = []string{"string value"}

	if result := handle(t, "end_arg", state); result != nil {
		t.Fatalf("expected nil delta, got %+v", result)
	}

	newLineResult := handle(t, "\n", state)
	requireDelta(t, newLineResult, "", `"string value"`, state)
}

func TestHandleToolCallBuffer_ParsesJSONValues(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 3
	state.CurrentArgName = "test_arg"
	state.CurrentArgChunks = []string{"123"}

	handle(t, "END_ARG", state)
	newLineResult := handle(t, "\n", state)
	requireDelta(t, newLineResult, "", "123", state)
}

func TestHandleToolCallBuffer_HandlesMultipleArguments(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 2
	state.IsWithinArgStart = true
	state.LineChunks = [][]string{nil, nil, {"BEGIN_ARG: first_arg"}}

	handle(t, "\n", state)
	handle(t, "value1", state)
	handle(t, "\n", state)
	handle(t, "END_ARG", state)
	handle(t, "\n", state)

	if _, ok := state.ProcessedArgNames["first_arg"]; !ok {
		t.Fatalf("ProcessedArgNames missing first_arg: %#v", state.ProcessedArgNames)
	}

	state.IsWithinArgStart = true
	handle(t, "BEGIN_ARG: second_arg", state)
	handle(t, "\n", state)
	handle(t, "value2", state)
	handle(t, "\n", state)
	handle(t, "END_ARG", state)

	newLineResult := handle(t, "\n", state)
	requireDelta(t, newLineResult, "", `"value2"`, state)
	if _, ok := state.ProcessedArgNames["second_arg"]; !ok {
		t.Errorf("ProcessedArgNames missing second_arg: %#v", state.ProcessedArgNames)
	}
}

func TestHandleToolCallBuffer_FinalizesOnCodeFence(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 5
	state.ProcessedArgNames["test_arg"] = struct{}{}

	result := handle(t, "```", state)
	requireDelta(t, result, "", "}", state)
	if !state.Done {
		t.Errorf("Done = false, want true")
	}
}

func TestHandleToolCallBuffer_FinalizesOnNewlineAfterArgs(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 5
	state.ProcessedArgNames["test_arg"] = struct{}{}

	result := handle(t, "\n", state)
	requireDelta(t, result, "", "}", state)
	if !state.Done {
		t.Errorf("Done = false, want true")
	}
}

func TestHandleToolCallBuffer_HandlesJSONArrayArgs(t *testing.T) {
	state := newParseState()
	state.CurrentLineIndex = 3
	state.CurrentArgName = "test_arg"
	state.CurrentArgChunks = []string{
		"[\n",
		"\"------- SEARCH\n",
		"  subtract(number) {\n",
		"    return this;\n",
		"  }\n",
		"=======\n",
		"  subtract(number) {\n",
		"    this -= number\n",
		"    return this;\n",
		"  }\n",
		"+++++++ REPLACE\"\n",
		"]\n",
	}

	handle(t, "END_ARG", state)
	newLineResult := handle(t, "\n", state)
	requireDelta(t, newLineResult, "", `["------- SEARCH\n  subtract(number) {\n    return this;\n  }\n=======\n  subtract(number) {\n    this -= number\n    return this;\n  }\n+++++++ REPLACE"]`, state)
}
