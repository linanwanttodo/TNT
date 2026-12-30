// processToolCallDelta 的测试：累积参数文本并在每次参数增量到达时回调累计 JSON。
//
// 来源：core/stream/toolCallDelta.vitest.ts
package stream

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestProcessToolCallDeltaReportsEachFragmentWithAccumulatedJSON(t *testing.T) {
	index := 0
	toolCalls := map[string]*tools.ToolCall{}
	indexToID := map[int]string{}
	deltas := []ToolCallDelta{}

	ProcessToolCallDelta(apis.ChatCompletionMessageToolCall{
		Index: &index,
		ID:    "call-1",
		Function: apis.ToolCallFunction{
			Name:      "Write",
			Arguments: `{"filepath":"a.ts"`,
		},
	}, toolCalls, indexToID, nil)
	ProcessToolCallDelta(apis.ChatCompletionMessageToolCall{
		Index: &index,
		Function: apis.ToolCallFunction{
			Arguments: `,"content":"hi"}`,
		},
	}, toolCalls, indexToID, nil)

	if got := toolCalls["call-1"].ArgumentsStr; got != `{"filepath":"a.ts","content":"hi"}` {
		t.Fatalf("argumentsStr = %q, want %q", got, `{"filepath":"a.ts","content":"hi"}`)
	}
	if len(deltas) != 0 {
		t.Fatalf("deltas = %v, want empty", deltas)
	}

	callbacks := &StreamCallbacks{
		OnToolCallDelta: func(delta ToolCallDelta) {
			deltas = append(deltas, delta)
		},
	}
	ProcessToolCallDelta(apis.ChatCompletionMessageToolCall{
		Index: &index,
		ID:    "call-2",
		Function: apis.ToolCallFunction{
			Name:      "Edit",
			Arguments: `{"file_path":"a.ts"`,
		},
	}, toolCalls, indexToID, callbacks)
	ProcessToolCallDelta(apis.ChatCompletionMessageToolCall{
		Index: &index,
		Function: apis.ToolCallFunction{
			Arguments: `,"old_string":"x"}`,
		},
	}, toolCalls, indexToID, callbacks)

	want := []ToolCallDelta{
		{
			ToolCallID:   "call-2",
			ToolName:     "Edit",
			ArgumentsStr: `{"file_path":"a.ts"`,
			Fragment:     `{"file_path":"a.ts"`,
		},
		{
			ToolCallID:   "call-2",
			ToolName:     "Edit",
			ArgumentsStr: `{"file_path":"a.ts","old_string":"x"}`,
			Fragment:     `,"old_string":"x"}`,
		},
	}
	if !reflect.DeepEqual(deltas, want) {
		t.Fatalf("deltas = %#v, want %#v", deltas, want)
	}
}

func TestProcessToolCallDeltaCallbackWithEmptyArguments(t *testing.T) {
	index := 0
	deltas := []ToolCallDelta{}
	ProcessToolCallDelta(apis.ChatCompletionMessageToolCall{
		Index: &index,
		ID:    "call-1",
		Function: apis.ToolCallFunction{
			Name:      "Read",
			Arguments: "{}",
		},
	}, map[string]*tools.ToolCall{}, map[int]string{}, &StreamCallbacks{
		OnToolCallDelta: func(delta ToolCallDelta) {
			deltas = append(deltas, delta)
		},
	})
	if len(deltas) != 1 {
		t.Fatalf("len(deltas) = %d, want 1", len(deltas))
	}
	if deltas[0].ArgumentsStr != "{}" {
		t.Fatalf("argumentsStr = %q, want %q", deltas[0].ArgumentsStr, "{}")
	}
}
