// ACP session/update 映射的单元测试，逐条对应 updateMapping.vitest.ts。
package acp

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/protocol"
)

func obj(pairs ...any) map[string]any {
	out := make(map[string]any, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out[pairs[i].(string)] = pairs[i+1]
	}
	return out
}

func list(items ...any) []any { return items }

func TestMapSessionUpdateCarriesMidEditSegments(t *testing.T) {
	mapped := MapSessionUpdate(obj(
		"sessionUpdate", "tool_call_update",
		"toolCallId", "edit-1",
		"name", "Write",
		"status", "in_progress",
		"content", list(obj("type", "diff", "path", "/w/a.ts", "oldText", "a", "newText", "ab")),
		"_meta", obj("tnt", obj("edit", obj(
			"editId", "edit-1",
			"path", "/w/a.ts",
			"phase", "segment",
			"tool", "Write",
			"seq", 7,
		))),
	), nil)
	if len(mapped.Events) != 1 {
		t.Fatalf("events len = %d", len(mapped.Events))
	}
	event := mapped.Events[0]
	if event.Type != "tool.updated" || event.ToolCallID != "edit-1" || event.ToolName != "Write" || event.Status != protocol.ToolStatusCalling {
		t.Fatalf("event = %+v", event)
	}
	if event.Edit == nil {
		t.Fatalf("edit missing")
	}
	edit := event.Edit
	if edit.EditID != "edit-1" || edit.Path != "/w/a.ts" || edit.Phase != "segment" || edit.ToolName != "Write" {
		t.Fatalf("edit = %+v", edit)
	}
	if edit.OldText == nil || *edit.OldText != "a" || edit.NewText != "ab" {
		t.Fatalf("edit text = %+v", edit)
	}
	if edit.Seq == nil || *edit.Seq != 7 {
		t.Fatalf("edit seq = %v", edit.Seq)
	}
}

func TestMapSessionUpdateAgentMessageText(t *testing.T) {
	mapped := MapSessionUpdate(obj("sessionUpdate", "agent_message_chunk", "content", obj("type", "text", "text", "hello")), nil)
	if len(mapped.Events) != 1 || mapped.Events[0].Type != "content.delta" || mapped.Events[0].Delta != "hello" {
		t.Fatalf("events = %+v", mapped.Events)
	}
}

func TestMapSessionUpdateNonTextBlockNotice(t *testing.T) {
	mapped := MapSessionUpdate(obj(
		"sessionUpdate", "agent_message_chunk",
		"content", obj("type", "image", "data", "…", "mimeType", "image/png"),
	), nil)
	if len(mapped.Events) != 1 || mapped.Events[0].Type != "notice" || !strings.Contains(mapped.Events[0].Message, "image") {
		t.Fatalf("events = %+v", mapped.Events)
	}
}

func TestMapSessionUpdateThoughtChunk(t *testing.T) {
	mapped := MapSessionUpdate(obj("sessionUpdate", "agent_thought_chunk", "content", obj("type", "text", "text", "thinking")), nil)
	if len(mapped.Events) != 1 || mapped.Events[0].Type != "reasoning.delta" || mapped.Events[0].Delta != "thinking" {
		t.Fatalf("events = %+v", mapped.Events)
	}
}

func TestMapSessionUpdateIgnoresUserMessageChunk(t *testing.T) {
	mapped := MapSessionUpdate(obj("sessionUpdate", "user_message_chunk", "content", obj("type", "text", "text", "hi")), nil)
	if len(mapped.Events) != 0 {
		t.Fatalf("events = %+v", mapped.Events)
	}
}

func TestMapSessionUpdateToolCall(t *testing.T) {
	mapped := MapSessionUpdate(obj(
		"sessionUpdate", "tool_call",
		"toolCallId", "tc1",
		"title", "Read file",
		"name", "Read",
		"rawInput", obj("path", "a.ts"),
	), nil)
	if len(mapped.Events) != 1 {
		t.Fatalf("events = %+v", mapped.Events)
	}
	event := mapped.Events[0]
	if event.Type != "tool.started" || event.ToolCallID != "tc1" || event.ToolName != "Read" {
		t.Fatalf("event = %+v", event)
	}
	args, ok := event.Args.(map[string]any)
	if !ok || args["path"] != "a.ts" {
		t.Fatalf("args = %#v", event.Args)
	}
}

