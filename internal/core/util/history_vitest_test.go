// 会话写入原子性、sessions.json 防抖合并、旗标与 fork 的 parity 测试。
// 来源：core/util/history.vitest.ts
package util

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupHistoryDir(t *testing.T) (*HistoryManager, string, string) {
	t.Helper()
	global := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", global)
	sessionDir := filepath.Join(global, "sessions")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "sessions.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := NewHistoryManager()
	// 清理时停止防抖定时器并落盘，避免定时器在后续用例里按新目录重放旧数据。
	t.Cleanup(func() { h.FlushSessionsList() })
	return h, global, sessionDir
}

func testAtomicSession(id string, turns int) map[string]any {
	history := make([]any, 0, turns)
	for i := 0; i < turns; i++ {
		history = append(history, map[string]any{
			"message":      map[string]any{"role": "user", "content": fmt.Sprintf("turn %d", i)},
			"contextItems": []any{},
		})
	}
	cwd, _ := os.Getwd()
	return map[string]any{
		"sessionId":          id,
		"title":              "Atomic save",
		"workspaceDirectory": cwd,
		"history":            history,
	}
}

func historySessionWritePath(sessionDir string, session map[string]any) string {
	return filepath.Join(sessionDir, fmt.Sprintf("%v.json", session["sessionId"]))
}

func withFailingHistoryWrite(t *testing.T, match string, fail func() bool) *int {
	t.Helper()
	writes := 0
	old := historyWriteFile
	historyWriteFile = func(path, contents string) error {
		writes++
		if strings.Contains(path, match) && (fail == nil || fail()) {
			return errors.New("no space left on device")
		}
		return old(path, contents)
	}
	t.Cleanup(func() { historyWriteFile = old })
	return &writes
}

func TestHistoryWritesWholeFileAndLeavesNoTempFile(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	session := testAtomicSession(fmt.Sprintf("atomic-%d-1", time.Now().UnixNano()), 1)
	if err := h.SaveFields(session); err != nil {
		t.Fatal(err)
	}
	file := historySessionWritePath(sessionDir, session)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if history, _ := parsed["history"].([]any); len(history) != 1 {
		t.Fatalf("history len = %d, want 1", len(history))
	}
	entries, _ := os.ReadDir(sessionDir)
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("unexpected temp file %s", entry.Name())
		}
	}
}

func TestHistoryKeepsPreviousConversationWhenWriteDies(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	first := testAtomicSession(fmt.Sprintf("atomic-%d-1", time.Now().UnixNano()), 1)
	if err := h.SaveFields(first); err != nil {
		t.Fatal(err)
	}
	file := historySessionWritePath(sessionDir, first)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	writes := withFailingHistoryWrite(t, ".json", nil)
	changed := map[string]any{}
	for k, v := range first {
		changed[k] = v
	}
	history := first["history"].([]any)
	changed["history"] = append(append([]any{}, history...), history...)
	if err := h.SaveFields(changed); err == nil {
		t.Fatal("expected save to fail")
	}
	if *writes == 0 {
		t.Fatal("expected a write attempt")
	}
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("conversation changed after failed save: %s", after)
	}
}

func TestHistoryPersistsOptionalFieldsInOrderedFile(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	session := testAtomicSession(fmt.Sprintf("atomic-%d-3", time.Now().UnixNano()), 3)
	session["goal"] = "Ship the release"
	session["outputStyle"] = "plugin:terse"
	session["parentSessionId"] = "parent-1"
	session["subagentType"] = "Explore"
	session["delegationDepth"] = 2
	if err := h.SaveFields(session); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(historySessionWritePath(sessionDir, session))
	if err != nil {
		t.Fatal(err)
	}
	var written map[string]any
	if err := json.Unmarshal(raw, &written); err != nil {
		t.Fatal(err)
	}
	checks := map[string]string{
		"goal":            "Ship the release",
		"outputStyle":     "plugin:terse",
		"parentSessionId": "parent-1",
		"subagentType":    "Explore",
	}
	for key, want := range checks {
		if got, _ := written[key].(string); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got, _ := written["delegationDepth"].(float64); got != 2 {
		t.Errorf("delegationDepth = %v, want 2", written["delegationDepth"])
	}
	// 固定字段顺序：sessionId、title、workspaceDirectory、history 开头。
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if _, err := decoder.Token(); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, fmt.Sprint(token))
		var skip json.RawMessage
		if err := decoder.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	if len(keys) < 4 || keys[0] != "sessionId" || keys[1] != "title" || keys[2] != "workspaceDirectory" || keys[3] != "history" {
		t.Fatalf("leading keys = %v", keys)
	}
}

