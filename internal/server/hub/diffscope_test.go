// 文件说明：测试回合快照、统一差异生成、变更回退接口及 turnComplete 事件中的变更负载。
package hub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// writeTurnTestFile 用于在测试工作区写入指定内容并自动创建父目录。
func writeTurnTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// TestTurnSnapshotDiffAndRevert 验证回合前快照、统一差异生成以及接口回退流程。
func TestTurnSnapshotDiffAndRevert(t *testing.T) {
	dataDir := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dataDir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)
	h.SetWorkspaceDir(workspace)

	// 准备回合前的初始文件：一个保持不变，一个将被修改，一个将被删除。
	writeTurnTestFile(t, workspace, "keep.txt", "same\n")
	writeTurnTestFile(t, workspace, "edit.txt", "old line\ncommon\n")
	writeTurnTestFile(t, workspace, "gone.txt", "delete me\n")

	turnID := "turn-100"
	h.beginTurnSnapshot(turnID)

	// 快照目录中应包含回合前文件副本与元数据清单。
	snapDir := filepath.Join(dataDir, "turn-snapshots", turnID)
	if _, err := os.Stat(filepath.Join(snapDir, "meta.json")); err != nil {
		t.Fatalf("meta.json missing: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(snapDir, "files", "edit.txt")); err != nil || string(b) != "old line\ncommon\n" {
		t.Fatalf("pre-turn copy mismatch: %v %q", err, string(b))
	}

	// 模拟回合中的编辑：修改文件、新增文件并删除已有文件。
	writeTurnTestFile(t, workspace, "edit.txt", "new line\ncommon\nadded\n")
	writeTurnTestFile(t, workspace, "new.txt", "hello\n")
	if err := os.Remove(filepath.Join(workspace, "gone.txt")); err != nil {
		t.Fatalf("remove gone.txt: %v", err)
	}

	changes := h.collectTurnChanges(turnID)
	if len(changes) != 3 {
		t.Fatalf("changes = %d, want 3: %+v", len(changes), changes)
	}
	// 变更列表按路径排序，依次为 edit.txt、gone.txt、new.txt。
	edit, gone, added := changes[0], changes[1], changes[2]
	if edit.Path != "edit.txt" || edit.Status != "modified" || edit.Additions != 2 || edit.Deletions != 1 {
		t.Fatalf("edit change mismatch: %+v", edit)
	}
	if !strings.Contains(edit.Diff, "--- a/edit.txt") || !strings.Contains(edit.Diff, "-old line\n") || !strings.Contains(edit.Diff, "+new line\n") || !strings.Contains(edit.Diff, "+added\n") {
		t.Fatalf("edit diff mismatch:\n%s", edit.Diff)
	}
	if gone.Path != "gone.txt" || gone.Status != "deleted" || gone.Deletions != 1 {
		t.Fatalf("deleted change mismatch: %+v", gone)
	}
	if !strings.Contains(gone.Diff, "+++ /dev/null") {
		t.Fatalf("deleted diff header mismatch:\n%s", gone.Diff)
	}
	if added.Path != "new.txt" || added.Status != "added" || added.Additions != 1 {
		t.Fatalf("added change mismatch: %+v", added)
	}
	if !strings.Contains(added.Diff, "--- /dev/null") {
		t.Fatalf("added diff header mismatch:\n%s", added.Diff)
	}

	// 通过 HTTP 接口回退这三个文件，服务端应恢复旧内容并删除新增文件。
	body := `{"turnId":"turn-100","files":["edit.txt","new.txt","gone.txt"]}`
	req := httptest.NewRequest(http.MethodPost, "/api/changes/revert", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.HandleChangesRevert(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("revert status = %d body=%s", rec.Code, rec.Body.String())
	}
	if b, err := os.ReadFile(filepath.Join(workspace, "edit.txt")); err != nil || string(b) != "old line\ncommon\n" {
		t.Fatalf("edit.txt not reverted: %v %q", err, string(b))
	}
	if b, err := os.ReadFile(filepath.Join(workspace, "gone.txt")); err != nil || string(b) != "delete me\n" {
		t.Fatalf("gone.txt not restored: %v %q", err, string(b))
	}
	if _, err := os.Stat(filepath.Join(workspace, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("new.txt should be removed after revert: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(workspace, "keep.txt")); err != nil || string(b) != "same\n" {
		t.Fatalf("keep.txt should be untouched: %v %q", err, string(b))
	}

	// 越界路径与未知回合应被拒绝，不能影响工作区外的文件。
	bad := httptest.NewRequest(http.MethodPost, "/api/changes/revert", strings.NewReader(`{"turnId":"turn-100","files":["../escape.txt"]}`))
	badRec := httptest.NewRecorder()
	h.HandleChangesRevert(badRec, bad)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("traversal revert status = %d, want 400", badRec.Code)
	}
	missing := httptest.NewRequest(http.MethodPost, "/api/changes/revert", strings.NewReader(`{"turnId":"turn-missing","files":["edit.txt"]}`))
	missingRec := httptest.NewRecorder()
	h.HandleChangesRevert(missingRec, missing)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("missing turn status = %d, want 404", missingRec.Code)
	}
}

// TestTurnCompleteIncludesChanges 验证 turnComplete 事件携带 changes 且回合记录持久化差异信息。
func TestTurnCompleteIncludesChanges(t *testing.T) {
	dataDir := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dataDir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)
	h.SetWorkspaceDir(workspace)

	// 注册测试客户端以捕获广播事件。
	c := &Client{send: make(chan []byte, 256), subs: map[string]bool{}}
	h.addClient(c)

	resp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "edit file"})
	sessionID := sessionIDFrom(t, resp)
	h.subscribeChannel(c, protocol.ChannelChat+sessionID)
	turnID := "turn-complete-1"

	// 回合开始前写入初始内容并抓取基线，随后模拟工具编辑。
	writeTurnTestFile(t, workspace, "main.go", "package main\n")
	h.beginTurnSnapshot(turnID)
	writeTurnTestFile(t, workspace, "main.go", "package main\n\nfunc main() {}\n")
	h.finishTurnDuration(sessionID, turnID, "done", 0)

	// 从客户端发送队列中找到 turnComplete 事件并确认 changes 字段结构。
	var complete protocol.Event
	deadline := time.After(2 * time.Second)
	for complete.Method != "chat/turnComplete" {
		select {
		case raw := <-c.send:
			var ev protocol.Event
			if json.Unmarshal(raw, &ev) != nil {
				continue
			}
			if ev.Method == "chat/turnComplete" {
				complete = ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for chat/turnComplete")
		}
	}
	rawChanges, ok := complete.Params["changes"].([]any)
	if !ok || len(rawChanges) != 1 {
		t.Fatalf("turnComplete changes = %#v", complete.Params["changes"])
	}
	first, _ := rawChanges[0].(map[string]any)
	if first["path"] != "main.go" || first["status"] != "modified" {
		t.Fatalf("unexpected change payload: %#v", first)
	}
	if diff, _ := first["diff"].(string); !strings.Contains(diff, "+func main() {}") {
		t.Fatalf("unexpected diff payload: %q", diff)
	}

	// 回合记录应保存 runTurnId 与 changes，供后续 fetchTurns 恢复展示。
	h.mu.Lock()
	s := h.sessions[sessionID]
	last := s.Turns[len(s.Turns)-1]
	h.mu.Unlock()
	if last.Role != "assistant" || last.RunTurnID != turnID || len(last.Changes) != 1 {
		t.Fatalf("stored assistant turn mismatch: %+v", last)
	}
	resp = call(t, h, protocol.MethodFetchTurns, map[string]any{"channel": protocol.ChannelChat + sessionID})
	if resp.Error != nil {
		t.Fatalf("fetchTurns failed: %+v", resp.Error)
	}
	turns := resp.Result.(map[string]any)["turns"].([]any)
	wireLast := turns[len(turns)-1].(map[string]any)
	if wireLast["runTurnId"] != turnID {
		t.Fatalf("wire turn runTurnId = %v, want %s", wireLast["runTurnId"], turnID)
	}
	wireChanges, _ := wireLast["changes"].([]any)
	if len(wireChanges) != 1 {
		t.Fatalf("wire turn changes = %#v", wireLast["changes"])
	}
}
