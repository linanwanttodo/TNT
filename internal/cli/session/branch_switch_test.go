// 会话分支切换测试：摘要离开的分支、续接、派生、失败兜底与旧格式迁移。
//
// 来源：extensions/cli/src/session/branchSwitch.test.ts
package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func branchUser(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func branchAssistant(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func branchHistoryContents(history []core.ChatHistoryItem) []string {
	out := make([]string, len(history))
	for i, item := range history {
		out[i] = item.Message.Content.(string)
	}
	return out
}

func branchedSession(t *testing.T) core.Session {
	t.Helper()
	coresession.ClearSession()
	session := coresession.GetCurrentSession()
	first := branchUser("one")
	coresession.UpdateSessionHistory([]core.ChatHistoryItem{first, branchAssistant("two")})
	coresession.UpdateSessionHistory([]core.ChatHistoryItem{first, branchAssistant("two again")})
	return session
}

func carryWith(text string) func([]core.ChatHistoryItem) (core.ChatHistoryItem, error) {
	return func([]core.ChatHistoryItem) (core.ChatHistoryItem, error) {
		return branchAssistant(text), nil
	}
}

func randomSessionID() string {
	data := make([]byte, 16)
	_, _ = rand.Read(data)
	return hex.EncodeToString(data[:4]) + "-" + hex.EncodeToString(data[4:6]) + "-" + hex.EncodeToString(data[6:8]) + "-" + hex.EncodeToString(data[8:10]) + "-" + hex.EncodeToString(data[10:])
}

func TestMoveToTreeEntry(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		root := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", root)
		t.Setenv("TNT_TEST_SESSION_ID", "branch-switch-test")
		if got, want := coresession.GetSessionDir(), filepath.Join(root, "sessions"); got != want {
			t.Fatalf("session dir = %q, want %q", got, want)
		}
		coresession.SessionStoreSingleton.ClearAll()
		coresession.ClearSession()
		t.Cleanup(func() {
			coresession.SessionStoreSingleton.ReleaseAll()
			coresession.ClearSession()
		})
		return root
	}

	t.Run("continues from an earlier entry with a summary of the branch it left", func(t *testing.T) {
		setup(t)
		session := branchedSession(t)
		tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
		root := tree.Nodes[0]

		result, err := MoveToTreeEntry(MoveToTreeEntryOptions{TargetID: root.ID, CarryBranch: carryWith("the other branch tried an answer")})
		if err != nil {
			t.Fatal(err)
		}
		contents := branchHistoryContents(result.History)
		if len(contents) != 2 || contents[0] != "one" || !strings.Contains(contents[1], "the other branch tried an answer") {
			t.Fatalf("contents = %v", contents)
		}
		if result.Summarized != 1 || result.HasSummaryError {
			t.Fatalf("result = %+v", result)
		}
		current := branchHistoryContents(coresession.GetCurrentSession().History)
		if strings.Join(current, "|") != strings.Join(contents, "|") {
			t.Fatalf("live history = %v", current)
		}
		loaded := coresession.SessionStoreSingleton.Load(session.SessionID)
		if loaded == nil {
			t.Fatal("session not loaded")
		}
		if got := branchHistoryContents(loaded.Session.History); strings.Join(got, "|") != strings.Join(contents, "|") {
			t.Fatalf("loaded history = %v", got)
		}
	})

	t.Run("makes the next turn continue from the summary", func(t *testing.T) {
		setup(t)
		session := branchedSession(t)
		tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)

		result, err := MoveToTreeEntry(MoveToTreeEntryOptions{TargetID: tree.Nodes[0].ID, CarryBranch: carryWith("brief")})
		if err != nil {
			t.Fatal(err)
		}
		coresession.UpdateSessionHistory(append(append([]core.ChatHistoryItem{}, result.History...), branchUser("new direction")))

		loaded := coresession.SessionStoreSingleton.Load(session.SessionID).Session.History
		contents := branchHistoryContents(loaded)
		if contents[len(contents)-1] != "new direction" {
			t.Fatalf("loaded = %v", contents)
		}
		after := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
		last := after.Nodes[len(after.Nodes)-1]
		var brief *coresession.SessionTreeNode
		for i := range after.Nodes {
			if after.Nodes[i].BranchSummary {
				brief = &after.Nodes[i]
				break
			}
		}
		if brief == nil || last.ParentID == nil || *last.ParentID != brief.ID {
			t.Fatalf("last parent = %v, brief = %+v", last.ParentID, brief)
		}
		if len(contents) != 3 {
			t.Fatalf("contents len = %d (%v)", len(contents), contents)
		}
	})

	t.Run("keeps the abandoned branch readable and can return to it", func(t *testing.T) {
		setup(t)
		session := branchedSession(t)
		tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
		abandonedLeaf := *tree.LeafID

		if _, err := MoveToTreeEntry(MoveToTreeEntryOptions{TargetID: tree.Nodes[0].ID, CarryBranch: carryWith("brief")}); err != nil {
			t.Fatal(err)
		}
		back, err := MoveToTreeEntry(MoveToTreeEntryOptions{TargetID: abandonedLeaf, Mode: "derive"})
		if err != nil {
			t.Fatal(err)
		}
		got := branchHistoryContents(back.History)
		if len(got) != 2 || got[0] != "one" || got[1] != "two again" {
			t.Fatalf("back history = %v", got)
		}
	})

	t.Run("derives without a summary or a model", func(t *testing.T) {
		setup(t)
		session := branchedSession(t)
		tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
		result, err := MoveToTreeEntry(MoveToTreeEntryOptions{TargetID: tree.Nodes[0].ID, Mode: "derive"})
		if err != nil {
			t.Fatal(err)
		}
		if got := branchHistoryContents(result.History); len(got) != 1 || got[0] != "one" {
			t.Fatalf("history = %v", got)
		}
		if result.Summarized != 0 {
			t.Fatalf("summarized = %d", result.Summarized)
		}
		if nodes := coresession.SessionStoreSingleton.ReadTree(session.SessionID).Nodes; len(nodes) != 3 {
			t.Fatalf("nodes = %d", len(nodes))
		}
	})

	t.Run("moves anyway when the branch cannot be summarized", func(t *testing.T) {
		setup(t)
		session := branchedSession(t)
		tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
		result, err := MoveToTreeEntry(MoveToTreeEntryOptions{
			TargetID: tree.Nodes[0].ID,
			CarryBranch: func([]core.ChatHistoryItem) (core.ChatHistoryItem, error) {
				return core.ChatHistoryItem{}, errors.New("provider is down")
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := branchHistoryContents(result.History); len(got) != 1 || got[0] != "one" {
			t.Fatalf("history = %v", got)
		}
		if result.Summarized != 0 || !result.HasSummaryError || result.SummaryError != "provider is down" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("says so when no model is available to summarize", func(t *testing.T) {
		setup(t)
		session := branchedSession(t)
		tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
		result, err := MoveToTreeEntry(MoveToTreeEntryOptions{TargetID: tree.Nodes[0].ID})
		if err != nil {
			t.Fatal(err)
		}
		if !result.HasSummaryError || result.SummaryError == "" {
			t.Fatalf("summary error = %+v", result)
		}
		if got := branchHistoryContents(result.History); len(got) != 1 || got[0] != "one" {
			t.Fatalf("history = %v", got)
		}
	})

	t.Run("refuses to move when the conversation changed under it", func(t *testing.T) {
		setup(t)
		session := branchedSession(t)
		tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
		_, err := MoveToTreeEntry(MoveToTreeEntryOptions{
			TargetID: tree.Nodes[0].ID,
			CarryBranch: func([]core.ChatHistoryItem) (core.ChatHistoryItem, error) {
				coresession.UpdateSessionHistory([]core.ChatHistoryItem{branchUser("interrupting turn")})
				return branchAssistant("brief"), nil
			},
		})
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "changed") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses an entry that is not in the session", func(t *testing.T) {
		setup(t)
		branchedSession(t)
		_, err := MoveToTreeEntry(MoveToTreeEntryOptions{TargetID: "msg-missing"})
		if err == nil || !strings.Contains(err.Error(), "msg-missing") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("branches a session still stored in the flat format", func(t *testing.T) {
		setup(t)
		sessionID := randomSessionID()
		if err := os.MkdirAll(coresession.GetSessionDir(), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TNT_TEST_SESSION_ID", sessionID)
		coresession.ClearSession()
		history := []core.ChatHistoryItem{branchUser("legacy one"), branchAssistant("legacy two")}
		cwd, _ := os.Getwd()
		payload, _ := json.Marshal(map[string]any{
			"sessionId": sessionID, "title": "legacy", "workspaceDirectory": cwd, "history": history,
		})
		if err := os.WriteFile(filepath.Join(coresession.GetSessionDir(), sessionID+".json"), payload, 0o644); err != nil {
			t.Fatal(err)
		}

		tree := coresession.SessionStoreSingleton.ReadTree(sessionID)
		if tree == nil || len(tree.Nodes) != 2 {
			t.Fatalf("tree = %+v", tree)
		}
		target := tree.Nodes[0].ID
		if err := coresession.SessionStoreSingleton.EnsureSession(coresession.GetCurrentSession(), coresession.EnsureSessionOptions{PersistEmpty: true}); err != nil {
			t.Fatal(err)
		}
		result, err := MoveToTreeEntry(MoveToTreeEntryOptions{TargetID: target, Mode: "derive"})
		if err != nil {
			t.Fatal(err)
		}
		if got := branchHistoryContents(result.History); len(got) != 1 || got[0] != "legacy one" {
			t.Fatalf("history = %v", got)
		}
		if _, err := os.Stat(coresession.GetTranscriptPath(sessionID)); err != nil {
			t.Fatalf("transcript missing: %v", err)
		}
		if _, err := os.Stat(filepath.Join(coresession.GetSessionDir(), sessionID+".json.legacy")); err != nil {
			t.Fatalf("legacy backup missing: %v", err)
		}
	})
}