func TestHistoryDebouncesIndexWritesButFlushesBeforeListing(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	h.FlushSessionsList()
	indexPath := filepath.Join(sessionDir, "sessions.json")
	before, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	session := testAtomicSession(fmt.Sprintf("atomic-%d-4", time.Now().UnixNano()), 4)
	if err := h.SaveFields(session); err != nil {
		t.Fatal(err)
	}
	renamed := map[string]any{}
	for k, v := range session {
		renamed[k] = v
	}
	renamed["title"] = "Renamed"
	if err := h.SaveFields(renamed); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(historySessionWritePath(sessionDir, session)); err != nil {
		t.Fatal("session file should be written synchronously")
	}
	mid, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(mid) != string(before) {
		t.Fatalf("sessions.json should not be written before flush: %s", mid)
	}
	listed := h.List(ListHistoryOptions{})
	found := false
	for _, entry := range listed {
		if entry.SessionID == session["sessionId"] {
			found = true
			if entry.Title != "Renamed" {
				t.Fatalf("title = %q, want Renamed", entry.Title)
			}
		}
	}
	if !found {
		t.Fatal("session not listed after flush")
	}
	after, _ := os.ReadFile(indexPath)
	if !strings.Contains(string(after), "Renamed") {
		t.Fatalf("sessions.json missing Renamed: %s", after)
	}
}

