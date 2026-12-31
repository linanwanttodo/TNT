// 从某一步分叉会话的测试：只复制指定步骤之前的对话，不动原会话与文件。
package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestForkSessionFromStep(t *testing.T) {
	tempRoot := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(tempRoot, "tnt"))
	workspace := filepath.Join(tempRoot, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	item := func(role, content, id string) core.ChatHistoryItem {
		return core.ChatHistoryItem{
			Message:   core.ChatMessage{Role: role, Content: content},
			MessageID: id,
		}
	}
	source := core.Session{
		SessionID:          "fork-source",
		Title:              "Source",
		WorkspaceDirectory: workspace,
		History: []core.ChatHistoryItem{
			item("user", "one", "msg-1"),
			item("assistant", "two", "msg-2"),
			item("user", "three", "msg-3"),
		},
	}
	if err := SessionStoreSingleton.EnsureSession(source, EnsureSessionOptions{Source: SourceCLI, PersistEmpty: true}); err != nil {
		t.Fatalf("ensure source session: %v", err)
	}
	workFile := filepath.Join(workspace, "keep.txt")
	if err := os.WriteFile(workFile, []byte("do not touch\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	forked, err := ForkSessionFromStep(ForkSessionFromStepOptions{
		SessionID:    "fork-source",
		StepID:       "msg-2",
		NewSessionID: "fork-child",
	})
	if err != nil {
		t.Fatalf("fork err = %v", err)
	}
	if forked.SessionID != "fork-child" || len(forked.History) != 2 {
		t.Fatalf("forked = %+v", forked)
	}
	if forked.History[0].MessageID != "msg-1" || forked.History[1].MessageID != "msg-2" {
		t.Fatalf("forked history = %+v", forked.History)
	}
	if forked.WorkspaceDirectory != workspace || forked.Title != "Source" {
		t.Fatalf("forked metadata = %+v", forked)
	}

	reloadedSource := LoadSessionByID("fork-source")
	if reloadedSource == nil || len(reloadedSource.History) != 3 {
		t.Fatalf("source session changed: %+v", reloadedSource)
	}
	reloadedFork := LoadSessionByID("fork-child")
	if reloadedFork == nil || len(reloadedFork.History) != 2 {
		t.Fatalf("forked session not persisted: %+v", reloadedFork)
	}
	data, err := os.ReadFile(workFile)
	if err != nil || string(data) != "do not touch\n" {
		t.Fatalf("worktree changed: %q, %v", string(data), err)
	}

	if _, err := ForkSessionFromStep(ForkSessionFromStepOptions{SessionID: "fork-source", StepID: "missing"}); err == nil {
		t.Fatal("unknown step should fail")
	}
	if _, err := ForkSessionFromStep(ForkSessionFromStepOptions{SessionID: "missing", StepID: "msg-1"}); err == nil {
		t.Fatal("unknown session should fail")
	}
}
