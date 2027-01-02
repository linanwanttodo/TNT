// 写放大防护：字段级 message-patch、状态同步合并、meta 节流刷新的 parity 测试。
// 来源：extensions/cli/src/session/store.writeAmplification.test.ts
package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func toolState(index int, overrides func(*core.ToolCallState)) core.ToolCallState {
	args := `{"path":"/tmp/file-` + itoa(index) + `.txt"}`
	state := core.ToolCallState{
		ToolCallID: "call-" + itoa(index),
		ToolCall: core.ToolCall{
			ID:   "call-" + itoa(index),
			Type: "function",
			Function: core.ToolCallFunction{
				Name:      "Read",
				Arguments: args,
			},
		},
		Status:     "generated",
		ParsedArgs: map[string]any{"path": "/tmp/file-" + itoa(index) + ".txt"},
	}
	if overrides != nil {
		overrides(&state)
	}
	return state
}

func itoa(value int) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(time.Duration(value).String(), "ns", ""), "s", ""))
}

func assistantWithStates(states []core.ToolCallState) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:        core.ChatMessage{Role: "assistant", Content: "working on it"},
		ContextItems:   []core.ContextItemWithID{},
		ToolCallStates: states,
	}
}

func makeWriteAmpSession(history []core.ChatHistoryItem, overrides func(*core.Session)) core.Session {
	cwd, _ := os.Getwd()
	session := core.Session{
		SessionID:          uuid.NewString(),
		Title:              "Write Amplification",
		WorkspaceDirectory: cwd,
		History:            history,
		Usage: &core.SessionUsage{
			Usage: core.Usage{PromptTokensDetails: &core.PromptTokensDetail{}},
		},
	}
	if overrides != nil {
		overrides(&session)
	}
	return session
}

