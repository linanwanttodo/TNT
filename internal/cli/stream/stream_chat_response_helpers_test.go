// 工具调用增量合并测试：无 id 的 index 分片自动补 id 并累积参数。
//
// 来源：extensions/cli/src/stream/streamChatResponse.helpers.test.ts
package stream_test

import (
	"testing"

	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestProcessToolCallDeltaCreatesEntryForIdlessIndexDelta(t *testing.T) {
	toolCallsMap := map[string]*stream.ToolCall{}
	indexToIDMap := map[int]string{}
	index := 0
	name := "read_file"
	args := `{"filepath":`
	delta := apis.ChatCompletionMessageToolCall{
		Index: &index,
		Function: apis.ToolCallFunction{
			Name:      name,
			Arguments: args,
		},
	}
	stream.ProcessToolCallDelta(delta, toolCallsMap, indexToIDMap, nil)

	entry := toolCallsMap["call_0"]
	if entry == nil || entry.Name != "read_file" {
		t.Fatalf("entry = %#v", entry)
	}
	if indexToIDMap[0] != "call_0" {
		t.Fatalf("index mapping = %#v", indexToIDMap)
	}
}

func TestProcessToolCallDeltaAccumulatesLaterIdlessFragmentsForSameIndex(t *testing.T) {
	toolCallsMap := map[string]*stream.ToolCall{}
	indexToIDMap := map[int]string{}
	index := 1
	firstArgs := `{"filepath":`
	stream.ProcessToolCallDelta(apis.ChatCompletionMessageToolCall{
		Index:    &index,
		Function: apis.ToolCallFunction{Name: "read_file", Arguments: firstArgs},
	}, toolCallsMap, indexToIDMap, nil)
	secondArgs := `"convex/schema.ts"}`
	stream.ProcessToolCallDelta(apis.ChatCompletionMessageToolCall{
		Index:    &index,
		Function: apis.ToolCallFunction{Arguments: secondArgs},
	}, toolCallsMap, indexToIDMap, nil)

	if len(toolCallsMap) != 1 {
		t.Fatalf("map size = %d, want 1", len(toolCallsMap))
	}
	entry := toolCallsMap["call_1"]
	if entry == nil || entry.Name != "read_file" {
		t.Fatalf("entry = %#v", entry)
	}
	arguments, _ := entry.Arguments.(map[string]any)
	if filepath, _ := arguments["filepath"].(string); filepath != "convex/schema.ts" {
		t.Fatalf("arguments = %#v", entry.Arguments)
	}
	if entry.ArgumentsStr != `{"filepath":"convex/schema.ts"}` {
		t.Fatalf("argumentsStr = %q", entry.ArgumentsStr)
	}
}

func TestProcessToolCallDeltaKeepsProviderIDsUntouched(t *testing.T) {
	toolCallsMap := map[string]*stream.ToolCall{}
	indexToIDMap := map[int]string{}
	index := 0
	stream.ProcessToolCallDelta(apis.ChatCompletionMessageToolCall{
		ID:       "call_abc123",
		Index:    &index,
		Function: apis.ToolCallFunction{Name: "read_file", Arguments: `{"filepath":"x"}`},
	}, toolCallsMap, indexToIDMap, nil)

	if entry := toolCallsMap["call_abc123"]; entry == nil || entry.Name != "read_file" {
		t.Fatalf("entry = %#v", entry)
	}
	if _, exists := toolCallsMap["call_0"]; exists {
		t.Fatal("unexpected synthesized call_0")
	}
	if indexToIDMap[0] != "call_abc123" {
		t.Fatalf("index mapping = %#v", indexToIDMap)
	}
}

func TestProcessToolCallDeltaDropsDeltasWithNeitherIDNorIndex(t *testing.T) {
	toolCallsMap := map[string]*stream.ToolCall{}
	indexToIDMap := map[int]string{}
	stream.ProcessToolCallDelta(apis.ChatCompletionMessageToolCall{
		Function: apis.ToolCallFunction{Name: "x"},
	}, toolCallsMap, indexToIDMap, nil)
	if len(toolCallsMap) != 0 {
		t.Fatalf("map size = %d, want 0", len(toolCallsMap))
	}
}
