// ACP 更新映射测试：增量、工具生命周期、编辑元数据与 diff、计划、用量。
//
// 来源：extensions/cli/src/acp/updates.test.ts
package acp

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/protocol"
)

func baseEvent(eventType string) protocol.AgentEvent {
	return protocol.AgentEvent{SessionID: "session-1", TurnID: "turn-1", Seq: 1, Timestamp: 0, Type: eventType}
}

func enabledOptions() UpdateOptions {
	return UpdateOptions{Notices: true, Compaction: true}
}

func TestACPUpdates(t *testing.T) {
	t.Run("maps answer and reasoning deltas to their distinct chunk types", func(t *testing.T) {
		content := eventToUpdateDelta("content.delta", "answer")
		if content["sessionUpdate"] != "agent_message_chunk" {
			t.Fatalf("content update = %+v", content)
		}
		if !reflect.DeepEqual(content["content"], map[string]any{"type": "text", "text": "answer"}) {
			t.Fatalf("content payload = %+v", content["content"])
		}
		reasoning := eventToUpdateDelta("reasoning.delta", "thought")
		if reasoning["sessionUpdate"] != "agent_thought_chunk" {
			t.Fatalf("reasoning update = %+v", reasoning)
		}
		if !reflect.DeepEqual(reasoning["content"], map[string]any{"type": "text", "text": "thought"}) {
			t.Fatalf("reasoning payload = %+v", reasoning["content"])
		}
	})

	t.Run("publishes edit lifecycle metadata and a diff for file edits", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "a.ts")
		if err := os.WriteFile(file, []byte("const a = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		editSnapshots := map[string]*EditSnapshot{}
		options := UpdateOptions{Notices: true, Compaction: true, EditSnapshots: editSnapshots}

		started := EventToUpdate(protocol.AgentEvent{
			Type: "tool.started", SessionID: "session-1", TurnID: "turn-1", Seq: 1,
			ToolName: "Edit", ToolCallID: "edit-1",
			Args: map[string]any{"file_path": file, "old_string": "1", "new_string": "2"},
		}, options)
		if started["sessionUpdate"] != "tool_call" {
			t.Fatalf("started = %+v", started)
		}
		meta := started["_meta"].(map[string]any)["tnt"].(map[string]any)["edit"].(map[string]any)
		if meta["editId"] != "edit-1" || meta["path"] != file || meta["phase"] != "begin" {
			t.Fatalf("started meta = %+v", meta)
		}

		if err := os.WriteFile(file, []byte("const a = 2;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		finished := EventToUpdate(protocol.AgentEvent{
			Type: "tool.finished", SessionID: "session-1", TurnID: "turn-1", Seq: 2,
			ToolName: "Edit", ToolCallID: "edit-1", Status: "done", Result: "edited",
		}, options)
		if finished["sessionUpdate"] != "tool_call_update" {
			t.Fatalf("finished = %+v", finished)
		}
		endMeta := finished["_meta"].(map[string]any)["tnt"].(map[string]any)["edit"].(map[string]any)
		if endMeta["phase"] != "end" {
			t.Fatalf("end meta = %+v", endMeta)
		}
		content, ok := finished["content"].([]any)
		if !ok || len(content) != 2 {
			t.Fatalf("content = %+v", finished["content"])
		}
		if content[0].(map[string]any)["type"] != "content" {
			t.Fatalf("first content = %+v", content[0])
		}
		diff := content[1].(map[string]any)
		if diff["type"] != "diff" || diff["path"] != file || diff["oldText"] != "const a = 1;\n" || diff["newText"] != "const a = 2;\n" {
			t.Fatalf("diff = %+v", diff)
		}
		if len(editSnapshots) != 0 {
			t.Fatalf("editSnapshots should be empty, got %d", len(editSnapshots))
		}
	})

	t.Run("builds a segment update carrying the partial text and edit meta", func(t *testing.T) {
		oldText := "const a = 1;\n"
		update := EditSegmentUpdate(EditSegmentOptions{
			EditID: "edit-1", Path: "/w/a.ts", OldText: &oldText,
			NewText: "const a = 1;\nconst b", ToolName: "Write",
		})
		if update["sessionUpdate"] != "tool_call_update" || update["toolCallId"] != "edit-1" || update["name"] != "Write" || update["status"] != "in_progress" {
			t.Fatalf("update = %+v", update)
		}
		edit := update["_meta"].(map[string]any)["tnt"].(map[string]any)["edit"].(map[string]any)
		if edit["editId"] != "edit-1" || edit["path"] != "/w/a.ts" || edit["phase"] != "segment" || edit["tool"] != "Write" {
			t.Fatalf("edit meta = %+v", edit)
		}
		content := update["content"].([]any)[0].(map[string]any)
		if content["type"] != "diff" || content["oldText"] != oldText || content["newText"] != "const a = 1;\nconst b" {
			t.Fatalf("content = %+v", content)
		}
	})

	t.Run("keeps the same toolCallId from started to finished", func(t *testing.T) {
		started := EventToUpdate(protocol.AgentEvent{
			Type: "tool.started", SessionID: "session-1", TurnID: "turn-1", Seq: 1,
			ToolName: "Read", ToolCallID: "call-7", Args: map[string]any{"filepath": "src/a.ts"},
		}, enabledOptions())
		finished := EventToUpdate(protocol.AgentEvent{
			Type: "tool.finished", SessionID: "session-1", TurnID: "turn-1", Seq: 3,
			ToolName: "Read", ToolCallID: "call-7", Status: "done", Result: "file body",
		}, enabledOptions())
		if started["sessionUpdate"] != "tool_call" || started["toolCallId"] != "call-7" || started["kind"] != "read" || started["status"] != "in_progress" {
			t.Fatalf("started = %+v", started)
		}
		if finished["sessionUpdate"] != "tool_call_update" || finished["toolCallId"] != "call-7" || finished["status"] != "completed" {
			t.Fatalf("finished = %+v", finished)
		}
	})

	t.Run("does not duplicate a tool call for intermediate status events", func(t *testing.T) {
		update := EventToUpdate(protocol.AgentEvent{
			Type: "tool.updated", SessionID: "session-1", TurnID: "turn-1", Seq: 1,
			ToolName: "Read", ToolCallID: "call-7", Status: "calling",
		}, enabledOptions())
		if update != nil {
			t.Fatalf("expected nil, got %+v", update)
		}
	})

	t.Run("turns a Todo result into a complete plan with done entries completed", func(t *testing.T) {
		result := "Added todo #1: ship it\n\ntnt-todo:{\"action\":\"list\",\"todos\":[{\"id\":1,\"text\":\"ship it\",\"done\":true},{\"id\":2,\"text\":\"check it\",\"done\":false}],\"nextId\":3}"
		got := PlanUpdateFromTodoResult(result)
		want := map[string]any{
			"sessionUpdate": "plan",
			"entries": []any{
				map[string]any{"content": "ship it", "priority": "medium", "status": "completed"},
				map[string]any{"content": "check it", "priority": "medium", "status": "pending"},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("plan = %#v, want %#v", got, want)
		}
	})

	t.Run("builds the same plan from replayed Todo entries", func(t *testing.T) {
		got := PlanUpdateFromTodos([]PlanTodo{{Text: "ship it", Done: true}, {Text: "check it", Done: false}})
		want := map[string]any{
			"sessionUpdate": "plan",
			"entries": []any{
				map[string]any{"content": "ship it", "priority": "medium", "status": "completed"},
				map[string]any{"content": "check it", "priority": "medium", "status": "pending"},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("plan = %#v, want %#v", got, want)
		}
	})

	t.Run("clears the plan when the Todo list is empty", func(t *testing.T) {
		got := PlanUpdateFromTodoResult("Cleared todos\n\ntnt-todo:{\"action\":\"clear\",\"todos\":[],\"nextId\":1}")
		want := map[string]any{"sessionUpdate": "plan", "entries": []any{}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("plan = %#v, want %#v", got, want)
		}
	})

	t.Run("ignores results that do not carry a Todo payload", func(t *testing.T) {
		if PlanUpdateFromTodoResult("plain tool output") != nil {
			t.Fatal("expected nil for plain output")
		}
		if PlanUpdateFromTodoResult("tnt-todo:{not json") != nil {
			t.Fatal("expected nil for invalid JSON")
		}
	})

	t.Run("reports context usage with the session cost", func(t *testing.T) {
		got := UsageUpdate(1200, 200_000, 0.04, nil)
		want := map[string]any{
			"sessionUpdate": "usage_update",
			"used":          float64(1200),
			"size":          float64(200_000),
			"cost":          map[string]any{"amount": 0.04, "currency": "USD"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("usage = %#v, want %#v", got, want)
		}
	})

	t.Run("omits a zero cost but keeps the usage figures", func(t *testing.T) {
		got := UsageUpdate(1200, 200_000, 0, nil)
		want := map[string]any{
			"sessionUpdate": "usage_update",
			"used":          float64(1200),
			"size":          float64(200_000),
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("usage = %#v, want %#v", got, want)
		}
	})

	t.Run("attaches cumulative token totals in _meta.tnt.usage", func(t *testing.T) {
		cached := 700.0
		cacheWrite := 50.0
		update := UsageUpdate(1200, 200_000, 0.12, &SessionUsageTotals{
			PromptTokens: 1000, CompletionTokens: 400, TotalCost: 0.12,
			PromptTokensDetails: &PromptTokensDetails{CachedTokens: &cached, CacheWriteTokens: &cacheWrite},
			UnpricedRequests:    1,
		})
		if !reflect.DeepEqual(update["used"], float64(1200)) || !reflect.DeepEqual(update["size"], float64(200_000)) {
			t.Fatalf("usage header = %+v", update)
		}
		if !reflect.DeepEqual(update["cost"], map[string]any{"amount": 0.12, "currency": "USD"}) {
			t.Fatalf("cost = %+v", update["cost"])
		}
		meta := update["_meta"].(map[string]any)["tnt"].(map[string]any)
		if meta["currency"] != "USD" || meta["estimated"] != true {
			t.Fatalf("meta = %+v", meta)
		}
		usage := meta["usage"].(AcpUsagePayload)
		want := AcpUsagePayload{TotalTokens: 1400, InputTokens: 1000, OutputTokens: 400, CachedReadTokens: 700, CachedWriteTokens: 50}
		if usage != want {
			t.Fatalf("usage payload = %+v, want %+v", usage, want)
		}
	})

	t.Run("builds a cumulative ACP usage payload", func(t *testing.T) {
		got := ACPUsagePayload(SessionUsageTotals{PromptTokens: 120, CompletionTokens: 30, TotalCost: 0.01})
		want := AcpUsagePayload{TotalTokens: 150, InputTokens: 120, OutputTokens: 30}
		if got != want {
			t.Fatalf("payload = %+v, want %+v", got, want)
		}
	})

	t.Run("does not invent usage when the context or limit is unknown", func(t *testing.T) {
		if UsageUpdate(0, 200_000, 0.04, nil) != nil {
			t.Fatal("used=0 should be nil")
		}
		if UsageUpdate(1200, 0, 0.04, nil) != nil {
			t.Fatal("size=0 should be nil")
		}
	})

	t.Run("only sends notices and compaction updates the client advertised", func(t *testing.T) {
		notice := baseEvent("notice")
		notice.Message = "heads up"
		compaction := baseEvent("compaction.started")

		gotNotice := EventToUpdate(notice, enabledOptions())
		if gotNotice["sessionUpdate"] != "notice" || gotNotice["title"] != "heads up" {
			t.Fatalf("notice update = %+v", gotNotice)
		}
		if EventToUpdate(notice, UpdateOptions{Notices: false, Compaction: true}) != nil {
			t.Fatal("notice should be nil when not advertised")
		}
		gotCompaction := EventToUpdate(compaction, enabledOptions())
		if gotCompaction["sessionUpdate"] != "compaction_update" || gotCompaction["status"] != "in_progress" {
			t.Fatalf("compaction update = %+v", gotCompaction)
		}
		if EventToUpdate(compaction, UpdateOptions{Notices: true, Compaction: false}) != nil {
			t.Fatal("compaction should be nil when not advertised")
		}
	})
}

func eventToUpdateDelta(eventType, delta string) map[string]any {
	event := baseEvent(eventType)
	event.Delta = delta
	return EventToUpdate(event, enabledOptions())
}

var _ = strings.Contains