func TestMapSessionUpdateAlreadyCompletedToolCall(t *testing.T) {
	mapped := MapSessionUpdate(obj(
		"sessionUpdate", "tool_call",
		"toolCallId", "tc1",
		"title", "Read file",
		"status", "completed",
		"content", list(obj("type", "content", "content", obj("type", "text", "text", "body"))),
	), nil)
	if len(mapped.Events) != 2 || mapped.Events[0].Type != "tool.started" || mapped.Events[1].Type != "tool.finished" {
		t.Fatalf("events = %+v", mapped.Events)
	}
	if mapped.Events[1].Status != protocol.ToolStatusDone || mapped.Events[1].Result != "body" {
		t.Fatalf("finished = %+v", mapped.Events[1])
	}
}

func TestMapSessionUpdateToolCallUpdateProgressStatuses(t *testing.T) {
	cases := []struct {
		status string
		mapped protocol.ToolStatusName
	}{
		{"pending", protocol.ToolStatusGenerated},
		{"in_progress", protocol.ToolStatusCalling},
	}
	for _, tc := range cases {
		mapped := MapSessionUpdate(obj("sessionUpdate", "tool_call_update", "toolCallId", "tc1", "status", tc.status), map[string]string{"tc1": "Read"})
		if len(mapped.Events) != 1 {
			t.Fatalf("%s events = %+v", tc.status, mapped.Events)
		}
		event := mapped.Events[0]
		if event.Type != "tool.updated" || event.ToolCallID != "tc1" || event.ToolName != "Read" || event.Status != tc.mapped {
			t.Fatalf("%s event = %+v", tc.status, event)
		}
	}
}

func TestMapSessionUpdateToolCallUpdateFinishedStatuses(t *testing.T) {
	cases := []struct {
		status string
		mapped protocol.ToolStatusName
	}{
		{"completed", protocol.ToolStatusDone},
		{"failed", protocol.ToolStatusErrored},
	}
	for _, tc := range cases {
		mapped := MapSessionUpdate(obj(
			"sessionUpdate", "tool_call_update",
			"toolCallId", "tc1",
			"title", "Edit",
			"status", tc.status,
			"content", list(obj("type", "diff", "path", "a.ts", "oldText", "old", "newText", "new")),
		), nil)
		if len(mapped.Events) != 1 {
			t.Fatalf("%s events = %+v", tc.status, mapped.Events)
		}
		event := mapped.Events[0]
		if event.Type != "tool.finished" || event.Status != tc.mapped || event.ToolName != "Edit" {
			t.Fatalf("%s event = %+v", tc.status, event)
		}
		for _, needle := range []string{"a.ts", "old", "new"} {
			if !strings.Contains(event.Result, needle) {
				t.Fatalf("%s result %q missing %q", tc.status, event.Result, needle)
			}
		}
	}
}

func TestMapSessionUpdateFallsBackToRawOutput(t *testing.T) {
	mapped := MapSessionUpdate(obj(
		"sessionUpdate", "tool_call_update",
		"toolCallId", "tc1",
		"status", "completed",
		"rawOutput", obj("ok", true),
	), nil)
	if len(mapped.Events) != 1 || !strings.Contains(mapped.Events[0].Result, `"ok": true`) {
		t.Fatalf("events = %+v", mapped.Events)
	}
}

func TestMapSessionUpdateUnknownToolStatus(t *testing.T) {
	mapped := MapSessionUpdate(obj(
		"sessionUpdate", "tool_call_update",
		"toolCallId", "tc1",
		"status", "exploded",
	), nil)
	if len(mapped.Events) != 2 {
		t.Fatalf("events = %+v", mapped.Events)
	}
	if mapped.Events[0].Type != "notice" || mapped.Events[1].Type != "tool.updated" || mapped.Events[1].Status != protocol.ToolStatusCalling {
		t.Fatalf("events = %+v", mapped.Events)
	}
}

func TestMapSessionUpdatePlan(t *testing.T) {
	mapped := MapSessionUpdate(obj(
		"sessionUpdate", "plan",
		"entries", list(
			obj("content", "step one", "priority", "high", "status", "completed"),
			obj("content", "step two", "priority", "low", "status", "in_progress"),
			obj("content", "step three", "priority", "medium", "status", "pending"),
		),
	), nil)
	if len(mapped.Events) != 2 || mapped.Events[0].Type != "tool.started" || mapped.Events[1].Type != "tool.finished" {
		t.Fatalf("events = %+v", mapped.Events)
	}
	if mapped.Events[0].ToolCallID != ACPPlanToolCallID || mapped.Events[0].ToolName != "Plan" {
		t.Fatalf("started = %+v", mapped.Events[0])
	}
	result := mapped.Events[1].Result
	for _, needle := range []string{"[x] step one", "[~] step two", "[ ] step three"} {
		if !strings.Contains(result, needle) {
			t.Fatalf("result %q missing %q", result, needle)
		}
	}
}

