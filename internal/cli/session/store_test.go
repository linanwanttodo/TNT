// SessionStore 追加式 transcript、租约、迁移、快照/压缩与子会话保留的 parity 测试。
// 来源：extensions/cli/src/session/store.test.ts
package session

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func newStoreTestEnv(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", root)
	t.Setenv("TNT_TEST", "")
	t.Setenv("TNT_SESSION_SNAPSHOT_EVERY", "")
	t.Setenv("TNT_SESSION_MAX_BYTES", "")
	coresession.SessionStoreSingleton.ClearAll()
	if got := coresession.GetSessionDir(); got != filepath.Join(root, "sessions") {
		t.Fatalf("GetSessionDir = %q, want %q", got, filepath.Join(root, "sessions"))
	}
	t.Cleanup(func() {
		coresession.SessionStoreSingleton.ReleaseAll()
	})
	return root
}

func storeUser(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func storeAssistant(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func storeToolMessage() core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: "assistant", Content: ""},
		ContextItems: []core.ContextItemWithID{},
		ToolCallStates: []core.ToolCallState{{
			ToolCallID: "call-1",
			Status:     "calling",
			Output:     []core.ContextItem{},
		}},
	}
}

func makeStoreSession(history []core.ChatHistoryItem, overrides func(*core.Session)) core.Session {
	cwd, _ := os.Getwd()
	session := core.Session{
		SessionID:          uuid.NewString(),
		Title:              "Test Session",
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

func storeContents(session core.Session) []string {
	out := make([]string, len(session.History))
	for i, item := range session.History {
		out[i] = fmt.Sprint(item.Message.Content)
	}
	return out
}

func mustLoad(t *testing.T, sessionID string) *coresession.LoadedSession {
	t.Helper()
	loaded := coresession.SessionStoreSingleton.Load(sessionID)
	if loaded == nil {
		t.Fatalf("Load(%q) = nil", sessionID)
	}
	return loaded
}

func readTranscriptRaw(t *testing.T, sessionID string) string {
	t.Helper()
	data, err := os.ReadFile(coresession.GetTranscriptPath(sessionID))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeLeaseFile(t *testing.T, sessionID string, pid int, writerID string) string {
	t.Helper()
	lock := coresession.GetSessionLeasePath(sessionID)
	if err := os.MkdirAll(filepath.Dir(lock), 0o700); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"pid":       pid,
		"writerId":  writerID,
		"startedAt": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	})
	if err := os.WriteFile(lock, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	return lock
}

func isLeaseError(err error) bool {
	var typed *coresession.SessionLeaseError
	return errors.As(err, &typed)
}

func TestSessionStore(t *testing.T) {
	store := coresession.SessionStoreSingleton

	t.Run("round-trips a session through an append-only transcript", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("hello"), storeAssistant("hi")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{Source: coresession.SourceACP, PersistEmpty: true})
		loaded := mustLoad(t, session.SessionID)
		if loaded.Origin != "v2" {
			t.Fatalf("origin = %q, want v2", loaded.Origin)
		}
		if got := storeContents(loaded.Session); !equalStrings(got, []string{"hello", "hi"}) {
			t.Fatalf("contents = %v", got)
		}
		if loaded.Meta.Source != coresession.SourceACP || loaded.Meta.Title != "Test Session" {
			t.Fatalf("meta = %+v", loaded.Meta)
		}
		if _, err := os.Stat(coresession.GetTranscriptPath(session.SessionID)); err != nil {
			t.Fatalf("transcript missing: %v", err)
		}
	})

	t.Run("appends new messages without rewriting earlier lines", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("one")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		first := readTranscriptRaw(t, session.SessionID)

		next := session
		next.History = append(append([]core.ChatHistoryItem{}, session.History...), storeAssistant("two"))
		store.Sync(next)

		after := readTranscriptRaw(t, session.SessionID)
		if !strings.HasPrefix(after, first) {
			t.Fatalf("transcript was rewritten:\n%s", after)
		}
		if got := storeContents(mustLoad(t, session.SessionID).Session); !equalStrings(got, []string{"one", "two"}) {
			t.Fatalf("contents = %v", got)
		}
		if meta := store.GetMeta(session.SessionID); meta == nil || meta.EntryCount != 2 {
			t.Fatalf("meta entryCount = %+v, want 2", meta)
		}
	})

	t.Run("records a tool-state change as a patch and projects it on load", func(t *testing.T) {
		newStoreTestEnv(t)
		call := storeToolMessage()
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("run"), call}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})

		updated := call
		updated.ToolCallStates = []core.ToolCallState{{
			ToolCallID: "call-1",
			Status:     "done",
			Output:     []core.ContextItem{{Content: "result", Name: "Tool Result"}},
		}}
		store.Sync(core.Session{
			SessionID:          session.SessionID,
			Title:              session.Title,
			WorkspaceDirectory: session.WorkspaceDirectory,
			Usage:              session.Usage,
			History:            []core.ChatHistoryItem{session.History[0], updated},
		})

		loaded := mustLoad(t, session.SessionID)
		if len(loaded.Session.History) < 2 || len(loaded.Session.History[1].ToolCallStates) == 0 || loaded.Session.History[1].ToolCallStates[0].Status != "done" {
			t.Fatalf("history = %+v", loaded.Session.History)
		}
		raw := readTranscriptRaw(t, session.SessionID)
		if !strings.Contains(raw, `"type":"message-patch"`) {
			t.Fatalf("transcript has no message-patch: %s", raw)
		}
	})

	t.Run("still patches when the update arrived through the transcript's replace", func(t *testing.T) {
		newStoreTestEnv(t)
		call := storeToolMessage()
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("run"), call}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})

		transcript := coresession.NewTranscript()
		transcript.Replace(session.History, "load")
		snapshot := transcript.Snapshot(coresession.SnapshotOptions{})
		updated := snapshot[1]
		updated.ToolCallStates = []core.ToolCallState{{
			ToolCallID: "call-1",
			Status:     "done",
			Output:     []core.ContextItem{{Content: "result", Name: "Tool Result"}},
		}}
		transcript.Replace([]core.ChatHistoryItem{snapshot[0], updated}, "sync")

		store.Sync(core.Session{
			SessionID:          session.SessionID,
			Title:              session.Title,
			WorkspaceDirectory: session.WorkspaceDirectory,
			Usage:              session.Usage,
			History:            transcript.Snapshot(coresession.SnapshotOptions{}),
		})

		raw := readTranscriptRaw(t, session.SessionID)
		if !strings.Contains(raw, `"type":"message-patch"`) {
			t.Fatalf("transcript has no message-patch: %s", raw)
		}
		if strings.Contains(raw, `"type":"snapshot"`) {
			t.Fatalf("transcript rewrote a full snapshot: %s", raw)
		}
		if got := storeContents(mustLoad(t, session.SessionID).Session); !equalStrings(got, []string{"run", ""}) {
			t.Fatalf("contents = %v", got)
		}
	})

	t.Run("rewrites a compaction snapshot and archives the older bodies", func(t *testing.T) {
		newStoreTestEnv(t)
		first := storeUser("one")
		second := storeAssistant("two")
		third := storeUser("three")
		session := makeStoreSession([]core.ChatHistoryItem{first, second, third}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})

		summary := storeUser("summary")
		summary.ConversationSummary = "summary"
		compacted := session
		compacted.History = []core.ChatHistoryItem{summary, third}
		store.Sync(compacted)

		loaded := mustLoad(t, session.SessionID)
		if got := storeContents(loaded.Session); !equalStrings(got, []string{"summary", "three"}) {
			t.Fatalf("contents = %v", got)
		}
		raw := readTranscriptRaw(t, session.SessionID)
		if !strings.Contains(raw, `"type":"snapshot"`) || !strings.Contains(raw, `"content":"summary"`) || !strings.Contains(raw, `"content":"three"`) {
			t.Fatalf("transcript = %s", raw)
		}
		if strings.Contains(raw, `"content":"one"`) || strings.Contains(raw, `"content":"two"`) {
			t.Fatalf("compacted transcript still carries older bodies: %s", raw)
		}
		entries, err := os.ReadDir(coresession.GetSessionRoot(session.SessionID))
		if err != nil {
			t.Fatal(err)
		}
		archived := ""
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".archive.jsonl.gz") {
				data, err := os.ReadFile(filepath.Join(coresession.GetSessionRoot(session.SessionID), entry.Name()))
				if err != nil {
					t.Fatal(err)
				}
				reader, err := gzip.NewReader(strings.NewReader(string(data)))
				if err != nil {
					t.Fatal(err)
				}
				content, err := io.ReadAll(reader)
				_ = reader.Close()
				if err != nil {
					t.Fatal(err)
				}
				archived = string(content)
				break
			}
		}
		if !strings.Contains(archived, `"content":"one"`) || !strings.Contains(archived, `"content":"two"`) {
			t.Fatalf("archive does not keep older bodies: %s", archived)
		}
	})

	t.Run("rewinds to a message and clears to an empty transcript", func(t *testing.T) {
		newStoreTestEnv(t)
		first := storeUser("one")
		second := storeAssistant("two")
		session := makeStoreSession([]core.ChatHistoryItem{first, second}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})

		rewound := session
		rewound.History = []core.ChatHistoryItem{first}
		store.Sync(rewound)
		if got := storeContents(mustLoad(t, session.SessionID).Session); !equalStrings(got, []string{"one"}) {
			t.Fatalf("contents = %v", got)
		}
		cleared := session
		cleared.History = []core.ChatHistoryItem{}
		store.Sync(cleared)
		if got := storeContents(mustLoad(t, session.SessionID).Session); len(got) != 0 {
			t.Fatalf("contents = %v", got)
		}
	})

	t.Run("lists by cwd, hides subagents, and can include empty sessions", func(t *testing.T) {
		newStoreTestEnv(t)
		projectA := makeStoreSession([]core.ChatHistoryItem{storeUser("a")}, func(s *core.Session) { s.WorkspaceDirectory = "/project-a" })
		projectB := makeStoreSession([]core.ChatHistoryItem{storeUser("b")}, func(s *core.Session) { s.WorkspaceDirectory = "/project-b" })
		child := makeStoreSession([]core.ChatHistoryItem{storeUser("child")}, func(s *core.Session) {
			s.WorkspaceDirectory = "/project-a"
			s.ParentSessionID = projectA.SessionID
			s.SubagentType = "Explore"
		})
		empty := makeStoreSession([]core.ChatHistoryItem{}, func(s *core.Session) { s.WorkspaceDirectory = "/project-a" })

		for _, session := range []core.Session{projectA, projectB, child} {
			store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		}
		store.EnsureSession(empty, coresession.EnsureSessionOptions{Source: coresession.SourceACP, PersistEmpty: true})

		projectACwd := "/project-a"
		listed := store.List(coresession.SessionStoreListOptions{Cwd: &projectACwd})
		ids := []string{}
		for _, meta := range listed {
			ids = append(ids, meta.SessionID)
		}
		if len(ids) != 1 || ids[0] != projectA.SessionID {
			t.Fatalf("list cwd ids = %v", ids)
		}
		withEmpty := store.List(coresession.SessionStoreListOptions{Cwd: &projectACwd, IncludeEmpty: true})
		emptyIDs := []string{}
		for _, meta := range withEmpty {
			emptyIDs = append(emptyIDs, meta.SessionID)
		}
		if len(emptyIDs) != 2 {
			t.Fatalf("list includeEmpty = %v", emptyIDs)
		}
		parentID := projectA.SessionID
		children := store.List(coresession.SessionStoreListOptions{ParentSessionID: &parentID, IncludeSubagents: true})
		if len(children) != 1 || children[0].SessionID != child.SessionID {
			t.Fatalf("children = %+v", children)
		}
	})

	t.Run("refuses a live lease and replaces a stale one", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("leased")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		lock := writeLeaseFile(t, session.SessionID, os.Getpid(), "another-process")
		if err := store.AcquireLease(session.SessionID); !isLeaseError(err) {
			t.Fatalf("AcquireLease = %v, want SessionLeaseError", err)
		}

		writeLeaseFile(t, session.SessionID, (1<<31)-1, "dead-process")
		if err := store.AcquireLease(session.SessionID); err != nil {
			t.Fatalf("AcquireLease over stale lease = %v", err)
		}
		store.ReleaseLease(session.SessionID)
		if _, err := os.Stat(lock); err == nil {
			t.Fatal("lease file still exists after release")
		}
	})

	t.Run("refuses a lease held by another writer in the same process", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("leased")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		other := coresession.NewSessionStore()
		if err := other.AcquireLease(session.SessionID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { other.ReleaseLease(session.SessionID) })

		if err := store.AcquireLease(session.SessionID); !isLeaseError(err) {
			t.Fatalf("AcquireLease = %v, want SessionLeaseError", err)
		}
		if !store.IsLeasedByAnotherProcess(session.SessionID) {
			t.Fatal("IsLeasedByAnotherProcess = false")
		}
		before := readTranscriptRaw(t, session.SessionID)
		edited := session
		edited.History = []core.ChatHistoryItem{storeUser("mine")}
		store.Sync(edited)
		if after := readTranscriptRaw(t, session.SessionID); after != before {
			t.Fatalf("lease-holder's session was written: %s", after)
		}
	})

	t.Run("does not steal a fresh unreadable lock, but clears old debris", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("leased")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		lock := coresession.GetSessionLeasePath(session.SessionID)
		if err := os.MkdirAll(filepath.Dir(lock), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(lock, []byte(`{"pid":`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := store.AcquireLease(session.SessionID); !isLeaseError(err) {
			t.Fatalf("AcquireLease = %v, want SessionLeaseError", err)
		}
		longAgo := time.Now().Add(-10 * time.Minute)
		if err := os.Chtimes(lock, longAgo, longAgo); err != nil {
			t.Fatal(err)
		}
		if err := store.AcquireLease(session.SessionID); err != nil {
			t.Fatalf("AcquireLease over old debris = %v", err)
		}
		store.ReleaseLease(session.SessionID)
		if _, err := os.Stat(lock); err == nil {
			t.Fatal("lease file still exists after release")
		}
	})

	t.Run("refuses to write after its lease was displaced", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("before")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		if err := store.AcquireLease(session.SessionID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { store.ReleaseLease(session.SessionID) })
		writeLeaseFile(t, session.SessionID, os.Getpid(), "displacer")
		before := readTranscriptRaw(t, session.SessionID)
		displaced := session
		displaced.History = []core.ChatHistoryItem{storeUser("before"), storeUser("after")}
		store.Sync(displaced)
		if after := readTranscriptRaw(t, session.SessionID); after != before {
			t.Fatalf("displaced writer wrote to the transcript: %s", after)
		}
	})

	t.Run("refuses a save diffed against a stale snapshot", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("one")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		loaded := mustLoad(t, session.SessionID).Session

		other := coresession.NewSessionStore()
		theirs := mustLoad(t, session.SessionID).Session
		theirs.History = []core.ChatHistoryItem{storeUser("one"), storeUser("theirs")}
		other.Sync(theirs)

		mine := loaded
		mine.History = []core.ChatHistoryItem{storeUser("one"), storeUser("mine")}
		store.Sync(mine)

		reloaded := mustLoad(t, session.SessionID).Session
		if got := storeContents(reloaded); !equalStrings(got, []string{"one", "theirs"}) {
			t.Fatalf("contents = %v, want [one theirs]", got)
		}
	})

	t.Run("holds the lease only for a detached write", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("one")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		lock := coresession.GetSessionLeasePath(session.SessionID)
		if _, err := os.Stat(lock); err == nil {
			t.Fatal("lease file exists before detached write")
		}
		loaded := mustLoad(t, session.SessionID).Session
		loaded.History = []core.ChatHistoryItem{storeUser("one"), storeUser("two")}
		store.Sync(loaded)
		if _, err := os.Stat(lock); err == nil {
			t.Fatal("lease file still exists after detached write")
		}
		if got := storeContents(mustLoad(t, session.SessionID).Session); !equalStrings(got, []string{"one", "two"}) {
			t.Fatalf("contents = %v", got)
		}
	})

	t.Run("hides a session another live process is writing from a resume list", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("busy")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		writeLeaseFile(t, session.SessionID, os.Getpid(), "another-window")
		cwd, _ := os.Getwd()
		excluded := store.List(coresession.SessionStoreListOptions{Cwd: &cwd, ExcludeLeased: true})
		if len(excluded) != 0 {
			t.Fatalf("list excludeLeased = %+v, want empty", excluded)
		}
		all := store.List(coresession.SessionStoreListOptions{Cwd: &cwd})
		found := false
		for _, meta := range all {
			if meta.SessionID == session.SessionID {
				found = true
			}
		}
		if !found {
			t.Fatalf("list = %+v, want session present", all)
		}
	})

	t.Run("rejects path-shaped session ids", func(t *testing.T) {
		newStoreTestEnv(t)
		if loaded := store.Load("../escape"); loaded != nil {
			t.Fatalf("Load traversal = %+v, want nil", loaded)
		}
		if err := coresession.AssertSessionID("a/b"); err == nil {
			t.Fatal("AssertSessionID(a/b) = nil")
		}
	})

	t.Run("fails closed on a corrupt transcript", func(t *testing.T) {
		newStoreTestEnv(t)
		sessionID := uuid.NewString()
		if err := os.MkdirAll(coresession.GetSessionRoot(sessionID), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(coresession.GetTranscriptPath(sessionID), []byte("[]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if loaded := store.Load(sessionID); loaded != nil {
			t.Fatalf("Load corrupt = %+v, want nil", loaded)
		}
	})

	t.Run("reads a legacy flat session and migrates it on the first save", func(t *testing.T) {
		newStoreTestEnv(t)
		sessionID := "legacy-" + uuid.NewString()
		legacy := makeStoreSession([]core.ChatHistoryItem{storeUser("old")}, func(s *core.Session) {
			s.SessionID = sessionID
			s.Title = "Legacy"
		})
		encoded, _ := json.Marshal(legacy)
		raw := strings.ReplaceAll(string(encoded), `"usage":null`, `"usage":{"totalCost":0}`)
		if err := os.WriteFile(coresession.GetLegacySessionPath(sessionID), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		listRows, _ := json.Marshal([]map[string]any{{
			"sessionId":          sessionID,
			"title":              "Legacy",
			"workspaceDirectory": legacy.WorkspaceDirectory,
			"dateCreated":        time.Now().UnixMilli(),
		}})
		if err := os.WriteFile(coresession.GetLegacySessionsListPath(), listRows, 0o644); err != nil {
			t.Fatal(err)
		}

		loaded := mustLoad(t, sessionID)
		if loaded.Origin != "legacy" {
			t.Fatalf("origin = %q, want legacy", loaded.Origin)
		}
		if got := storeContents(loaded.Session); !equalStrings(got, []string{"old"}) {
			t.Fatalf("contents = %v", got)
		}
		updated := loaded.Session
		updated.History = []core.ChatHistoryItem{storeUser("new")}
		store.Sync(updated)

		if _, err := os.Stat(coresession.GetTranscriptPath(sessionID)); err != nil {
			t.Fatal("v2 transcript missing after migration")
		}
		if _, err := os.Stat(coresession.GetLegacySessionPath(sessionID)); err == nil {
			t.Fatal("legacy file still exists after migration")
		}
		if _, err := os.Stat(coresession.GetLegacySessionPath(sessionID) + ".legacy"); err != nil {
			t.Fatal("legacy backup missing")
		}
		if again := mustLoad(t, sessionID); again.Origin != "v2" {
			t.Fatalf("origin after migration = %q, want v2", again.Origin)
		}
	})

	t.Run("deletes the transcript, sidecars and legacy row together", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("delete me")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		toolDir := filepath.Join(coresession.GetSessionRoot(session.SessionID), "tool-results")
		if err := os.MkdirAll(toolDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(toolDir, "x.txt"), []byte("x"), 0o644)
		legacyDir := coresession.GetLegacySessionScopedDir("tool-results", session.SessionID)
		if err := os.MkdirAll(legacyDir, 0o755); err != nil {
			t.Fatal(err)
		}
		rows, _ := json.Marshal([]map[string]any{{"sessionId": session.SessionID}})
		_ = os.WriteFile(coresession.GetLegacySessionsListPath(), rows, 0o644)

		store.Delete(session.SessionID, false)

		if _, err := os.Stat(coresession.GetSessionRoot(session.SessionID)); err == nil {
			t.Fatal("session root still exists")
		}
		if _, err := os.Stat(legacyDir); err == nil {
			t.Fatal("legacy scoped dir still exists")
		}
		listRaw, _ := os.ReadFile(coresession.GetLegacySessionsListPath())
		if strings.TrimSpace(string(listRaw)) != "[]" {
			t.Fatalf("legacy sessions list = %q, want []", string(listRaw))
		}
	})

	t.Run("moves a deleted session into the trash with its transcript intact", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("recover me later")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		store.Delete(session.SessionID, false)

		entries, err := os.ReadDir(coresession.GetSessionsTrashDir())
		if err != nil {
			t.Fatal(err)
		}
		dirs := []os.DirEntry{}
		for _, entry := range entries {
			if entry.IsDir() {
				dirs = append(dirs, entry)
			}
		}
		if len(dirs) != 1 {
			t.Fatalf("trash dirs = %d, want 1", len(dirs))
		}
		trashed := filepath.Join(coresession.GetSessionsTrashDir(), dirs[0].Name())
		transcript, err := os.ReadFile(filepath.Join(trashed, "session.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(transcript), "recover me later") {
			t.Fatalf("trashed transcript = %s", transcript)
		}
		if _, err := os.Stat(coresession.GetSessionRoot(session.SessionID)); err == nil {
			t.Fatal("session root still exists after delete")
		}
	})

	t.Run("skips the metadata rewrite when a sync changes nothing", func(t *testing.T) {
		newStoreTestEnv(t)
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("one")}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		metaPath := filepath.Join(coresession.GetSessionRoot(session.SessionID), "meta.json")
		before, _ := os.ReadFile(metaPath)
		beforeStat, _ := os.Stat(metaPath)

		store.Sync(session)
		store.Sync(session)

		after, _ := os.ReadFile(metaPath)
		afterStat, _ := os.Stat(metaPath)
		if string(after) != string(before) {
			t.Fatalf("meta changed:\n%s\nvs\n%s", after, before)
		}
		if !afterStat.ModTime().Equal(beforeStat.ModTime()) {
			t.Fatalf("meta mtime changed: %v vs %v", afterStat.ModTime(), beforeStat.ModTime())
		}
		var parsed map[string]any
		_ = json.Unmarshal(before, &parsed)
		if meta := store.GetMeta(session.SessionID); meta == nil || meta.UpdatedAt != parsed["updatedAt"] {
			t.Fatalf("meta updatedAt = %+v, want %v", meta, parsed["updatedAt"])
		}
	})

	t.Run("projects a long log into snapshot.json and loads the tail", func(t *testing.T) {
		newStoreTestEnv(t)
		t.Setenv("TNT_SESSION_SNAPSHOT_EVERY", "2")
		first := storeUser("one")
		session := makeStoreSession([]core.ChatHistoryItem{first}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})

		two := session
		two.History = []core.ChatHistoryItem{first, storeAssistant("two")}
		store.Sync(two)
		if _, err := os.Stat(coresession.GetSessionSnapshotPath(session.SessionID)); err == nil {
			t.Fatal("snapshot written before reaching the snapshot interval")
		}

		three := session
		three.History = []core.ChatHistoryItem{first, storeAssistant("two"), storeUser("three")}
		store.Sync(three)
		snapshotPath := coresession.GetSessionSnapshotPath(session.SessionID)
		snapshotRaw, err := os.ReadFile(snapshotPath)
		if err != nil {
			t.Fatalf("snapshot missing: %v", err)
		}
		var snapshot map[string]any
		_ = json.Unmarshal(snapshotRaw, &snapshot)
		if snapshot["version"] != float64(1) {
			t.Fatalf("snapshot version = %v", snapshot["version"])
		}
		if history, _ := snapshot["history"].([]any); len(history) != 3 {
			t.Fatalf("snapshot history len = %d, want 3", len(history))
		}
		transcriptStat, _ := os.Stat(coresession.GetTranscriptPath(session.SessionID))
		if snapshot["transcriptBytes"] != float64(transcriptStat.Size()) {
			t.Fatalf("snapshot transcriptBytes = %v, want %d", snapshot["transcriptBytes"], transcriptStat.Size())
		}

		four := session
		four.History = []core.ChatHistoryItem{first, storeAssistant("two"), storeUser("three"), storeAssistant("four")}
		store.Sync(four)
		if got := storeContents(mustLoad(t, session.SessionID).Session); !equalStrings(got, []string{"one", "two", "three", "four"}) {
			t.Fatalf("contents = %v", got)
		}

		_ = os.WriteFile(snapshotPath, []byte("{not json"), 0o644)
		if got := storeContents(mustLoad(t, session.SessionID).Session); !equalStrings(got, []string{"one", "two", "three", "four"}) {
			t.Fatalf("contents after damaged snapshot = %v", got)
		}
	})

	t.Run("rewinds to the common ancestor instead of snapshotting a divergence", func(t *testing.T) {
		newStoreTestEnv(t)
		first := storeUser("one")
		second := storeAssistant("two")
		session := makeStoreSession([]core.ChatHistoryItem{first, second}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		edited := session
		edited.History = []core.ChatHistoryItem{first, storeAssistant("two edited"), storeUser("three")}
		store.Sync(edited)

		raw := readTranscriptRaw(t, session.SessionID)
		if !strings.Contains(raw, `"type":"rewind"`) {
			t.Fatalf("transcript has no rewind: %s", raw)
		}
		if strings.Contains(raw, `"type":"snapshot"`) {
			t.Fatalf("transcript rewrote a snapshot: %s", raw)
		}
		if got := storeContents(mustLoad(t, session.SessionID).Session); !equalStrings(got, []string{"one", "two edited", "three"}) {
			t.Fatalf("contents = %v", got)
		}
	})

	t.Run("compacts a transcript over the size cap and drops superseded bodies", func(t *testing.T) {
		newStoreTestEnv(t)
		first := storeUser("one")
		bulky := storeAssistant(strings.Repeat("x", 2000))
		session := makeStoreSession([]core.ChatHistoryItem{first, bulky}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		transcript := coresession.GetTranscriptPath(session.SessionID)

		t.Setenv("TNT_SESSION_SNAPSHOT_EVERY", "1")
		renamed := session
		renamed.Title = "Changed"
		store.Sync(renamed)
		store.FlushPending(session.SessionID)
		if _, err := os.Stat(coresession.GetSessionSnapshotPath(session.SessionID)); err != nil {
			t.Fatal("snapshot missing after state sync")
		}
		beforeStat, _ := os.Stat(transcript)
		t.Setenv("TNT_SESSION_MAX_BYTES", fmt.Sprintf("%d", beforeStat.Size()+1))
		compacted := session
		compacted.Title = "Changed"
		compacted.History = []core.ChatHistoryItem{first, storeAssistant("two")}
		store.Sync(compacted)

		afterStat, _ := os.Stat(transcript)
		if afterStat.Size() >= beforeStat.Size() {
			t.Fatalf("transcript size = %d, want < %d", afterStat.Size(), beforeStat.Size())
		}
		if _, err := os.Stat(coresession.GetSessionSnapshotPath(session.SessionID)); err == nil {
			t.Fatal("snapshot still exists after compaction")
		}
		if raw := readTranscriptRaw(t, session.SessionID); strings.Contains(raw, strings.Repeat("x", 2000)) {
			t.Fatal("superseded body still in transcript")
		}
		loaded := mustLoad(t, session.SessionID).Session
		if got := storeContents(loaded); !equalStrings(got, []string{"one", "two"}) {
			t.Fatalf("contents = %v", got)
		}
		if loaded.Title != "Changed" {
			t.Fatalf("title = %q", loaded.Title)
		}
	})

	t.Run("ignores a snapshot left behind after a compaction", func(t *testing.T) {
		newStoreTestEnv(t)
		first := storeUser("one")
		session := makeStoreSession([]core.ChatHistoryItem{first}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		t.Setenv("TNT_SESSION_SNAPSHOT_EVERY", "1")
		step1 := session
		step1.History = []core.ChatHistoryItem{first, storeAssistant("two")}
		store.Sync(step1)
		step2 := session
		step2.History = []core.ChatHistoryItem{first, storeAssistant("two"), storeUser("three")}
		store.Sync(step2)
		store.FlushPending(session.SessionID)
		snapshotPath := coresession.GetSessionSnapshotPath(session.SessionID)
		staleSnapshot, err := os.ReadFile(snapshotPath)
		if err != nil {
			t.Fatalf("snapshot missing: %v", err)
		}

		t.Setenv("TNT_SESSION_SNAPSHOT_EVERY", "1000000")
		bulky := session
		bulky.History = []core.ChatHistoryItem{first, storeAssistant(strings.Repeat("x", 4000)), storeUser("three")}
		store.Sync(bulky)
		transcript := coresession.GetTranscriptPath(session.SessionID)
		info, _ := os.Stat(transcript)
		t.Setenv("TNT_SESSION_MAX_BYTES", fmt.Sprintf("%d", info.Size()+1))
		final := session
		final.History = []core.ChatHistoryItem{first, storeAssistant(strings.Repeat("x", 4000)), storeUser("four")}
		store.Sync(final)
		if _, err := os.Stat(snapshotPath); err == nil {
			t.Fatal("snapshot should be removed after compaction")
		}

		_ = os.WriteFile(snapshotPath, staleSnapshot, 0o644)
		if got := storeContents(mustLoad(t, session.SessionID).Session); !equalStrings(got, []string{"one", strings.Repeat("x", 4000), "four"}) {
			t.Fatalf("contents = %v", got)
		}
	})

	t.Run("refuses a session whose visible history is over the size cap", func(t *testing.T) {
		newStoreTestEnv(t)
		t.Setenv("TNT_SESSION_MAX_BYTES", "200")
		first := storeUser(strings.Repeat("x", 500))
		session := makeStoreSession([]core.ChatHistoryItem{first}, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})
		over := session
		over.History = []core.ChatHistoryItem{first, storeAssistant(strings.Repeat("y", 500))}
		err := store.Sync(over)
		var storeErr *coresession.SessionStoreError
		if !errors.As(err, &storeErr) || storeErr.Code != coresession.StoreErrTooLarge {
			t.Fatalf("err = %v, want TOO_LARGE (TS: expect(...).toThrow({code:'TOO_LARGE'}))", err)
		}
	})

	t.Run("loads a 100k-message session within the documented bound", func(t *testing.T) {
		newStoreTestEnv(t)
		history := make([]core.ChatHistoryItem, 0, 100000)
		for index := 0; index < 100000; index++ {
			if index%2 == 0 {
				history = append(history, storeUser(fmt.Sprintf("question %d", index)))
			} else {
				history = append(history, storeAssistant(fmt.Sprintf("answer %d", index)))
			}
		}
		session := makeStoreSession(history, nil)
		store.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true})

		started := time.Now()
		loaded := mustLoad(t, session.SessionID)
		elapsed := time.Since(started).Milliseconds()
		if len(loaded.Session.History) != 100000 {
			t.Fatalf("history len = %d, want 100000", len(loaded.Session.History))
		}
		if elapsed >= 15000 {
			t.Fatalf("load took %dms, want < 15000ms", elapsed)
		}
	})
}

