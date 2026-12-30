// interceptSystemToolCalls 的流式拦截行为测试（逐例对齐 TS vitest）。
// 来源：core/tools/systemMessageTools/toolCodeblocks/interceptSystemToolCalls.vitest.ts
package toolcodeblocks

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	smt "github.com/linanwanttodo/TNT/internal/core/tools/systemmessagetools"
)

// interceptHarness 按 TS 异步生成器的节奏依次吐出消息分组，并记录每次 emit。
type interceptHarness struct {
	groups  [][]core.ChatMessage
	emitted [][]core.ChatMessage
	nextIdx int
	onEmit  func(emittedCount int)
}

func (h *interceptHarness) next() ([]core.ChatMessage, *core.PromptLog, bool) {
	if h.nextIdx >= len(h.groups) {
		return nil, nil, true
	}
	group := h.groups[h.nextIdx]
	h.nextIdx++
	return group, nil, false
}

func (h *interceptHarness) emit(messages []core.ChatMessage) {
	h.emitted = append(h.emitted, messages)
	if h.onEmit != nil {
		h.onEmit(len(h.emitted))
	}
}

func runIntercept(groups [][]core.ChatMessage) [][]core.ChatMessage {
	h := &interceptHarness{groups: groups}
	smt.InterceptSystemToolCalls(h.next, context.Background(), NewSystemMessageToolCodeblocksFramework(), h.emit)
	return h.emitted
}

func assistantGroup(content string) []core.ChatMessage {
	return []core.ChatMessage{{Role: "assistant", Content: content}}
}

func assistantTextGroup(text string) []core.ChatMessage {
	return []core.ChatMessage{{Role: "assistant", Content: []core.MessagePart{{Type: "text", Text: text}}}}
}

func requireEmitted(t *testing.T, emitted [][]core.ChatMessage, index int, want []core.ChatMessage) {
	t.Helper()
	if index >= len(emitted) {
		t.Fatalf("len(emitted) = %d, want at least %d", len(emitted), index+1)
	}
	if !reflect.DeepEqual(emitted[index], want) {
		t.Errorf("emitted[%d] = %#v, want %#v", index, emitted[index], want)
	}
}

// toolCallAt 取出第 index 次 emit 的首个工具调用增量。
func toolCallAt(t *testing.T, emitted [][]core.ChatMessage, index int) *core.ToolCallDelta {
	t.Helper()
	if index >= len(emitted) {
		t.Fatalf("len(emitted) = %d, want at least %d", len(emitted), index+1)
	}
	msg := emitted[index][0]
	if len(msg.ToolCalls) == 0 || msg.ToolCalls[0].Function == nil {
		t.Fatalf("emitted[%d] has no tool call: %#v", index, msg)
	}
	return &msg.ToolCalls[0]
}

func TestInterceptSystemToolCalls_PassesThroughNonAssistantMessages(t *testing.T) {
	groups := [][]core.ChatMessage{
		{{Role: "user", Content: "Hello"}},
		{{Role: "system", Content: "System message"}},
	}

	emitted := runIntercept(groups)
	if len(emitted) != 2 {
		t.Fatalf("len(emitted) = %d, want 2", len(emitted))
	}
	requireEmitted(t, emitted, 0, groups[0])
	requireEmitted(t, emitted, 1, groups[1])
}

func TestInterceptSystemToolCalls_PassesThroughAssistantWithExistingToolCalls(t *testing.T) {
	group := []core.ChatMessage{{
		Role:    "assistant",
		Content: "",
		ToolCalls: []core.ToolCallDelta{
			smt.CreateDelta("existing_tool", `{"arg1":"value1"}`, "existing_call_id"),
		},
	}}

	emitted := runIntercept([][]core.ChatMessage{group})
	if len(emitted) != 1 {
		t.Fatalf("len(emitted) = %d, want 1", len(emitted))
	}
	requireEmitted(t, emitted, 0, group)
}

func TestInterceptSystemToolCalls_PassesThroughAssistantWithImageURLs(t *testing.T) {
	group := []core.ChatMessage{{
		Role: "assistant",
		Content: []core.MessagePart{
			{Type: "text", Text: "Here's an image:"},
			{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "https://example.com/image.png"}},
		},
	}}

	emitted := runIntercept([][]core.ChatMessage{group})
	if len(emitted) != 1 {
		t.Fatalf("len(emitted) = %d, want 1", len(emitted))
	}
	requireEmitted(t, emitted, 0, group)
}