func TestMapSessionUpdateConfigOptionUpdate(t *testing.T) {
	mapped := MapSessionUpdate(obj(
		"sessionUpdate", "config_option_update",
		"configOptions", list(obj(
			"type", "select",
			"id", "model",
			"name", "Model",
			"category", "model",
			"currentValue", "a",
			"options", list(obj("value", "a", "name", "A")),
		)),
	), nil)
	if len(mapped.Events) != 0 {
		t.Fatalf("events = %+v", mapped.Events)
	}
	if len(mapped.ConfigOptions) != 1 || mapped.ConfigOptions[0].ID != "model" {
		t.Fatalf("configOptions = %+v", mapped.ConfigOptions)
	}
}

func TestMapSessionUpdateCurrentModeUpdate(t *testing.T) {
	mapped := MapSessionUpdate(obj("sessionUpdate", "current_mode_update", "currentModeId", "plan"), nil)
	if len(mapped.Events) != 0 || mapped.CurrentModeID != "plan" {
		t.Fatalf("mapped = %+v", mapped)
	}
}

func TestMapSessionUpdateSummaries(t *testing.T) {
	commands := MapSessionUpdate(obj(
		"sessionUpdate", "available_commands_update",
		"availableCommands", list(obj("name", "compact", "description", "Compact")),
	), nil).Events
	if len(commands) != 1 || commands[0].Type != "notice" || !strings.Contains(commands[0].Message, "/compact") {
		t.Fatalf("commands = %+v", commands)
	}

	usage := MapSessionUpdate(obj(
		"sessionUpdate", "usage_update",
		"used", 10, "size", 100,
		"cost", obj("amount", 0.5, "currency", "USD"),
	), nil).Events
	if len(usage) != 1 || !strings.Contains(usage[0].Message, "10/100") {
		t.Fatalf("usage = %+v", usage)
	}

	info := MapSessionUpdate(obj("sessionUpdate", "session_info_update", "title", "My session"), nil).Events
	if len(info) != 1 || !strings.Contains(info[0].Message, "My session") {
		t.Fatalf("info = %+v", info)
	}

	noticeEvent := MapSessionUpdate(obj(
		"sessionUpdate", "notice",
		"severity", "warning",
		"title", "Heads up",
		"description", "details",
	), nil).Events
	if len(noticeEvent) != 1 || !strings.Contains(noticeEvent[0].Message, "[warning] Heads up: details") {
		t.Fatalf("notice = %+v", noticeEvent)
	}
}

func TestMapSessionUpdateCompaction(t *testing.T) {
	started := MapSessionUpdate(obj(
		"sessionUpdate", "compaction_update",
		"compactionId", "c1",
		"status", "in_progress",
	), nil).Events
	if len(started) != 1 || started[0].Type != "compaction.started" {
		t.Fatalf("started = %+v", started)
	}

	done := MapSessionUpdate(obj(
		"sessionUpdate", "compaction_update",
		"compactionId", "c1",
		"status", "completed",
		"summary", list(obj("type", "text", "text", "we did things")),
	), nil).Events
	if len(done) != 2 || done[0].Type != "compaction.finished" || done[1].Type != "notice" || !strings.Contains(done[1].Message, "we did things") {
		t.Fatalf("done = %+v", done)
	}

	chunk := MapSessionUpdate(obj(
		"sessionUpdate", "compaction_summary_chunk",
		"compactionId", "c1",
		"content", obj("type", "text", "text", "partial"),
	), nil).Events
	if len(chunk) != 1 || !strings.Contains(chunk[0].Message, "partial") {
		t.Fatalf("chunk = %+v", chunk)
	}
}

func TestMapSessionUpdateUnknownType(t *testing.T) {
	mapped := MapSessionUpdate(obj("sessionUpdate", "teleport"), nil)
	if len(mapped.Events) != 1 || mapped.Events[0].Type != "notice" || !strings.Contains(mapped.Events[0].Message, "teleport") {
		t.Fatalf("events = %+v", mapped.Events)
	}
}

func TestMapSessionUpdateMalformed(t *testing.T) {
	if mapped := MapSessionUpdate(nil, nil); len(mapped.Events) != 1 || mapped.Events[0].Type != "notice" {
		t.Fatalf("nil update = %+v", mapped.Events)
	}
	if mapped := MapSessionUpdate(map[string]any{}, nil); len(mapped.Events) != 1 || mapped.Events[0].Type != "notice" {
		t.Fatalf("empty update = %+v", mapped.Events)
	}
}