func TestSubagentSessionRetention(t *testing.T) {
	const day = int64(24 * 60 * 60 * 1000)
	nowMs := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC).UnixMilli()
	store := coresession.SessionStoreSingleton

	agedSession := func(t *testing.T, ageMs int64, sizeBytes *int64, parentSessionID string) core.Session {
		t.Helper()
		overrides := func(s *core.Session) {}
		if parentSessionID != "" {
			overrides = func(s *core.Session) {
				s.ParentSessionID = parentSessionID
				s.SubagentType = "Explore"
			}
		}
		session := makeStoreSession([]core.ChatHistoryItem{storeUser("child work")}, overrides)
		source := coresession.SourceCLI
		if parentSessionID != "" {
			source = coresession.SourceSubagent
		}
		store.EnsureSession(session, coresession.EnsureSessionOptions{Source: source, PersistEmpty: true})
		updatedAt := time.UnixMilli(nowMs - ageMs).UTC()
		metaPath := coresession.GetSessionMetaPath(session.SessionID)
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			t.Fatal(err)
		}
		var meta map[string]any
		_ = json.Unmarshal(raw, &meta)
		meta["updatedAt"] = updatedAt.Format("2006-01-02T15:04:05.000Z")
		meta["dateCreated"] = updatedAt.Format("2006-01-02T15:04:05.000Z")
		if sizeBytes != nil {
			meta["sizeBytes"] = *sizeBytes
		}
		encoded, _ := json.Marshal(meta)
		_ = os.WriteFile(metaPath, encoded, 0o644)
		_ = os.Chtimes(coresession.GetTranscriptPath(session.SessionID), updatedAt, updatedAt)
		_ = os.Chtimes(metaPath, updatedAt, updatedAt)
		return session
	}
	child := func(t *testing.T, ageMs int64, sizeBytes *int64) core.Session {
		return agedSession(t, ageMs, sizeBytes, "root-1")
	}
	sizeVal := func(value int64) *int64 { return &value }

	t.Run("prunes finished children past the age bound and keeps the rest", func(t *testing.T) {
		newStoreTestEnv(t)
		old := child(t, 100*day, nil)
		young := child(t, 10*day, nil)
		oldRoot := agedSession(t, 200*day, nil, "")

		dry, err := store.PruneSubagentSessions(coresession.SubagentRetentionOptions{Now: nowMs, DryRun: true})
		if err != nil {
			t.Fatal(err)
		}
		if !equalStrings(dry.PrunedSessionIDs, []string{old.SessionID}) {
			t.Fatalf("dry pruned = %v", dry.PrunedSessionIDs)
		}
		if store.Load(old.SessionID) == nil {
			t.Fatal("dry run deleted the session")
		}
		result, err := store.PruneSubagentSessions(coresession.SubagentRetentionOptions{Now: nowMs})
		if err != nil {
			t.Fatal(err)
		}
		if !equalStrings(result.PrunedSessionIDs, []string{old.SessionID}) || result.Scanned != 2 {
			t.Fatalf("result = %+v", result)
		}
		if store.Load(old.SessionID) != nil || store.Load(young.SessionID) == nil {
			t.Fatal("unexpected retention outcome")
		}
		if store.Load(oldRoot.SessionID) == nil {
			t.Fatal("root conversation was pruned")
		}
		trash, _ := os.ReadDir(coresession.GetSessionsTrashDir())
		found := false
		for _, entry := range trash {
			if strings.Contains(entry.Name(), old.SessionID) {
				found = true
			}
		}
		if !found {
			t.Fatalf("trash = %+v, want entry for %s", trash, old.SessionID)
		}
	})

	t.Run("keeps a child exactly at the age bound", func(t *testing.T) {
		newStoreTestEnv(t)
		boundary := child(t, 90*day, nil)
		justPast := child(t, 90*day+1, nil)
		result, err := store.PruneSubagentSessions(coresession.SubagentRetentionOptions{Now: nowMs})
		if err != nil {
			t.Fatal(err)
		}
		if !equalStrings(result.PrunedSessionIDs, []string{justPast.SessionID}) {
			t.Fatalf("pruned = %v", result.PrunedSessionIDs)
		}
		if store.Load(boundary.SessionID) == nil {
			t.Fatal("boundary child was pruned")
		}
	})

	t.Run("evicts oldest children first until the byte bound holds", func(t *testing.T) {
		newStoreTestEnv(t)
		oldest := child(t, 3*day, sizeVal(600))
		middle := child(t, 2*day, sizeVal(600))
		newest := child(t, 1*day, sizeVal(600))
		maxBytes := float64(1000)
		result, err := store.PruneSubagentSessions(coresession.SubagentRetentionOptions{Now: nowMs, MaxTotalBytes: &maxBytes})
		if err != nil {
			t.Fatal(err)
		}
		if !equalStrings(result.PrunedSessionIDs, []string{oldest.SessionID, middle.SessionID}) {
			t.Fatalf("pruned = %v", result.PrunedSessionIDs)
		}
		if result.RemainingBytes != 600 {
			t.Fatalf("remainingBytes = %d, want 600", result.RemainingBytes)
		}
		if store.Load(newest.SessionID) == nil {
			t.Fatal("newest child was pruned")
		}
	})

	t.Run("keeps children whose total sits exactly at the byte bound", func(t *testing.T) {
		newStoreTestEnv(t)
		child(t, 1*day, sizeVal(500))
		child(t, 2*day, sizeVal(500))
		maxBytes := float64(1000)
		result, err := store.PruneSubagentSessions(coresession.SubagentRetentionOptions{Now: nowMs, MaxTotalBytes: &maxBytes})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.PrunedSessionIDs) != 0 || result.RemainingBytes != 1000 {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("never prunes an active child, by age or by bytes", func(t *testing.T) {
		newStoreTestEnv(t)
		activeOld := child(t, 100*day, sizeVal(5000))
		finishedOld := child(t, 100*day, sizeVal(5000))
		maxBytes := float64(1000)
		result, err := store.PruneSubagentSessions(coresession.SubagentRetentionOptions{
			Now:              nowMs,
			MaxTotalBytes:    &maxBytes,
			ActiveSessionIDs: []string{activeOld.SessionID},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !equalStrings(result.PrunedSessionIDs, []string{finishedOld.SessionID}) {
			t.Fatalf("pruned = %v", result.PrunedSessionIDs)
		}
		if store.Load(activeOld.SessionID) == nil {
			t.Fatal("active child was pruned")
		}
		if result.RemainingBytes != 5000 {
			t.Fatalf("remainingBytes = %d, want 5000", result.RemainingBytes)
		}
	})

	t.Run("never prunes a child leased by another live process", func(t *testing.T) {
		newStoreTestEnv(t)
		leased := child(t, 100*day, nil)
		lock := coresession.GetSessionLeasePath(leased.SessionID)
		payload, _ := json.Marshal(map[string]any{
			"pid":       os.Getppid(),
			"writerId":  "other-process",
			"startedAt": time.UnixMilli(nowMs).UTC().Format("2006-01-02T15:04:05.000Z"),
		})
		_ = os.WriteFile(lock, payload, 0o644)
		result, err := store.PruneSubagentSessions(coresession.SubagentRetentionOptions{Now: nowMs})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.PrunedSessionIDs) != 0 || store.Load(leased.SessionID) == nil {
			t.Fatalf("leased child was pruned: %+v", result)
		}
	})

	t.Run("honours caller-supplied bounds and rejects invalid ones", func(t *testing.T) {
		newStoreTestEnv(t)
		week := child(t, 7*day, nil)
		days30 := float64(30)
		result, _ := store.PruneSubagentSessions(coresession.SubagentRetentionOptions{Now: nowMs, RetentionDays: &days30})
		if len(result.PrunedSessionIDs) != 0 {
			t.Fatalf("30d pruned = %v", result.PrunedSessionIDs)
		}
		days1 := float64(1)
		result, _ = store.PruneSubagentSessions(coresession.SubagentRetentionOptions{Now: nowMs, RetentionDays: &days1})
		if !equalStrings(result.PrunedSessionIDs, []string{week.SessionID}) {
			t.Fatalf("1d pruned = %v", result.PrunedSessionIDs)
		}
		negative := float64(-1)
		if _, err := store.PruneSubagentSessions(coresession.SubagentRetentionOptions{RetentionDays: &negative}); err == nil {
			t.Fatal("negative retentionDays returned no error")
		}
		nan := math.NaN()
		if _, err := store.PruneSubagentSessions(coresession.SubagentRetentionOptions{MaxTotalBytes: &nan}); err == nil {
			t.Fatal("NaN maxTotalBytes returned no error")
		}
	})
}