func TestInterceptSystemToolCalls_ProcessesStandardToolCallFormat(t *testing.T) {
	groups := [][]core.ChatMessage{
		assistantGroup("I'll help you with that. Let me use a tool:\n"),
		assistantGroup("```tool\n"),
		assistantGroup("TOOL_NAME: test_tool\n"),
		assistantGroup("BEGIN_ARG: arg1\n"),
		assistantGroup("value1\n"),
		assistantGroup("END_ARG\n"),
		assistantGroup("```"),
	}

	emitted := runIntercept(groups)
	if len(emitted) != 6 {
		t.Fatalf("len(emitted) = %d, want 6", len(emitted))
	}
	requireEmitted(t, emitted, 0, assistantTextGroup("I'll help you with that. Let me use a tool:"))
	requireEmitted(t, emitted, 1, assistantTextGroup("\n"))
	if got := toolCallAt(t, emitted, 2).Function.Name; got != "test_tool" {
		t.Errorf("tool name = %q, want %q", got, "test_tool")
	}
	if args := toolCallAt(t, emitted, 3).Function.Arguments; !strings.Contains(args, `{"arg1":`) {
		t.Errorf("arg prefix = %q, want contains %q", args, `{"arg1":`)
	}
	if args := toolCallAt(t, emitted, 4).Function.Arguments; args != `"value1"` {
		t.Errorf("arg value = %q, want %q", args, `"value1"`)
	}
	if args := toolCallAt(t, emitted, 5).Function.Arguments; args != "}" {
		t.Errorf("closing brace = %q, want %q", args, "}")
	}
}

func TestInterceptSystemToolCalls_ProcessesToolNameWithoutCodeblock(t *testing.T) {
	groups := [][]core.ChatMessage{
		assistantGroup("I'll help you with that.\n"),
		assistantGroup("TOOL_NAME: test_tool\n"),
		assistantGroup("BEGIN_ARG: arg1\n"),
		assistantGroup("value1\n"),
		assistantGroup("END_ARG\n"),
	}

	emitted := runIntercept(groups)
	if len(emitted) != 6 {
		t.Fatalf("len(emitted) = %d, want 6", len(emitted))
	}
	requireEmitted(t, emitted, 0, assistantTextGroup("I'll help you with that."))
	requireEmitted(t, emitted, 1, assistantTextGroup("\n"))
	if got := toolCallAt(t, emitted, 2).Function.Name; got != "test_tool" {
		t.Errorf("tool name = %q, want %q", got, "test_tool")
	}
	if args := toolCallAt(t, emitted, 3).Function.Arguments; args != `{"arg1":` {
		t.Errorf("arg prefix = %q, want %q", args, `{"arg1":`)
	}
	if args := toolCallAt(t, emitted, 4).Function.Arguments; args != `"value1"` {
		t.Errorf("arg value = %q, want %q", args, `"value1"`)
	}
	if args := toolCallAt(t, emitted, 5).Function.Arguments; args != "}" {
		t.Errorf("closing brace = %q, want %q", args, "}")
	}
}

func TestInterceptSystemToolCalls_PreservesContentAfterToolCall(t *testing.T) {
	groups := [][]core.ChatMessage{
		assistantGroup("```tool\n"),
		assistantGroup("TOOL_NAME: test_tool\n"),
		assistantGroup("BEGIN_ARG: arg1\n"),
		assistantGroup("value1\n"),
		assistantGroup("END_ARG\n"),
		assistantGroup("```\n"),
		assistantGroup("This content should be preserved"),
	}

	emitted := runIntercept(groups)
	if len(emitted) != 6 {
		t.Fatalf("len(emitted) = %d, want 6", len(emitted))
	}
	// 前 4 次分别对应工具名、参数前缀、参数值、闭合括号。
	if got := toolCallAt(t, emitted, 0).Function.Name; got != "test_tool" {
		t.Errorf("tool name = %q, want %q", got, "test_tool")
	}
	if args := toolCallAt(t, emitted, 3).Function.Arguments; args != "}" {
		t.Errorf("closing brace = %q, want %q", args, "}")
	}
	// "```\n" 的尾部换行在调用结束后作为普通文本吐出。
	requireEmitted(t, emitted, 4, assistantTextGroup("\n"))
	requireEmitted(t, emitted, 5, assistantTextGroup("This content should be preserved"))
}