func TestHistoryMergesIntoOnDiskIndex(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	h.FlushSessionsList()
	session := testAtomicSession(fmt.Sprintf("atomic-%d-5", time.Now().UnixNano()), 5)
	if err := h.SaveFields(session); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(sessionDir, "sessions.json")
	cwd, _ := os.Getwd()
	external := map[string]any{
		"sessionId":          "external-process-session",
		"title":              "From another window",
		"dateCreated":        "1",
		"workspaceDirectory": cwd,
		"messageCount":       2,
	}
	raw, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk []any
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	onDisk = append(onDisk, external)
	encoded, _ := json.Marshal(onDisk)
	if err := os.WriteFile(indexPath, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	h.FlushSessionsList()

	mergedRaw, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	var merged []map[string]any
	if err := json.Unmarshal(mergedRaw, &merged); err != nil {
		t.Fatal(err)
	}
	foundExternal := false
	foundSession := false
	for _, entry := range merged {
		if entry["sessionId"] == "external-process-session" {
			foundExternal = true
			if entry["title"] != "From another window" || entry["messageCount"] != float64(2) {
				t.Fatalf("external row changed: %v", entry)
			}
		}
		if entry["sessionId"] == session["sessionId"] {
			foundSession = true
			if entry["title"] != session["title"] {
				t.Fatalf("session title = %v", entry["title"])
			}
		}
	}
	if !foundExternal || !foundSession {
		t.Fatalf("merged rows missing: external=%v session=%v", foundExternal, foundSession)
	}
	if _, err := os.Stat(indexPath + ".lock"); err == nil {
		t.Fatal("lock file should be released after merge")
	}
}

func TestHistoryMirrorsParentSubagentAndModel(t *testing.T) {
	h, _, _ := setupHistoryDir(t)
	session := testAtomicSession(fmt.Sprintf("atomic-%d-4", time.Now().UnixNano()), 4)
	session["parentSessionId"] = "parent-9"
	session["subagentType"] = "Explore"
	session["chatModelTitle"] = "DeepSeek Flash"
	if err := h.SaveFields(session); err != nil {
		t.Fatal(err)
	}
	var meta *coreMeta
	for _, entry := range h.List(ListHistoryOptions{}) {
		if entry.SessionID == session["sessionId"] {
			e := entry
			meta = &coreMeta{e.ParentSessionID, e.SubagentType, e.ChatModelTitle}
		}
	}
	if meta == nil {
		t.Fatal("saved session not listed")
	}
	if meta.parent != "parent-9" || meta.subagent != "Explore" || meta.model == nil || *meta.model != "DeepSeek Flash" {
		t.Fatalf("metadata mismatch: %+v", meta)
	}
	if !h.Exists(fmt.Sprint(session["sessionId"])) {
		t.Fatal("Exists should be true")
	}
	if h.Exists("no-such-session") {
		t.Fatal("Exists should be false")
	}

	cleared := map[string]any{}
	for k, v := range session {
		cleared[k] = v
	}
	cleared["parentSessionId"] = nil
	cleared["subagentType"] = nil
	if err := h.SaveFields(cleared); err != nil {
		t.Fatal(err)
	}
	for _, entry := range h.List(ListHistoryOptions{}) {
		if entry.SessionID == session["sessionId"] {
			if entry.ParentSessionID != "" || entry.SubagentType != "" {
				t.Fatalf("mirrored fields not cleared: %+v", entry)
			}
		}
	}
}

type coreMeta struct {
	parent   string
	subagent string
	model    *string
}

func TestHistoryKeepsPersistedFieldsPartialSaveDoesNotCarry(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	full := testAtomicSession(fmt.Sprintf("atomic-%d-4", time.Now().UnixNano()), 4)
	full["goal"] = "Ship the release"
	full["outputStyle"] = "plugin:terse"
	full["promptProfile"] = "debug"
	full["parentSessionId"] = "parent-1"
	full["subagentType"] = "Explore"
	full["delegationDepth"] = 2
	full["pendingSubagentMessages"] = []any{"queued"}
	full["activeTeam"] = "roster-a"
	full["usage"] = map[string]any{"totalCost": 1.25, "inputTokens": 10, "outputTokens": 5}
	full["goalState"] = map[string]any{"objective": "Ship the release", "status": "active"}
	if err := h.SaveFields(full); err != nil {
		t.Fatal(err)
	}
	partial := map[string]any{
		"sessionId":          full["sessionId"],
		"title":              "Renamed by the GUI",
		"workspaceDirectory": full["workspaceDirectory"],
		"history":            full["history"],
		"mode":               "agent",
		"chatModelTitle":     "Some Model",
		"goal":               "Ship the release",
	}
	if err := h.SaveFields(partial); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(historySessionWritePath(sessionDir, full))
	if err != nil {
		t.Fatal(err)
	}
	var written map[string]any
	if err := json.Unmarshal(raw, &written); err != nil {
		t.Fatal(err)
	}
	if written["title"] != "Renamed by the GUI" {
		t.Fatalf("title = %v", written["title"])
	}
	if written["parentSessionId"] != "parent-1" || written["outputStyle"] != "plugin:terse" ||
		written["promptProfile"] != "debug" || written["subagentType"] != "Explore" ||
		written["activeTeam"] != "roster-a" || written["goal"] != "Ship the release" {
		t.Fatalf("optional fields lost: %v", written)
	}
	if written["delegationDepth"] != float64(2) {
		t.Fatalf("delegationDepth = %v", written["delegationDepth"])
	}
	usage, _ := written["usage"].(map[string]any)
	if usage == nil || usage["totalCost"] != 1.25 {
		t.Fatalf("usage = %v", written["usage"])
	}
	queued, _ := written["pendingSubagentMessages"].([]any)
	if len(queued) != 1 || queued[0] != "queued" {
		t.Fatalf("pendingSubagentMessages = %v", written["pendingSubagentMessages"])
	}
	goalState, _ := written["goalState"].(map[string]any)
	if goalState == nil || goalState["objective"] != "Ship the release" {
		t.Fatalf("goalState = %v", written["goalState"])
	}
}

func TestHistoryClearsFieldOnlyWhenExplicitlyNil(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	session := testAtomicSession(fmt.Sprintf("atomic-%d-5", time.Now().UnixNano()), 5)
	session["goal"] = "Ship the release"
	if err := h.SaveFields(session); err != nil {
		t.Fatal(err)
	}
	withoutGoal := map[string]any{}
	for k, v := range session {
		if k != "goal" {
			withoutGoal[k] = v
		}
	}
	if err := h.SaveFields(withoutGoal); err != nil {
		t.Fatal(err)
	}
	file := historySessionWritePath(sessionDir, session)
	raw, _ := os.ReadFile(file)
	var written map[string]any
	if err := json.Unmarshal(raw, &written); err != nil {
		t.Fatal(err)
	}
	if written["goal"] != "Ship the release" {
		t.Fatalf("goal = %v, want preserved", written["goal"])
	}
	cleared := map[string]any{}
	for k, v := range session {
		cleared[k] = v
	}
	cleared["goal"] = nil
	if err := h.SaveFields(cleared); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(file)
	written = map[string]any{}
	if err := json.Unmarshal(raw, &written); err != nil {
		t.Fatal(err)
	}
	if _, exists := written["goal"]; exists {
		t.Fatalf("goal should be removed, got %v", written["goal"])
	}
}

func railSession(id, title string) map[string]any {
	cwd, _ := os.Getwd()
	return map[string]any{
		"sessionId":          id,
		"title":              title,
		"workspaceDirectory": cwd,
		"history": []any{
			map[string]any{"message": map[string]any{"role": "user", "content": "hello"}},
		},
	}
}

func testBoolPtr(v bool) *bool { return &v }

func TestHistoryRailFlagsAndFork(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)

	t.Run("persists pinned/archived/unread across saves", func(t *testing.T) {
		if err := h.SaveFields(railSession("flags-test", "Flags")); err != nil {
			t.Fatal(err)
		}
		updated, err := h.SetFlags("flags-test", SessionFlags{Pinned: testBoolPtr(true), Archived: testBoolPtr(true), Unread: testBoolPtr(true)})
		if err != nil {
			t.Fatal(err)
		}
		if !updated.Pinned || !updated.Archived || !updated.Unread {
			t.Fatalf("updated flags = %+v", updated)
		}
		if err := h.SaveFields(railSession("flags-test", "Flags renamed")); err != nil {
			t.Fatal(err)
		}
		var listed *coreMetaFlags
		for _, entry := range h.List(ListHistoryOptions{}) {
			if entry.SessionID == "flags-test" {
				listed = &coreMetaFlags{entry.Title, entry.Pinned, entry.Archived}
			}
		}
		if listed == nil || listed.title != "Flags renamed" || !listed.pinned || !listed.archived {
			t.Fatalf("listed = %+v", listed)
		}
		if _, err := h.SetFlags("flags-test", SessionFlags{Archived: testBoolPtr(false), Unread: testBoolPtr(false)}); err != nil {
			t.Fatal(err)
		}
		for _, entry := range h.List(ListHistoryOptions{}) {
			if entry.SessionID == "flags-test" {
				if entry.Archived || !entry.Pinned {
					t.Fatalf("cleared flags wrong: %+v", entry)
				}
			}
		}
		if err := h.Delete("flags-test"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("throws for unknown sessions", func(t *testing.T) {
		if _, err := h.SetFlags("nope", SessionFlags{Pinned: testBoolPtr(true)}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("SetFlags error = %v", err)
		}
		if _, err := h.Fork("nope"); err == nil || !strings.Contains(err.Error(), "does not exist") {
			t.Fatalf("Fork error = %v", err)
		}
	})

	t.Run("forks into a new session with original untouched", func(t *testing.T) {
		if err := h.SaveFields(railSession("fork-source", "Original")); err != nil {
			t.Fatal(err)
		}
		forked, err := h.Fork("fork-source")
		if err != nil {
			t.Fatal(err)
		}
		if forked.SessionID == "fork-source" || forked.Title != "Original (fork)" || forked.ParentSessionID != "" {
			t.Fatalf("forked = %+v", forked)
		}
		loadedFork, err := h.Load(forked.SessionID)
		if err != nil {
			t.Fatal(err)
		}
		if len(loadedFork.History) != 1 {
			t.Fatalf("forked history len = %d", len(loadedFork.History))
		}
		loadedOriginal, err := h.Load("fork-source")
		if err != nil {
			t.Fatal(err)
		}
		if loadedOriginal.Title != "Original" {
			t.Fatalf("original title = %q", loadedOriginal.Title)
		}
		if err := h.Delete("fork-source"); err != nil {
			t.Fatal(err)
		}
		if err := h.Delete(forked.SessionID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("lists without throwing when pending index flush cannot write", func(t *testing.T) {
		session := testAtomicSession(fmt.Sprintf("flush-fail-%d", time.Now().UnixNano()), 1)
		if err := h.SaveFields(session); err != nil {
			t.Fatal(err)
		}
		h.FlushSessionsList()
		old := historyWriteFile
		historyWriteFile = func(path, contents string) error {
			if strings.Contains(path, "sessions.json") {
				return errors.New("disk full")
			}
			return old(path, contents)
		}
		defer func() { historyWriteFile = old }()
		changed := map[string]any{}
		for k, v := range session {
			changed[k] = v
		}
		changed["title"] = "Pending"
		if err := h.SaveFields(changed); err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("List panicked: %v", r)
				}
			}()
			h.List(ListHistoryOptions{})
		}()
		historyWriteFile = old
		h.FlushSessionsList()
	})

	t.Run("fork does not inherit usage or queued delegation state", func(t *testing.T) {
		session := railSession("fork-usage", "Spent")
		session["usage"] = map[string]any{"totalCost": 12.5, "promptTokens": 1000, "completionTokens": 500}
		session["pendingSubagentMessages"] = []any{"queued for the original"}
		session["goalState"] = map[string]any{"iteration": 3}
		if err := h.SaveFields(session); err != nil {
			t.Fatal(err)
		}
		forked, err := h.Fork("fork-usage")
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := h.Load(forked.SessionID)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Usage != nil || len(loaded.PendingSubagentMessages) != 0 || loaded.GoalState != nil {
			t.Fatalf("fork inherited state: usage=%v pending=%v goal=%v", loaded.Usage, loaded.PendingSubagentMessages, loaded.GoalState)
		}
		original, err := h.Load("fork-usage")
		if err != nil {
			t.Fatal(err)
		}
		if original.Usage == nil || original.Usage.TotalCost != 12.5 {
			t.Fatalf("original usage = %v", original.Usage)
		}
		if err := h.Delete("fork-usage"); err != nil {
			t.Fatal(err)
		}
		if err := h.Delete(forked.SessionID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("fork refuses corrupt original", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(sessionDir, "fork-corrupt.json"), []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Fork("fork-corrupt"); err == nil || !strings.Contains(err.Error(), "corrupt") {
			t.Fatalf("Fork error = %v", err)
		}
		_ = os.Remove(filepath.Join(sessionDir, "fork-corrupt.json"))
	})

	t.Run("index updates wait for the cross-process sessions lock", func(t *testing.T) {
		if err := h.SaveFields(railSession("lock-test", "Locked")); err != nil {
			t.Fatal(err)
		}
		lockPath := filepath.Join(sessionDir, "sessions.json.lock")
		if err := os.WriteFile(lockPath, []byte("999999:abandoned"), 0o644); err != nil {
			t.Fatal(err)
		}
		longAgo := time.Now().Add(-time.Minute)
		if err := os.Chtimes(lockPath, longAgo, longAgo); err != nil {
			t.Fatal(err)
		}
		updated, err := h.SetFlags("lock-test", SessionFlags{Pinned: testBoolPtr(true)})
		if err != nil {
			t.Fatal(err)
		}
		if !updated.Pinned {
			t.Fatal("pinned = false, want true")
		}
		if _, err := os.Stat(lockPath); err == nil {
			t.Fatal("stale lock should be gone")
		}
		if err := h.Delete("lock-test"); err != nil {
			t.Fatal(err)
		}
	})
}

type coreMetaFlags struct {
	title    string
	pinned   bool
	archived bool
}
