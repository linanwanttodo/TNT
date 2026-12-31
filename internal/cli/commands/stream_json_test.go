// stream-json 事件渲染测试：每个回调一个 NDJSON 行与最终 result 行。
//
// 来源：extensions/cli/src/commands/streamJson.test.ts
package commands

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/stream"
)

func collectStreamLines() (*[]string, StreamJsonWriter) {
	lines := []string{}
	return &lines, func(line string) { lines = append(lines, line) }
}

func parseStreamLine(t *testing.T, line string) map[string]any {
	t.Helper()
	var parsed map[string]any
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		t.Fatalf("invalid JSON %q: %v", line, err)
	}
	return parsed
}

func TestStreamJsonCallbacksRenderCompletedContent(t *testing.T) {
	lines, write := collectStreamLines()
	callbacks := CreateStreamJsonCallbacks(write)
	callbacks.OnContentComplete("hello")
	if !reflect.DeepEqual(*lines, []string{"{\"type\":\"assistant\",\"content\":\"hello\"}\n"}) {
		t.Fatalf("lines = %#v", *lines)
	}
}

func TestStreamJsonCallbacksKeepContentWithNewlinesOnOneLine(t *testing.T) {
	lines, write := collectStreamLines()
	CreateStreamJsonCallbacks(write).OnContentComplete("first\nsecond")
	if len(*lines) != 1 {
		t.Fatalf("lines = %d, want 1", len(*lines))
	}
	if !strings.HasSuffix((*lines)[0], "\n") {
		t.Fatalf("line missing newline: %q", (*lines)[0])
	}
	event := parseStreamLine(t, (*lines)[0])
	if event["content"] != "first\nsecond" {
		t.Fatalf("content = %v", event["content"])
	}
}

func TestStreamJsonCallbacksRenderToolStart(t *testing.T) {
	lines, write := collectStreamLines()
	CreateStreamJsonCallbacks(write).OnToolStart("Read", map[string]any{"file_path": "a.ts"}, "")
	event := parseStreamLine(t, (*lines)[0])
	want := map[string]any{
		"type":      "tool-start",
		"tool":      "Read",
		"arguments": map[string]any{"file_path": "a.ts"},
	}
	if !reflect.DeepEqual(event, want) {
		t.Fatalf("event = %#v, want %#v", event, want)
	}
}

func TestStreamJsonCallbacksRenderToolResult(t *testing.T) {
	lines, write := collectStreamLines()
	CreateStreamJsonCallbacks(write).OnToolResult("file body", "Read", "done", "", nil)
	event := parseStreamLine(t, (*lines)[0])
	want := map[string]any{
		"type":   "tool-result",
		"tool":   "Read",
		"status": "done",
		"result": "file body",
	}
	if !reflect.DeepEqual(event, want) {
		t.Fatalf("event = %#v, want %#v", event, want)
	}
}

func TestStreamJsonCallbacksRenderToolErrorWithoutToolName(t *testing.T) {
	lines, write := collectStreamLines()
	CreateStreamJsonCallbacks(write).OnToolError("permission denied", "")
	event := parseStreamLine(t, (*lines)[0])
	if event["type"] != "tool-error" || event["error"] != "permission denied" {
		t.Fatalf("event = %#v", event)
	}
	if _, ok := event["tool"]; ok {
		t.Fatalf("event must omit tool key: %#v", event)
	}
}

func TestStreamJsonCallbacksRenderTurnEndWithNotice(t *testing.T) {
	lines, write := collectStreamLines()
	notice := "cut short"
	CreateStreamJsonCallbacks(write).OnTurnTerminated(loop.TerminationMaxSteps, &stream.TurnTerminatedDetail{Notice: &notice})
	event := parseStreamLine(t, (*lines)[0])
	want := map[string]any{
		"type":   "turn-end",
		"reason": "max_steps",
		"notice": "cut short",
	}
	if !reflect.DeepEqual(event, want) {
		t.Fatalf("event = %#v, want %#v", event, want)
	}
}

func TestStreamJsonCallbacksOmitNoticeOnCleanTurnEnd(t *testing.T) {
	lines, write := collectStreamLines()
	CreateStreamJsonCallbacks(write).OnTurnTerminated(loop.TerminationNoToolCalls, nil)
	event := parseStreamLine(t, (*lines)[0])
	if event["reason"] != "no_tool_calls" {
		t.Fatalf("reason = %v", event["reason"])
	}
	if _, ok := event["notice"]; ok {
		t.Fatalf("event must omit notice: %#v", event)
	}
}

func TestStreamJsonResultLineCarriesContentAndUsage(t *testing.T) {
	usage := core.SessionUsage{
		Usage:            core.Usage{PromptTokens: 120, CompletionTokens: 40},
		TotalCost:        0.0125,
		UnpricedRequests: 2,
	}
	line := StreamJsonResultLine("the answer", usage, ResultMeta{})
	if !strings.HasSuffix(line, "\n") {
		t.Fatalf("line missing newline: %q", line)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	want := map[string]any{
		"type":               "result",
		"subtype":            "success",
		"is_error":           false,
		"duration_ms":        float64(0),
		"num_turns":          float64(0),
		"content":            "the answer",
		"permission_denials": []any{},
		"usage": map[string]any{
			"promptTokens":     float64(120),
			"completionTokens": float64(40),
			"totalCost":        0.0125,
			"unpricedRequests": float64(2),
		},
	}
	if !reflect.DeepEqual(parsed, want) {
		t.Fatalf("parsed = %#v, want %#v", parsed, want)
	}
}

func TestStreamJsonErrorLineReportsFailure(t *testing.T) {
	line := StreamJsonErrorLine("no models were found", ResultMeta{})
	var parsed map[string]any
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	want := map[string]any{
		"type":               "result",
		"subtype":            "error",
		"is_error":           true,
		"duration_ms":        float64(0),
		"num_turns":          float64(0),
		"error":              "no models were found",
		"permission_denials": []any{},
	}
	if !reflect.DeepEqual(parsed, want) {
		t.Fatalf("parsed = %#v, want %#v", parsed, want)
	}
}