func TestInterceptSystemToolCalls_ParsesToolCallMidMessageAndPreservesTrailingContent(t *testing.T) {
	groups := [][]core.ChatMessage{
		assistantGroup("Before tool\n```tool\nTOOL_NAME: test_tool\nBEGIN_ARG: arg1\nvalue1\nEND_ARG\n```\nAfter tool"),
	}

	emitted := runIntercept(groups)
	if len(emitted) != 8 {
		t.Fatalf("len(emitted) = %d, want 8", len(emitted))
	}
	requireEmitted(t, emitted, 0, assistantTextGroup("Before tool"))
	requireEmitted(t, emitted, 1, assistantTextGroup("\n"))
	if got := toolCallAt(t, emitted, 2).Function.Name; got != "test_tool" {
		t.Errorf("tool name = %q, want %q", got, "test_tool")
	}
	if args := toolCallAt(t, emitted, 3).Function.Arguments; !strings.Contains(args, `{"arg1":`) {
		t.Errorf("arg prefix = %q, want contains %q", args, `{"arg1":`)
	}
	if args := toolCallAt(t, emitted, 4).Function.Arguments; args != `"value1"` {
		t.Errorf("arg value = %q, want %q", args, `"value1"`)
	}
	if args := toolCallAt(t, emitted, 5).Function.Arguments; args != "}" {
		t.Errorf("closing brace = %q, want %q", args, "}")
	}
	// 闭合 ``` 与 "After tool" 之间的换行是独立分片。
	requireEmitted(t, emitted, 6, assistantTextGroup("\n"))
	requireEmitted(t, emitted, 7, assistantTextGroup("After tool"))
}

func TestInterceptSystemToolCalls_StopsProcessingWhenAborted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := &interceptHarness{
		groups: [][]core.ChatMessage{
			assistantGroup("```tool\n"),
			assistantGroup("TOOL_NAME: test_tool\n"),
			assistantGroup("BEGIN_ARG: arg1\n"),
		},
	}
	// 第一次产出（工具名）后中止，后续消息不再处理。
	h.onEmit = func(emittedCount int) {
		if emittedCount == 1 {
			cancel()
		}
	}

	log := smt.InterceptSystemToolCalls(h.next, ctx, NewSystemMessageToolCodeblocksFramework(), h.emit)
	if log != nil {
		t.Errorf("log = %#v, want nil", log)
	}
	if len(h.emitted) != 1 {
		t.Fatalf("len(emitted) = %d, want 1", len(h.emitted))
	}
	if got := toolCallAt(t, h.emitted, 0).Function.Name; got != "test_tool" {
		t.Errorf("tool name = %q, want %q", got, "test_tool")
	}
}

func TestInterceptSystemToolCalls_HandlesJSONParsingForArgumentValues(t *testing.T) {
	groups := [][]core.ChatMessage{
		assistantGroup("```tool\n"),
		assistantGroup("TOOL_NAME: test_tool\n"),
		assistantGroup("BEGIN_ARG: number_arg\n"),
		assistantGroup("123\n"),
		assistantGroup("END_ARG\n"),
		assistantGroup("BEGIN_ARG: boolean_arg\n"),
		assistantGroup("true\n"),
		assistantGroup("END_ARG\n"),
		assistantGroup("```"),
	}

	emitted := runIntercept(groups)
	if len(emitted) != 6 {
		t.Fatalf("len(emitted) = %d, want 6", len(emitted))
	}
	if args := toolCallAt(t, emitted, 2).Function.Arguments; args != "123" {
		t.Errorf("number arg = %q, want %q", args, "123")
	}
	if args := toolCallAt(t, emitted, 4).Function.Arguments; args != "true" {
		t.Errorf("boolean arg = %q, want %q", args, "true")
	}
}
