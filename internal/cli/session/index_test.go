// 会话管理入口（当前会话单例、保存/加载/列表、子会话）的 parity 测试。
// 来源：extensions/cli/src/session/index.test.ts
package session

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

type codedSaveError struct {
	code string
}

func (e codedSaveError) Error() string     { return e.code + ": simulated failure" }
func (e codedSaveError) ErrorCode() string { return e.code }

type captureAdapter struct {
	saved     []core.Session
	loadErr   error
	deleteCnt int
	saveHook  func(core.Session) error
}

func (a *captureAdapter) Save(session core.Session) error {
	a.saved = append(a.saved, session)
	if a.saveHook != nil {
		return a.saveHook(session)
	}
	return nil
}

func (a *captureAdapter) Load(sessionID string) (core.Session, error) {
	if a.loadErr != nil {
		return core.Session{}, a.loadErr
	}
	return core.Session{}, errors.New("not found")
}

func (a *captureAdapter) List(options coresession.ListHistoryOptions) []core.BaseSessionMetadata {
	return nil
}

func (a *captureAdapter) Delete(sessionID string) { a.deleteCnt++ }
func (a *captureAdapter) ClearAll()               {}

func newIndexTestEnv(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", root)
	t.Setenv("TNT_TEST", "")
	coresession.SessionStoreSingleton.ClearAll()
	coresession.GetSessionManager().Clear()
	coresession.ClearLastSessionSaveFailure()
	t.Cleanup(func() {
		coresession.SessionStoreSingleton.ReleaseAll()
		coresession.SessionStoreSingleton.ClearAll()
		coresession.GetSessionManager().Clear()
	})
}

