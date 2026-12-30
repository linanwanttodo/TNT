// 流式工具参数累积测试：只在结构闭合时解析一次，字符串里的花括号不算嵌套。
//
// 来源：extensions/cli/src/stream/chunkProcessing.toolArgs.test.ts
package stream

import (
	"reflect"
	"strings"
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// feed 按流式分片喂入一次工具调用的参数片段。
func feedToolArgs(fragments []string) *tools.ToolCall {
	toolCalls := map[string]*tools.ToolCall{}
	indexToID := map[int]string{}
	for position, argumentsText := range fragments {
		index := 0
		delta := apis.ChatCompletionMessageToolCall{
			Index: &index,
			Function: apis.ToolCallFunction{
				Arguments: argumentsText,
			},
		}
		if position == 0 {
			delta.ID = "call_1"
			delta.Function.Name = "Write"
		}
		corestream.ProcessToolCallDelta(delta, toolCalls, indexToID, nil)
	}
	call := toolCalls["call_1"]
	if call == nil {
		panic("the tool call entry was never created")
	}
	return call
}

func TestStreamedToolArguments(t *testing.T) {
	t.Run("parses the accumulated arguments once, when they close", func(t *testing.T) {
		// TS 用 spy 计数 JSON.parse 次数；Go 无法拦截 json.Unmarshal，
		// 改为逐分片断言：闭合前不产生解析结果（只保留原始缓冲），闭合后恰好得到一次解析结果。
		toolCalls := map[string]*tools.ToolCall{}
		indexToID := map[int]string{}
		fragments := []string{`{"file_path":`, `"`, `/tmp/a.txt`, `"}`}
		for position, argumentsText := range fragments {
			index := 0
			delta := apis.ChatCompletionMessageToolCall{
				Index: &index,
				Function: apis.ToolCallFunction{
					Arguments: argumentsText,
				},
			}
			if position == 0 {
				delta.ID = "call_1"
				delta.Function.Name = "Write"
			}
			corestream.ProcessToolCallDelta(delta, toolCalls, indexToID, nil)
			call := toolCalls["call_1"]
			if position < len(fragments)-1 {
				if parsed, ok := call.Arguments.(map[string]any); ok && len(parsed) > 0 {
					t.Fatalf("fragment %d parsed early: %+v", position, parsed)
				}
				continue
			}
			want := map[string]any{"file_path": "/tmp/a.txt"}
			if !reflect.DeepEqual(call.Arguments, want) {
				t.Fatalf("arguments = %+v, want %+v", call.Arguments, want)
			}
		}
	})

	t.Run("keeps braces inside a string value out of the structure", func(t *testing.T) {
		// 值里带有未配对的 `{`：把它算作嵌套会让扫描永远回不到零，最终拿不到参数。
		call := feedToolArgs([]string{`{"pattern":"echo `, `a{`, `"}`})
		want := map[string]any{"pattern": "echo a{"}
		if !reflect.DeepEqual(call.Arguments, want) {
			t.Fatalf("arguments = %+v, want %+v", call.Arguments, want)
		}
	})

	t.Run("parses a single complete fragment", func(t *testing.T) {
		call := feedToolArgs([]string{`{"limit":10}`})
		want := map[string]any{"limit": float64(10)}
		if !reflect.DeepEqual(call.Arguments, want) {
			t.Fatalf("arguments = %+v, want %+v", call.Arguments, want)
		}
	})

	t.Run("keeps the raw buffer so a truncated call still shows where it stopped", func(t *testing.T) {
		call := feedToolArgs([]string{`{"file_path":"/tmp/x"`})
		if !strings.Contains(call.ArgumentsStr, `/tmp/x`) {
			t.Fatalf("argumentsStr = %q, want raw buffer", call.ArgumentsStr)
		}
	})
}