func TestNormalizeConfigOptions(t *testing.T) {
	options := NormalizeConfigOptions(list(
		obj(
			"type", "select",
			"id", "model",
			"name", "Model",
			"category", "model",
			"currentValue", "a",
			"options", list(obj(
				"group", "g1",
				"name", "Group",
				"options", list(obj("value", "a", "name", "A", "description", "first")),
			)),
		),
		obj("type", "boolean", "id", "fast", "name", "Fast", "currentValue", true),
	))
	if len(options) != 2 {
		t.Fatalf("options len = %d", len(options))
	}
	if options[0].Type != "select" || len(options[0].Options) != 1 || options[0].Options[0].Group != "g1" ||
		len(options[0].Options[0].Options) != 1 || options[0].Options[0].Options[0].Value != "a" {
		t.Fatalf("select option = %+v", options[0])
	}
	if options[1].Type != "boolean" || options[1].CurrentValue != true {
		t.Fatalf("boolean option = %+v", options[1])
	}
}

func TestNormalizeConfigOptionsSkipsMalformed(t *testing.T) {
	options := NormalizeConfigOptions(list(
		obj("type", "select", "id", "x"),
		obj("type", "slider", "id", "y", "name", "Y", "currentValue", 3),
		"nope",
		obj("type", "boolean", "id", "ok", "name", "OK", "currentValue", false),
	))
	if len(options) != 1 || options[0].ID != "ok" {
		t.Fatalf("options = %+v", options)
	}
	if got := NormalizeConfigOptions("nope"); len(got) != 0 {
		t.Fatalf("string input = %+v", got)
	}
}

func TestNormalizeModes(t *testing.T) {
	modes := NormalizeModes(obj("currentModeId", "code", "availableModes", list(obj("id", "code", "name", "Code"))))
	if modes == nil || modes.CurrentModeID != "code" || len(modes.AvailableModes) != 1 {
		t.Fatalf("modes = %+v", modes)
	}
	mode := modes.AvailableModes[0]
	if mode.ID != "code" || mode.Name != "Code" || mode.Description != nil {
		t.Fatalf("mode = %+v", mode)
	}
	if NormalizeModes(nil) != nil {
		t.Fatalf("nil modes should be nil")
	}
	if NormalizeModes(obj("availableModes", list())) != nil {
		t.Fatalf("missing current mode should be nil")
	}
}

func TestEditLifecycleMapping(t *testing.T) {
	started := MapSessionUpdate(obj(
		"sessionUpdate", "tool_call",
		"toolCallId", "edit-1",
		"name", "Edit",
		"rawInput", obj("file_path", "a.ts"),
		"_meta", obj("tnt", obj("edit", obj("editId", "edit-1", "path", "a.ts", "phase", "begin"))),
	), nil)
	if len(started.Events) != 1 {
		t.Fatalf("started events = %+v", started.Events)
	}
	startedEdit := started.Events[0].Edit
	if started.Events[0].Type != "tool.started" || startedEdit == nil ||
		startedEdit.EditID != "edit-1" || startedEdit.Path != "a.ts" || startedEdit.Phase != "begin" || startedEdit.ToolName != "Edit" {
		t.Fatalf("started = %+v", started.Events[0])
	}

	finished := MapSessionUpdate(obj(
		"sessionUpdate", "tool_call_update",
		"toolCallId", "edit-1",
		"status", "completed",
		"content", list(
			obj("type", "content", "content", obj("type", "text", "text", "edited")),
			obj("type", "diff", "path", "a.ts", "oldText", "old", "newText", "new"),
		),
		"_meta", obj("tnt", obj("edit", obj("editId", "edit-1", "path", "a.ts", "phase", "end"))),
	), nil)
	if len(finished.Events) != 1 {
		t.Fatalf("finished events = %+v", finished.Events)
	}
	finishedEdit := finished.Events[0].Edit
	if finished.Events[0].Type != "tool.finished" || finishedEdit == nil ||
		finishedEdit.EditID != "edit-1" || finishedEdit.Path != "a.ts" || finishedEdit.Phase != "end" {
		t.Fatalf("finished = %+v", finished.Events[0])
	}
	if finishedEdit.OldText == nil || *finishedEdit.OldText != "old" || finishedEdit.NewText != "new" {
		t.Fatalf("finished edit text = %+v", finishedEdit)
	}
}

func TestToolCallContentToText(t *testing.T) {
	text := ToolCallContentToText(list(
		obj("type", "content", "content", obj("type", "text", "text", "out")),
		obj("type", "diff", "path", "b.ts", "newText", "created"),
		obj("type", "terminal", "terminalId", "t1"),
		obj("type", "mystery"),
	))
	for _, needle := range []string{"out", "Diff: b.ts", "(new file)", "not captured", "mystery"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("text %q missing %q", text, needle)
		}
	}
}
