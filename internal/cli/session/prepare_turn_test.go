// prepareTurn 系统提示词播种、请求历史剥离与新建会话的 parity 测试。
// 来源：extensions/cli/src/session/prepareTurn.test.ts
package session

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func prepareUser(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func prepareSystem(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "system", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func makePrepareSession(history []core.ChatHistoryItem) *core.Session {
	return &core.Session{
		SessionID:          "prepare-session",
		Title:              "Untitled Session",
		WorkspaceDirectory: "/tmp",
		History:            history,
	}
}

func TestPrepareTurn(t *testing.T) {
	ctx := context.Background()
	restore := func() {
		coresession.SessionStoreSingleton.ReleaseAll()
		coresession.SessionStoreSingleton.ClearAll()
		coresession.GetSessionManager().Clear()
	}
	t.Cleanup(restore)

	t.Run("seeds the system message once and keeps it out of the request", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		session := makePrepareSession([]core.ChatHistoryItem{prepareUser("hello")})

		first := coresession.PrepareTurn(ctx, coresession.PrepareTurnOptions{
			Session:           session,
			SeedSystemMessage: &coresession.SystemMessageSeed{Mode: "default", Rules: []string{}, Headless: true},
		})
		if first.SystemMessage == "" {
			t.Fatal("first.systemMessage is empty")
		}
		if len(first.History) != 1 || first.History[0].Message.Role != "user" {
			t.Fatalf("first.history roles = %+v", first.History)
		}
		if len(session.History) == 0 || session.History[0].Message.Role != "system" {
			t.Fatalf("session history = %+v", session.History)
		}

		second := coresession.PrepareTurn(ctx, coresession.PrepareTurnOptions{
			Session:           session,
			SeedSystemMessage: &coresession.SystemMessageSeed{Mode: "default", Rules: []string{}, Headless: true},
		})
		if second.SystemMessage != first.SystemMessage {
			t.Fatalf("systemMessage changed: %q vs %q", second.SystemMessage, first.SystemMessage)
		}
		if len(session.History) != 2 {
			t.Fatalf("session history len = %d, want 2", len(session.History))
		}
	})

	t.Run("reports a resumed session and strips an existing system item", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		session := makePrepareSession([]core.ChatHistoryItem{prepareSystem("OLD PROMPT"), prepareUser("again")})
		prepared := coresession.PrepareTurn(ctx, coresession.PrepareTurnOptions{Session: session})
		if !prepared.Resumed || prepared.SystemMessage != "OLD PROMPT" || len(prepared.History) != 1 {
			t.Fatalf("prepared = %+v", prepared)
		}
	})

	t.Run("uses the caller's request history after compaction", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		session := makePrepareSession([]core.ChatHistoryItem{prepareSystem("PROMPT"), prepareUser("one"), prepareUser("two")})
		prepared := coresession.PrepareTurn(ctx, coresession.PrepareTurnOptions{
			Session: session,
			History: []core.ChatHistoryItem{prepareUser("two")},
		})
		if len(prepared.History) != 1 || prepared.History[0].Message.Content != "two" {
			t.Fatalf("prepared.History = %+v", prepared.History)
		}
	})

	t.Run("leaves a request history without a system item untouched", func(t *testing.T) {
		history := []core.ChatHistoryItem{prepareUser("one")}
		got := coresession.RequestHistory(history)
		if len(got) != len(history) || &got[0] != &history[0] {
			t.Fatalf("RequestHistory = %+v, want same slice", got)
		}
	})

	t.Run("creates a session when none is given", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		prepared := coresession.PrepareTurn(ctx, coresession.PrepareTurnOptions{
			InitialHistory: []core.ChatHistoryItem{prepareUser("new conversation")},
			Create:         coresession.CreateSessionOptions{PersistEmpty: true},
		})
		if len(prepared.Session.History) != 1 {
			t.Fatalf("session history = %+v", prepared.Session.History)
		}
		if len(prepared.History) != 1 || prepared.History[0].Message.Content != "new conversation" {
			t.Fatalf("prepared.History = %+v", prepared.History)
		}
	})
}