func transcriptLineRecords(t *testing.T, sessionID string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(coresession.GetTranscriptPath(sessionID))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	records := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("bad transcript line %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

func transcriptByteSize(t *testing.T, sessionID string) int64 {
	t.Helper()
	info, err := os.Stat(coresession.GetTranscriptPath(sessionID))
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func setupWriteAmpTest(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("TNT_TEST", "")
	coresession.SessionStoreSingleton.ClearAll()
	if got := coresession.GetSessionDir(); !strings.HasSuffix(got, filepath.Join(t.TempDir(), "")) && got == "" {
		t.Fatal("session dir empty")
	}
	t.Cleanup(func() {
		coresession.SessionStoreSingleton.ReleaseAll()
		coresession.SessionStoreSingleton.ClearAll()
	})
}

func TestFieldLevelMessagePatches(t *testing.T) {
	store := coresession.SessionStoreSingleton

	t.Run("keeps a 20-call parallel batch within twice its logical size", func(t *testing.T) {
		setupWriteAmpTest(t)
		batchSize := 20
		outputFor := func(index int) string {
			return "result-" + itoa(index) + "-" + strings.Repeat("x", 2000)
		}
		states := make([]core.ToolCallState, batchSize)
		for i := range states {
			states[i] = toolState(i, nil)
		}
		assistant := assistantWithStates(states)
		session := makeWriteAmpSession([]core.ChatHistoryItem{storeUser("run the batch"), assistant}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})

		callingStates := make([]core.ToolCallState, len(states))
		for i, state := range states {
			copyState := state
			copyState.Status = "calling"
			callingStates[i] = copyState
		}
		current := assistant
		current.ToolCallStates = callingStates
		bytesBeforeCalling := transcriptByteSize(t, session.SessionID)
		edited := session
		edited.History = []core.ChatHistoryItem{session.History[0], current}
		store.Sync(edited)
		if got := transcriptByteSize(t, session.SessionID); got != bytesBeforeCalling {
			t.Fatalf("transcript grew %d bytes on calling states", got-bytesBeforeCalling)
		}

		for index := 0; index < batchSize; index++ {
			nextStates := make([]core.ToolCallState, len(current.ToolCallStates))
			copy(nextStates, current.ToolCallStates)
			doneState := nextStates[index]
			doneState.Status = "done"
			doneState.Output = []core.ContextItem{{
				Content:     outputFor(index),
				Name:        "Tool Result",
				Description: "Tool execution result",
			}}
			nextStates[index] = doneState
			current.ToolCallStates = nextStates
			edited = session
			edited.History = []core.ChatHistoryItem{session.History[0], current}
			store.Sync(edited)
		}

		logicalBytes := len("run the batch") + len("working on it")
		for _, state := range states {
			encoded, _ := json.Marshal(state.ToolCall.Function.Arguments)
			logicalBytes += len(encoded)
		}
		for index := 0; index < batchSize; index++ {
			logicalBytes += len(outputFor(index))
		}
		if got := transcriptByteSize(t, session.SessionID); got > int64(logicalBytes*2) {
			t.Fatalf("transcript = %d bytes, want <= %d", got, logicalBytes*2)
		}

		rawBytes, _ := os.ReadFile(coresession.GetTranscriptPath(session.SessionID))
		raw := string(rawBytes)
		if strings.Contains(raw, `"status":"calling"`) {
			t.Fatal("calling status leaked into transcript")
		}
		patches := []map[string]any{}
		for _, record := range transcriptLineRecords(t, session.SessionID) {
			if record["type"] == "message-patch" {
				patches = append(patches, record)
			}
		}
		if len(patches) != batchSize {
			t.Fatalf("message-patches = %d, want %d", len(patches), batchSize)
		}
		for _, patch := range patches {
			if patch["item"] != nil {
				t.Fatalf("patch carries whole item: %+v", patch)
			}
			statePatches, _ := patch["toolCallStatePatches"].([]any)
			if len(statePatches) != 1 {
				t.Fatalf("toolCallStatePatches = %+v", patch["toolCallStatePatches"])
			}
			first, _ := statePatches[0].(map[string]any)
			fields, _ := first["fields"].(map[string]any)
			keys := make([]string, 0, len(fields))
			for key := range fields {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			if len(keys) != 2 || keys[0] != "output" || keys[1] != "status" {
				t.Fatalf("patch fields = %v, want [output status]", keys)
			}
		}

		loaded := coresession.SessionStoreSingleton.Load(session.SessionID)
		if loaded == nil {
			t.Fatal("load = nil")
		}
		loadedStates := loaded.Session.History[1].ToolCallStates
		if len(loadedStates) != batchSize {
			t.Fatalf("loaded states = %d, want %d", len(loadedStates), batchSize)
		}
		for _, state := range loadedStates {
			if state.Status != "done" {
				t.Fatalf("state status = %q, want done", state.Status)
			}
		}
		if len(loadedStates[19].Output) == 0 || loadedStates[19].Output[0].Content != outputFor(19) {
			t.Fatalf("loaded state 19 output = %+v", loadedStates[19].Output)
		}
	})

	t.Run("replays added, removed, reordered states and field removals", func(t *testing.T) {
		setupWriteAmpTest(t)
		assistant := assistantWithStates([]core.ToolCallState{toolState(1, nil), toolState(2, nil), toolState(3, nil)})
		assistant.UserText = "shown to the user"
		session := makeWriteAmpSession([]core.ChatHistoryItem{storeUser("go"), assistant}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})

		state4 := toolState(4, func(s *core.ToolCallState) {
			s.Status = "done"
			s.Output = []core.ContextItem{}
		})
		state1 := toolState(1, func(s *core.ToolCallState) { s.PermissionRequestID = "req-1" })
		updated := assistant
		updated.UserText = ""
		updated.Reasoning = &core.Reasoning{Active: false, Text: "thought", StartAt: 1, EndAt: int64Ptr(2)}
		updated.ToolCallStates = []core.ToolCallState{toolState(3, nil), state4, state1}
		edited := session
		edited.History = []core.ChatHistoryItem{session.History[0], updated}
		store.Sync(edited)
		store.FlushPending(session.SessionID)

		loaded := store.Load(session.SessionID)
		if loaded == nil {
			t.Fatal("load = nil")
		}
		item := loaded.Session.History[1]
		ids := make([]string, len(item.ToolCallStates))
		for i, state := range item.ToolCallStates {
			ids[i] = state.ToolCallID
		}
		if !equalStrings(ids, []string{"call-3", "call-4", "call-1"}) {
			t.Fatalf("state ids = %v", ids)
		}
		if item.ToolCallStates[2].PermissionRequestID != "req-1" {
			t.Fatalf("permissionRequestId = %q", item.ToolCallStates[2].PermissionRequestID)
		}
		if item.UserText != "" {
			t.Fatalf("userText = %q, want empty", item.UserText)
		}
		if item.Reasoning == nil || item.Reasoning.Text != "thought" {
			t.Fatalf("reasoning = %+v", item.Reasoning)
		}
	})

	t.Run("still replays legacy whole-item patches and calling states", func(t *testing.T) {
		setupWriteAmpTest(t)
		sessionID := uuid.NewString()
		if err := os.MkdirAll(coresession.GetSessionRoot(sessionID), 0o755); err != nil {
			t.Fatal(err)
		}
		cwd, _ := os.Getwd()
		legacyItem := map[string]any{
			"message":      map[string]any{"role": "assistant", "content": "old"},
			"contextItems": []any{},
			"toolCallStates": []any{
				map[string]any{
					"toolCallId": "call-1",
					"toolCall": map[string]any{
						"id": "call-1", "type": "function",
						"function": map[string]any{"name": "Read", "arguments": "{}"},
					},
					"status":     "done",
					"parsedArgs": map[string]any{},
					"output":     []any{map[string]any{"content": "legacy result", "name": "Tool Result"}},
				},
				map[string]any{
					"toolCallId": "call-2",
					"toolCall": map[string]any{
						"id": "call-2", "type": "function",
						"function": map[string]any{"name": "Read", "arguments": "{}"},
					},
					"status":     "calling",
					"parsedArgs": map[string]any{},
				},
			},
		}
		records := []map[string]any{
			{"type": "session", "version": 2, "sessionId": sessionID, "createdAt": "2026-01-01T00:00:00.000Z", "cwd": cwd, "title": "Legacy", "source": "cli"},
			{"type": "message", "messageId": "msg-1", "parentId": nil, "timestamp": "2026-01-01T00:00:01.000Z", "item": map[string]any{"message": map[string]any{"role": "user", "content": "hi"}, "contextItems": []any{}}},
			{"type": "message", "messageId": "msg-2", "parentId": "msg-1", "timestamp": "2026-01-01T00:00:02.000Z", "item": map[string]any{"message": map[string]any{"role": "assistant", "content": ""}, "contextItems": []any{}, "toolCallStates": []any{}}},
			{"type": "message-patch", "messageId": "msg-2", "timestamp": "2026-01-01T00:00:03.000Z", "item": legacyItem},
		}
		lines := make([]string, 0, len(records))
		for _, record := range records {
			encoded, _ := json.Marshal(record)
			lines = append(lines, string(encoded))
		}
		if err := os.WriteFile(coresession.GetTranscriptPath(sessionID), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		loaded := coresession.SessionStoreSingleton.Load(sessionID)
		if loaded == nil {
			t.Fatal("load = nil")
		}
		states := loaded.Session.History[1].ToolCallStates
		if len(states) != 2 {
			t.Fatalf("states = %+v", states)
		}
		if states[0].Status != "done" || len(states[0].Output) == 0 || states[0].Output[0].Content != "legacy result" {
			t.Fatalf("state0 = %+v", states[0])
		}
		if states[1].Status != "generated" {
			t.Fatalf("state1 status = %q, want generated", states[1].Status)
		}
		repaired := coresession.RepairDanglingToolCalls(loaded.Session.History)
		repairedState := repaired[1].ToolCallStates[1]
		if repairedState.Status != "errored" || len(repairedState.Output) == 0 || repairedState.Output[0].Content != coresession.InterruptedToolResultContent {
			t.Fatalf("repairedState = %+v", repairedState)
		}
	})

	t.Run("a crash while calling resumes as an interrupted call", func(t *testing.T) {
		setupWriteAmpTest(t)
		assistant := assistantWithStates([]core.ToolCallState{toolState(1, nil)})
		session := makeWriteAmpSession([]core.ChatHistoryItem{storeUser("go"), assistant}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})

		callingState := toolState(1, func(s *core.ToolCallState) { s.Status = "calling" })
		calling := assistant
		calling.ToolCallStates = []core.ToolCallState{callingState}
		edited := session
		edited.History = []core.ChatHistoryItem{session.History[0], calling}
		store.Sync(edited)

		loaded := coresession.SessionStoreSingleton.Load(session.SessionID)
		if loaded == nil || loaded.Session.History[1].ToolCallStates[0].Status != "generated" {
			t.Fatalf("loaded = %+v", loaded)
		}
		repaired := coresession.RepairDanglingToolCalls(loaded.Session.History)
		if got := repaired[1].ToolCallStates[0].Status; got != "errored" {
			t.Fatalf("repaired status = %q, want errored", got)
		}
	})
}

func int64Ptr(value int64) *int64 { return &value }

func waitMs(ms int64) {
	time.Sleep(time.Duration(ms) * time.Millisecond)
}

func TestSyncCoalescing(t *testing.T) {
	store := coresession.SessionStoreSingleton

	t.Run("merges state-only syncs for the debounce window", func(t *testing.T) {
		setupWriteAmpTest(t)
		session := makeWriteAmpSession([]core.ChatHistoryItem{storeUser("hello")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		before := transcriptByteSize(t, session.SessionID)

		first := session
		first.Title = "First rename"
		store.Sync(first)
		waitMs(coresession.StateSyncDebounceMs - 100)
		second := session
		second.Title = "Second rename"
		store.Sync(second)
		waitMs(coresession.StateSyncDebounceMs - 100)
		if got := transcriptByteSize(t, session.SessionID); got != before {
			t.Fatalf("transcript flushed before the debounce window: %d vs %d", got, before)
		}
		deadline := time.Now().Add(time.Duration(coresession.StateSyncDebounceMs*10) * time.Millisecond)
		infos := []map[string]any{}
		for {
			infos = []map[string]any{}
			for _, record := range transcriptLineRecords(t, session.SessionID) {
				if record["type"] == "session-info" {
					infos = append(infos, record)
				}
			}
			if len(infos) >= 2 || time.Now().After(deadline) {
				break
			}
			waitMs(10)
		}
		if len(infos) != 2 {
			t.Fatalf("session-info records = %d, want 2", len(infos))
		}
		if infos[1]["title"] != "Second rename" {
			t.Fatalf("merged title = %v, want Second rename", infos[1]["title"])
		}
		if loaded := store.Load(session.SessionID); loaded == nil || loaded.Session.Title != "Second rename" {
			t.Fatalf("loaded title = %+v", loaded)
		}
	})

	t.Run("a reverted state change cancels the pending write", func(t *testing.T) {
		setupWriteAmpTest(t)
		session := makeWriteAmpSession([]core.ChatHistoryItem{storeUser("hello")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		before := transcriptByteSize(t, session.SessionID)

		changed := session
		changed.Title = "Temporary"
		store.Sync(changed)
		store.Sync(session)
		waitMs(coresession.StateSyncDebounceMs * 2)

		if got := transcriptByteSize(t, session.SessionID); got != before {
			t.Fatalf("transcript changed: %d vs %d", got, before)
		}
	})

	t.Run("tool results append immediately and carry deferred state", func(t *testing.T) {
		setupWriteAmpTest(t)
		assistant := assistantWithStates([]core.ToolCallState{toolState(1, nil)})
		session := makeWriteAmpSession([]core.ChatHistoryItem{storeUser("go"), assistant}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})

		deferred := session
		deferred.Title = "Deferred title"
		store.Sync(deferred)
		done := assistant
		done.ToolCallStates = []core.ToolCallState{toolState(1, func(s *core.ToolCallState) {
			s.Status = "done"
			s.Output = []core.ContextItem{{Content: "result", Name: "Tool Result", Description: "Tool execution result"}}
		})}
		withResult := session
		withResult.Title = "Deferred title"
		withResult.History = []core.ChatHistoryItem{session.History[0], done}
		store.Sync(withResult)

		records := transcriptLineRecords(t, session.SessionID)
		hasPatch := false
		hasInfo := false
		for _, record := range records {
			if record["type"] == "message-patch" {
				statePatches, _ := record["toolCallStatePatches"].([]any)
				for _, raw := range statePatches {
					patch, _ := raw.(map[string]any)
					fields, _ := patch["fields"].(map[string]any)
					if fields != nil && fields["status"] == "done" {
						hasPatch = true
					}
				}
			}
			if record["type"] == "session-info" && record["title"] == "Deferred title" {
				hasInfo = true
			}
		}
		if !hasPatch || !hasInfo {
			t.Fatalf("records missing patch=%v info=%v: %+v", hasPatch, hasInfo, records)
		}

		bytes := transcriptByteSize(t, session.SessionID)
		waitMs(coresession.StateSyncDebounceMs * 2)
		if got := transcriptByteSize(t, session.SessionID); got != bytes {
			t.Fatalf("deferred state wrote after flush: %d vs %d", got, bytes)
		}
	})

	t.Run("flushes deferred state on lease release and on read-back", func(t *testing.T) {
		setupWriteAmpTest(t)
		session := makeWriteAmpSession([]core.ChatHistoryItem{storeUser("hello")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		if err := store.AcquireLease(session.SessionID); err != nil {
			t.Fatal(err)
		}

		changed := session
		changed.Title = "Before switch"
		store.Sync(changed)
		store.ReleaseLease(session.SessionID)
		found := false
		for _, record := range transcriptLineRecords(t, session.SessionID) {
			if record["title"] == "Before switch" {
				found = true
			}
		}
		if !found {
			t.Fatal("deferred title not flushed on lease release")
		}

		changed = session
		changed.Title = "Before read"
		store.Sync(changed)
		if loaded := store.Load(session.SessionID); loaded == nil || loaded.Session.Title != "Before read" {
			t.Fatalf("loaded title = %+v", loaded)
		}
	})

	t.Run("throttles meta.json rewrites and flushes them at the window end", func(t *testing.T) {
		setupWriteAmpTest(t)
		session := makeWriteAmpSession([]core.ChatHistoryItem{storeUser("one")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		metaPath := filepath.Join(coresession.GetSessionRoot(session.SessionID), "meta.json")
		readMeta := func() map[string]any {
			// Windows 上后台定时落盘重命名 meta.json 时，读取可能短暂拿到共享冲突，轮询重试。
			deadline := time.Now().Add(2 * time.Second)
			var raw []byte
			for {
				var err error
				raw, err = os.ReadFile(metaPath)
				if err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal(err)
				}
				waitMs(5)
			}
			var parsed map[string]any
			_ = json.Unmarshal(raw, &parsed)
			return parsed
		}
		if got := readMeta()["entryCount"]; got != float64(1) {
			t.Fatalf("entryCount = %v, want 1", got)
		}

		appended := session
		appended.History = append(append([]core.ChatHistoryItem{}, session.History...), storeUser("two"))
		store.Sync(appended)
		if got := readMeta()["entryCount"]; got != float64(1) {
			t.Fatalf("entryCount inside throttle window = %v, want 1", got)
		}
		// 定时器到点后的落盘受调度影响，轮询等到窗口末尾的那次写入，最多等 15 秒。
		deadline := time.Now().Add(15 * time.Second)
		for readMeta()["entryCount"] != float64(2) {
			if time.Now().After(deadline) {
				t.Fatalf("entryCount after throttle window = %v, want 2", readMeta()["entryCount"])
			}
			waitMs(10)
		}

		loaded := store.Load(session.SessionID)
		if loaded == nil {
			t.Fatal("load = nil")
		}
		next := loaded.Session
		next.History = append(append([]core.ChatHistoryItem{}, next.History...), storeUser("three"))
		store.Sync(next)
		if got := readMeta()["entryCount"]; got != float64(2) {
			t.Fatalf("entryCount before flush = %v, want 2", got)
		}
		if meta := store.GetMeta(session.SessionID); meta == nil || meta.EntryCount != 3 {
			t.Fatalf("getMeta = %+v, want entryCount 3", meta)
		}
		if got := readMeta()["entryCount"]; got != float64(3) {
			t.Fatalf("entryCount after getMeta = %v, want 3", got)
		}
	})
}