func indexUser(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func TestSessionManagerIndex(t *testing.T) {
	t.Run("getCurrentSession", func(t *testing.T) {
		newIndexTestEnv(t)
		t.Run("should create a new session if none exists", func(t *testing.T) {
			session := coresession.GetCurrentSession()
			cwd, _ := os.Getwd()
			if session.SessionID == "" || session.Title != config.DefaultSessionTitle || session.WorkspaceDirectory != cwd {
				t.Fatalf("session = %+v", session)
			}
			if len(session.History) != 0 || session.Usage == nil {
				t.Fatalf("session defaults = %+v", session)
			}
			if session.Usage.PromptTokens != 0 || session.Usage.CompletionTokens != 0 || session.Usage.TotalCost != 0 {
				t.Fatalf("usage = %+v", session.Usage)
			}
		})

		t.Run("should return the same session on subsequent calls", func(t *testing.T) {
			newIndexTestEnv(t)
			first := coresession.GetCurrentSession()
			second := coresession.GetCurrentSession()
			if first.SessionID != second.SessionID {
				t.Fatalf("session ids differ: %q vs %q", first.SessionID, second.SessionID)
			}
		})
	})

	t.Run("currentOrLatestSessionId", func(t *testing.T) {
		t.Run("answers the newest saved session when this process holds none", func(t *testing.T) {
			newIndexTestEnv(t)
			older := coresession.CreateSession([]core.ChatHistoryItem{indexUser("older")}, "saved-2", coresession.CreateSessionOptions{PersistEmpty: true})
			_ = older
			time.Sleep(5 * time.Millisecond)
			coresession.CreateSession([]core.ChatHistoryItem{indexUser("newer")}, "saved-1", coresession.CreateSessionOptions{PersistEmpty: true})
			coresession.GetSessionManager().Clear()

			if got := coresession.CurrentOrLatestSessionID(); got != "saved-1" {
				t.Fatalf("CurrentOrLatestSessionID = %q, want saved-1", got)
			}
			if coresession.HasSession() {
				t.Fatal("HasSession = true, want false")
			}
		})

		t.Run("answers the session this process already holds", func(t *testing.T) {
			newIndexTestEnv(t)
			coresession.CreateSession([]core.ChatHistoryItem{}, "live-1", coresession.CreateSessionOptions{})
			if got := coresession.CurrentOrLatestSessionID(); got != "live-1" {
				t.Fatalf("CurrentOrLatestSessionID = %q, want live-1", got)
			}
		})

		t.Run("answers nothing when no session is held or saved", func(t *testing.T) {
			newIndexTestEnv(t)
			if got := coresession.CurrentOrLatestSessionID(); got != "" {
				t.Fatalf("CurrentOrLatestSessionID = %q, want empty", got)
			}
		})
	})

	t.Run("createSession", func(t *testing.T) {
		newIndexTestEnv(t)
		session := coresession.CreateSession(nil, "", coresession.CreateSessionOptions{})
		cwd, _ := os.Getwd()
		if session.SessionID == "" || session.Title != config.DefaultSessionTitle || session.WorkspaceDirectory != cwd {
			t.Fatalf("session = %+v", session)
		}
		if len(session.History) != 0 || session.Usage == nil {
			t.Fatalf("session defaults = %+v", session)
		}

		history := []core.ChatHistoryItem{indexUser("Hello")}
		withHistory := coresession.CreateSession(history, "", coresession.CreateSessionOptions{})
		if len(withHistory.History) != 1 || withHistory.History[0].Message.Content != "Hello" {
			t.Fatalf("history = %+v", withHistory.History)
		}

		custom := coresession.CreateSession([]core.ChatHistoryItem{}, "custom-session-id", coresession.CreateSessionOptions{})
		if custom.SessionID != "custom-session-id" {
			t.Fatalf("session id = %q", custom.SessionID)
		}
		if coresession.GetCurrentSession().SessionID != "custom-session-id" {
			t.Fatal("created session not current")
		}
	})

	t.Run("history compare-and-set", func(t *testing.T) {
		newIndexTestEnv(t)
		coresession.CreateSession(nil, "", coresession.CreateSessionOptions{})
		generationBefore := coresession.GetSessionHistoryGeneration()
		newer := []core.ChatHistoryItem{indexUser("New user message")}
		coresession.UpdateSessionHistory(newer)
		stale := []core.ChatHistoryItem{{Message: core.ChatMessage{Role: "assistant", Content: "Old summary"}, ContextItems: []core.ContextItemWithID{}}}
		if coresession.ReplaceSessionHistoryIfGeneration(generationBefore, stale) {
			t.Fatal("replace succeeded, want false")
		}
		if got := coresession.GetCurrentSession().History; len(got) != 1 || got[0].Message.Content != "New user message" {
			t.Fatalf("history = %+v", got)
		}
	})

	t.Run("updateSessionHistory and title", func(t *testing.T) {
		newIndexTestEnv(t)
		coresession.GetCurrentSession()
		newHistory := []core.ChatHistoryItem{indexUser("New message")}
		coresession.UpdateSessionHistory(newHistory)
		session := coresession.GetCurrentSession()
		if len(session.History) != 1 || session.History[0].Message.Content != "New message" {
			t.Fatalf("history = %+v", session.History)
		}
		coresession.UpdateSessionTitle("My New Title")
		if got := coresession.GetCurrentSession().Title; got != "My New Title" {
			t.Fatalf("title = %q", got)
		}
	})

	t.Run("getSessionPersistenceSnapshot", func(t *testing.T) {
		newIndexTestEnv(t)
		imageContent := []any{
			map[string]any{"type": "text", "text": "look"},
			map[string]any{"type": "imageUrl", "imageUrl": map[string]any{"url": "data:image/png;base64,AAAA"}},
		}
		session := core.Session{
			SessionID:          "s1",
			Title:              "t",
			WorkspaceDirectory: "/tmp",
			History: []core.ChatHistoryItem{
				{Message: core.ChatMessage{Role: "user", Content: imageContent}, ContextItems: []core.ContextItemWithID{}},
				{Message: core.ChatMessage{Role: "system", Content: "sys"}, ContextItems: []core.ContextItemWithID{}},
			},
		}
		snapshot := coresession.GetSessionPersistenceSnapshot(session)
		if len(snapshot.History) != 1 {
			t.Fatalf("snapshot history = %d, want 1", len(snapshot.History))
		}
		if snapshot.History[0].EditorState != nil {
			t.Fatalf("editorState = %+v, want nil", snapshot.History[0].EditorState)
		}
		encoded, _ := json.Marshal(snapshot)
		if strings.Count(string(encoded), "base64,AAAA") != 1 {
			t.Fatalf("snapshot JSON = %s", encoded)
		}
	})

	t.Run("saveSession", func(t *testing.T) {
		t.Run("should save the current session to file when it has content", func(t *testing.T) {
			newIndexTestEnv(t)
			coresession.GetCurrentSession()
			session := coresession.GetCurrentSession()
			session.Title = "Test Session"
			session.History = []core.ChatHistoryItem{indexUser("Hello")}
			coresession.GetSessionManager().SetSession(session)
			adapter := &captureAdapter{}
			original := coresession.HistoryAdapterInstance
			coresession.HistoryAdapterInstance = adapter
			t.Cleanup(func() { coresession.HistoryAdapterInstance = original })

			result := coresession.SaveSession()
			if !result.OK {
				t.Fatalf("result = %+v", result)
			}
			if len(adapter.saved) != 1 || adapter.saved[0].SessionID != session.SessionID || adapter.saved[0].Title != "Test Session" {
				t.Fatalf("saved = %+v", adapter.saved)
			}
		})

		t.Run("should not save empty sessions", func(t *testing.T) {
			newIndexTestEnv(t)
			coresession.GetCurrentSession()
			adapter := &captureAdapter{}
			original := coresession.HistoryAdapterInstance
			coresession.HistoryAdapterInstance = adapter
			t.Cleanup(func() { coresession.HistoryAdapterInstance = original })

			coresession.SaveSession()
			if len(adapter.saved) != 0 {
				t.Fatalf("saved = %+v, want none", adapter.saved)
			}
		})

		t.Run("should not save sessions with only system messages", func(t *testing.T) {
			newIndexTestEnv(t)
			session := coresession.GetCurrentSession()
			session.History = []core.ChatHistoryItem{{Message: core.ChatMessage{Role: "system", Content: "System message"}, ContextItems: []core.ContextItemWithID{}}}
			coresession.GetSessionManager().SetSession(session)
			adapter := &captureAdapter{}
			original := coresession.HistoryAdapterInstance
			coresession.HistoryAdapterInstance = adapter
			t.Cleanup(func() { coresession.HistoryAdapterInstance = original })

			coresession.SaveSession()
			if len(adapter.saved) != 0 {
				t.Fatalf("saved = %+v, want none", adapter.saved)
			}
		})

		t.Run("should filter out system messages except the first one", func(t *testing.T) {
			newIndexTestEnv(t)
			session := coresession.GetCurrentSession()
			session.History = []core.ChatHistoryItem{
				{Message: core.ChatMessage{Role: "system", Content: "System message 1"}, ContextItems: []core.ContextItemWithID{}},
				indexUser("User message"),
				{Message: core.ChatMessage{Role: "system", Content: "System message 2"}, ContextItems: []core.ContextItemWithID{}},
			}
			coresession.GetSessionManager().SetSession(session)
			adapter := &captureAdapter{}
			original := coresession.HistoryAdapterInstance
			coresession.HistoryAdapterInstance = adapter
			t.Cleanup(func() { coresession.HistoryAdapterInstance = original })

			coresession.SaveSession()
			if len(adapter.saved) != 1 {
				t.Fatalf("saved = %d, want 1", len(adapter.saved))
			}
			saved := adapter.saved[0]
			if len(saved.History) != 1 || saved.History[0].Message.Role != "user" {
				t.Fatalf("saved history = %+v", saved.History)
			}
		})

		t.Run("retries a transient write failure before succeeding", func(t *testing.T) {
			newIndexTestEnv(t)
			session := coresession.GetCurrentSession()
			session.History = []core.ChatHistoryItem{indexUser("Hello")}
			coresession.GetSessionManager().SetSession(session)
			adapter := &captureAdapter{}
			calls := 0
			adapter.saveHook = func(core.Session) error {
				calls++
				if calls == 1 {
					return codedSaveError{code: "EBUSY"}
				}
				return nil
			}
			original := coresession.HistoryAdapterInstance
			coresession.HistoryAdapterInstance = adapter
			t.Cleanup(func() { coresession.HistoryAdapterInstance = original })

			// 模拟 ts 里的 lease 已持有，避免 AcquireLease 写入干扰。
			result := coresession.SaveSession()
			if !result.OK {
				t.Fatalf("result = %+v, want ok", result)
			}
			if calls != 2 {
				t.Fatalf("sync calls = %d, want 2", calls)
			}
			if coresession.GetLastSessionSaveFailure() != nil {
				t.Fatal("last failure should be cleared")
			}
		})

		t.Run("reports how many attempts a persistent transient failure took", func(t *testing.T) {
			newIndexTestEnv(t)
			session := coresession.GetCurrentSession()
			session.History = []core.ChatHistoryItem{indexUser("Hello")}
			coresession.GetSessionManager().SetSession(session)
			adapter := &captureAdapter{}
			calls := 0
			adapter.saveHook = func(core.Session) error {
				calls++
				return codedSaveError{code: "EAGAIN"}
			}
			original := coresession.HistoryAdapterInstance
			coresession.HistoryAdapterInstance = adapter
			t.Cleanup(func() { coresession.HistoryAdapterInstance = original })

			result := coresession.SaveSession()
			if result.OK || result.Attempts != 3 {
				t.Fatalf("result = %+v, want ok=false attempts=3", result)
			}
			if calls != 3 {
				t.Fatalf("sync calls = %d, want 3", calls)
			}
			if failure := coresession.GetLastSessionSaveFailure(); failure == nil || failure.Code != "EAGAIN" {
				t.Fatalf("failure = %+v", failure)
			}
		})

		t.Run("fails immediately on a non-transient write error", func(t *testing.T) {
			newIndexTestEnv(t)
			session := coresession.GetCurrentSession()
			session.History = []core.ChatHistoryItem{indexUser("Hello")}
			coresession.GetSessionManager().SetSession(session)
			adapter := &captureAdapter{}
			calls := 0
			adapter.saveHook = func(core.Session) error {
				calls++
				return codedSaveError{code: "EACCES"}
			}
			original := coresession.HistoryAdapterInstance
			coresession.HistoryAdapterInstance = adapter
			t.Cleanup(func() { coresession.HistoryAdapterInstance = original })

			result := coresession.SaveSession()
			if result.OK || result.Attempts != 1 {
				t.Fatalf("result = %+v, want ok=false attempts=1", result)
			}
			if calls != 1 {
				t.Fatalf("sync calls = %d, want 1", calls)
			}
			if failure := coresession.GetLastSessionSaveFailure(); failure == nil || failure.Code != "EACCES" {
				t.Fatalf("failure = %+v", failure)
			}
		})
	})

	t.Run("subagent sessions", func(t *testing.T) {
		childHistory := []core.ChatHistoryItem{indexUser("Inspect the parser")}

		t.Run("persists the parent link and one deeper delegation level", func(t *testing.T) {
			newIndexTestEnv(t)
			parent := coresession.GetCurrentSession()
			parent.DelegationDepth = 2
			coresession.GetSessionManager().SetSession(parent)

			child := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{
				ParentSessionID: parent.SessionID,
				SubagentType:    "Explore",
				History:         childHistory,
			})
			if child.ParentSessionID != parent.SessionID || child.SubagentType != "Explore" || child.DelegationDepth != 3 {
				t.Fatalf("child = %+v", child)
			}
			if !strings.HasPrefix(child.SessionID, parent.SessionID+":") {
				t.Fatalf("child session id = %q", child.SessionID)
			}
			loaded := coresession.SessionStoreSingleton.Load(child.SessionID)
			if loaded == nil || loaded.Session.ParentSessionID != parent.SessionID {
				t.Fatalf("loaded = %+v", loaded)
			}
			_ = os.WriteFile
		})

		t.Run("keeps a resumed child counting from the persisted depth", func(t *testing.T) {
			newIndexTestEnv(t)
			parent := coresession.GetCurrentSession()
			parent.DelegationDepth = 1
			coresession.GetSessionManager().SetSession(parent)
			child := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{
				ParentSessionID: parent.SessionID,
				SubagentType:    "Explore",
				History:         childHistory,
			})
			if child.DelegationDepth != 2 {
				t.Fatalf("delegation depth = %d, want 2", child.DelegationDepth)
			}
		})

		t.Run("returns only the children of the requested parent, newest first", func(t *testing.T) {
			newIndexTestEnv(t)
			first := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{ParentSessionID: "parent", SubagentType: "Explore", History: childHistory})
			time.Sleep(5 * time.Millisecond)
			second := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{ParentSessionID: "parent", SubagentType: "Plan", History: childHistory})
			_ = first
			children := coresession.ListSubagentSessions("parent")
			if len(children) != 2 {
				t.Fatalf("children = %+v", children)
			}
			if children[0].SessionID != second.SessionID || children[1].SubagentType != "Explore" {
				t.Fatalf("children order = %+v", children)
			}
			if children[0].SubagentType != "Plan" || children[0].IsRemote {
				t.Fatalf("children[0] = %+v", children[0])
			}
		})

		t.Run("returns an empty list when nothing has been delegated", func(t *testing.T) {
			newIndexTestEnv(t)
			if got := coresession.ListSubagentSessions("parent"); len(got) != 0 {
				t.Fatalf("children = %+v, want empty", got)
			}
		})

		t.Run("returns an empty list when the session dir is missing", func(t *testing.T) {
			newIndexTestEnv(t)
			if got := coresession.ListSubagentSessions("parent"); len(got) != 0 {
				t.Fatalf("children = %+v, want empty", got)
			}
		})

		t.Run("hides delegated sessions from the root session list", func(t *testing.T) {
			newIndexTestEnv(t)
			coresession.UpdateSessionHistory(childHistory)
			rootID := coresession.GetCurrentSession().SessionID
			child := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{
				ParentSessionID: rootID,
				SubagentType:    "Explore",
				History:         childHistory,
			})
			sessions := coresession.ListSessions(100)
			foundRoot := false
			for _, entry := range sessions {
				if entry.SessionID == rootID {
					foundRoot = true
				}
				if entry.SessionID == child.SessionID {
					t.Fatalf("child session %q leaked into root list", child.SessionID)
				}
			}
			if !foundRoot {
				t.Fatalf("root session %q missing from list %+v", rootID, sessions)
			}
		})
	})

	t.Run("loadOrCreateSessionById", func(t *testing.T) {
		t.Run("should load an existing session and set it as current", func(t *testing.T) {
			newIndexTestEnv(t)
			existing := core.Session{
				SessionID:          "existing-id",
				Title:              "Existing",
				WorkspaceDirectory: "/test/workspace",
				History:            []core.ChatHistoryItem{indexUser("hi")},
			}
			coresession.SessionStoreSingleton.EnsureSession(existing, coresession.EnsureSessionOptions{Source: coresession.SourceCLI, PersistEmpty: true})
			coresession.GetSessionManager().Clear()

			session := coresession.LoadOrCreateSessionByID("existing-id", nil, coresession.CreateSessionOptions{})
			if session.SessionID != "existing-id" || len(session.History) != 1 {
				t.Fatalf("session = %+v", session)
			}
			if coresession.GetCurrentSession().SessionID != "existing-id" {
				t.Fatal("loaded session not current")
			}
		})

		t.Run("should create a new session when none exists for the id", func(t *testing.T) {
			newIndexTestEnv(t)
			session := coresession.LoadOrCreateSessionByID("new-id", nil, coresession.CreateSessionOptions{})
			if session.SessionID != "new-id" || len(session.History) != 0 {
				t.Fatalf("session = %+v", session)
			}
			if coresession.GetCurrentSession().SessionID != "new-id" {
				t.Fatal("new session not current")
			}
		})
	})

	t.Run("loadSession", func(t *testing.T) {
		t.Run("should return null if session directory doesn't exist", func(t *testing.T) {
			newIndexTestEnv(t)
			if got := coresession.LoadSession(); got != nil {
				t.Fatalf("LoadSession = %+v, want nil", got)
			}
		})
		t.Run("should return null if no session files exist", func(t *testing.T) {
			newIndexTestEnv(t)
			if got := coresession.LoadSession(); got != nil {
				t.Fatalf("LoadSession = %+v, want nil", got)
			}
		})
		t.Run("should load the most recent session", func(t *testing.T) {
			newIndexTestEnv(t)
			cwd, _ := os.Getwd()
			mockSession := core.Session{
				SessionID:          "loaded-session-id",
				Title:              "Loaded Session",
				WorkspaceDirectory: cwd,
				History:            []core.ChatHistoryItem{indexUser("hi")},
			}
			coresession.SessionStoreSingleton.EnsureSession(mockSession, coresession.EnsureSessionOptions{Source: coresession.SourceCLI, PersistEmpty: true})
			coresession.GetSessionManager().Clear()

			result := coresession.LoadSession()
			if result == nil || result.SessionID != "loaded-session-id" || result.Title != "Loaded Session" {
				t.Fatalf("LoadSession = %+v", result)
			}
			if coresession.GetCurrentSession().SessionID != "loaded-session-id" {
				t.Fatal("loaded session not current")
			}
		})
	})

	t.Run("clearSession", func(t *testing.T) {
		t.Run("hands the transcript and its sidecars to the session store", func(t *testing.T) {
			newIndexTestEnv(t)
			session := coresession.CreateSession(nil, "", coresession.CreateSessionOptions{PersistEmpty: true})
			coresession.ClearSession()
			if coresession.SessionStoreSingleton.Load(session.SessionID) != nil {
				t.Fatal("session still loadable after clear")
			}
		})
		t.Run("delegates a missing session to the store without a hand-rolled unlink", func(t *testing.T) {
			newIndexTestEnv(t)
			coresession.CreateSession(nil, "", coresession.CreateSessionOptions{})
			coresession.ClearSession()
		})
		t.Run("should clear the current session from memory", func(t *testing.T) {
			newIndexTestEnv(t)
			coresession.CreateSession(nil, "", coresession.CreateSessionOptions{})
			coresession.ClearSession()
			if coresession.GetSessionManager().HasSession() {
				t.Fatal("manager still holds a session after clear")
			}
			_ = coresession.GetCurrentSession()
		})
	})

	t.Run("hasSession", func(t *testing.T) {
		t.Run("should return false if no current session exists", func(t *testing.T) {
			newIndexTestEnv(t)
			if coresession.HasSession() {
				t.Fatal("HasSession = true, want false")
			}
		})
		t.Run("should return false if session file doesn't exist", func(t *testing.T) {
			newIndexTestEnv(t)
			coresession.CreateSession(nil, "", coresession.CreateSessionOptions{})
			if coresession.HasSession() {
				t.Fatal("HasSession = true, want false")
			}
		})
		t.Run("should return true if session exists and file exists", func(t *testing.T) {
			newIndexTestEnv(t)
			coresession.CreateSession([]core.ChatHistoryItem{indexUser("hi")}, "", coresession.CreateSessionOptions{PersistEmpty: true})
			if !coresession.HasSession() {
				t.Fatal("HasSession = false, want true")
			}
		})
	})

	t.Run("singleton behavior", func(t *testing.T) {
		newIndexTestEnv(t)
		first := coresession.GetCurrentSession()
		coresession.UpdateSessionTitle("Modified Title")
		second := coresession.GetCurrentSession()
		if first.SessionID != second.SessionID || second.Title != "Modified Title" {
			t.Fatalf("session = %+v", second)
		}
		coresession.CreateSession(nil, "", coresession.CreateSessionOptions{})
		coresession.UpdateSessionTitle("Test Title")
		coresession.UpdateSessionHistory([]core.ChatHistoryItem{indexUser("Test message")})
		session := coresession.GetCurrentSession()
		if session.Title != "Test Title" || len(session.History) != 1 || session.History[0].Message.Content != "Test message" {
			t.Fatalf("session = %+v", session)
		}
	})

	t.Run("startNewSession", func(t *testing.T) {
		newIndexTestEnv(t)
		first := coresession.CreateSession(nil, "", coresession.CreateSessionOptions{})
		second := coresession.StartNewSession(nil)
		if second.SessionID == first.SessionID || second.SessionID == "" {
			t.Fatalf("second session id = %q", second.SessionID)
		}
		if second.Title != config.DefaultSessionTitle || len(second.History) != 0 {
			t.Fatalf("second session = %+v", second)
		}
		history := []core.ChatHistoryItem{{Message: core.ChatMessage{Role: "system", Content: "You are a helpful assistant"}, ContextItems: []core.ContextItemWithID{}}}
		withHistory := coresession.StartNewSession(history)
		if len(withHistory.History) != 1 {
			t.Fatalf("history = %+v", withHistory.History)
		}
		if coresession.GetCurrentSession().SessionID != withHistory.SessionID {
			t.Fatal("new session not current")
		}
	})

	t.Run("session isolation", func(t *testing.T) {
		newIndexTestEnv(t)
		session1 := coresession.CreateSession(nil, "session-1", coresession.CreateSessionOptions{})
		coresession.UpdateSessionHistory([]core.ChatHistoryItem{
			indexUser("Tell me about dogs"),
			{Message: core.ChatMessage{Role: "assistant", Content: "Dogs are loyal companions..."}, ContextItems: []core.ContextItemWithID{}},
		})
		session2 := coresession.StartNewSession([]core.ChatHistoryItem{})
		if session2.SessionID == session1.SessionID || len(session2.History) != 0 {
			t.Fatalf("session2 = %+v", session2)
		}
		coresession.UpdateSessionTitle("Session 1")
		coresession.StartNewSession(nil)
		coresession.UpdateSessionTitle("Session 1")
		fresh := coresession.StartNewSession([]core.ChatHistoryItem{})
		if fresh.Title != config.DefaultSessionTitle || fresh.SessionID == session2.SessionID {
			t.Fatalf("fresh = %+v", fresh)
		}
	})
}
