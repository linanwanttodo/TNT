// 文件说明：测试检查点记录、Git 与非 Git 工作区回退以及检查点 HTTP 接口。
package hub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// gitInit 初始化临时 git 仓库并返回目录。
func gitInit(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "test")
	return dir
}

func gitCommitAll(t *testing.T, dir, msg string) string {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", msg}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse HEAD: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// TestCheckpointRewindRestoresGitWorkspace 验证在临时 git 仓库中，回退能恢复被修改和新增的文件。
func TestCheckpointRewindRestoresGitWorkspace(t *testing.T) {
	ws := gitInit(t)
	writeFile(t, filepath.Join(ws, "a.txt"), "v1")
	writeFile(t, filepath.Join(ws, "sub", "keep.txt"), "keep")
	firstCommit := gitCommitAll(t, ws, "v1")

	dataDir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dataDir)
	t.Setenv("BAREZEN_WORKSPACE_DIR", ws)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)

	// 记录广播事件，用于断言 chat/turnRewound。
	var events []protocol.Event
	h.SetEventHook(func(ev protocol.Event) { events = append(events, ev) })

	s := h.createSessionRecord("checkpoint test", ws, "", "", "")
	// 模拟一次完成的助手回合，应触发检查点记录。
	h.finishTurnDuration(s.ID, "turn-1", "first reply", 0)

	cps := h.Checkpoints(s.ID)
	if len(cps) != 1 {
		t.Fatalf("expected 1 checkpoint, got %d: %+v", len(cps), cps)
	}
	cp := cps[0]
	if cp.Commit != firstCommit {
		t.Fatalf("checkpoint commit = %q, want %q", cp.Commit, firstCommit)
	}
	if cp.Snapshot == "" {
		t.Fatalf("checkpoint snapshot dir is empty")
	}
	if _, err := os.Stat(filepath.Join(cp.Snapshot, "a.txt")); err != nil {
		t.Fatalf("snapshot missing a.txt: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cp.Snapshot, ".git")); err == nil {
		t.Fatalf("snapshot should not contain .git")
	}

	// 第二次回合前改动工作区：修改 a.txt、删除 sub/keep.txt、新增 b.txt，并提交。
	writeFile(t, filepath.Join(ws, "a.txt"), "v2")
	if err := os.Remove(filepath.Join(ws, "sub", "keep.txt")); err != nil {
		t.Fatalf("remove keep.txt: %v", err)
	}
	writeFile(t, filepath.Join(ws, "b.txt"), "new file")
	gitCommitAll(t, ws, "v2")

	// 模拟检查点之后又完成了一个回合。
	h.mu.Lock()
	s.Turns = append(s.Turns, Turn{ID: s.ID + "-t2", Role: "assistant", Text: "second reply", CreatedAt: time.Now().UnixMilli()})
	h.mu.Unlock()

	// 通过 dispatchAction 触发 rewind。
	resp := call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": protocol.ChannelChat + s.ID,
		"action":  map[string]any{"type": "rewind", "chat": s.ID, "turnId": cp.TurnID},
	})
	if resp.Error != nil {
		t.Fatalf("rewind dispatch failed: %+v", resp.Error)
	}
	if got := readFile(t, filepath.Join(ws, "a.txt")); got != "v1" {
		t.Fatalf("a.txt = %q, want v1", got)
	}
	if got := readFile(t, filepath.Join(ws, "sub", "keep.txt")); got != "keep" {
		t.Fatalf("sub/keep.txt = %q, want keep", got)
	}
	if _, err := os.Stat(filepath.Join(ws, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("b.txt should be removed after rewind, stat err = %v", err)
	}
	found := false
	for _, ev := range events {
		if ev.Method == "chat/turnRewound" {
			if ev.Params["chat"] == s.ID && ev.Params["turnId"] == cp.TurnID {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("expected chat/turnRewound event for %s/%s, got %+v", s.ID, cp.TurnID, events)
	}
	// 回退后回合应截断到检查点回合。
	h.mu.Lock()
	remaining := append([]Turn{}, s.Turns...)
	h.mu.Unlock()
	if len(remaining) != 1 || remaining[len(remaining)-1].ID != cp.TurnID {
		t.Fatalf("turns not truncated to checkpoint: %+v", remaining)
	}
}

// TestCheckpointRewindWithoutGit 验证非 git 工作区仅依靠文件快照也能回退。
func TestCheckpointRewindWithoutGit(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, filepath.Join(ws, "config.txt"), "original")

	dataDir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dataDir)
	t.Setenv("BAREZEN_WORKSPACE_DIR", ws)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)

	s := h.createSessionRecord("no git", ws, "", "", "")
	h.finishTurnDuration(s.ID, "turn-1", "reply", 0)
	cps := h.Checkpoints(s.ID)
	if len(cps) != 1 || cps[0].Commit != "" {
		t.Fatalf("expected non-git checkpoint with empty commit, got %+v", cps)
	}
	writeFile(t, filepath.Join(ws, "config.txt"), "changed")
	writeFile(t, filepath.Join(ws, "extra.txt"), "extra")

	resp := call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": protocol.ChannelChat + s.ID,
		"action":  map[string]any{"type": "rewind", "chat": s.ID, "turnId": cps[0].TurnID},
	})
	if resp.Error != nil {
		t.Fatalf("rewind dispatch failed: %+v", resp.Error)
	}
	if got := readFile(t, filepath.Join(ws, "config.txt")); got != "original" {
		t.Fatalf("config.txt = %q, want original", got)
	}
	if _, err := os.Stat(filepath.Join(ws, "extra.txt")); !os.IsNotExist(err) {
		t.Fatalf("extra.txt should be removed, stat err = %v", err)
	}
}

// TestCheckpointsHTTPEndpoint 验证 GET /api/checkpoints?chat=<id> 返回检查点列表。
func TestCheckpointsHTTPEndpoint(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, filepath.Join(ws, "x.txt"), "x")
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	t.Setenv("BAREZEN_WORKSPACE_DIR", ws)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)

	s := h.createSessionRecord("http", ws, "", "", "")
	h.finishTurnDuration(s.ID, "turn-1", "reply", 0)

	req := httptest.NewRequest(http.MethodGet, "/api/checkpoints?chat="+s.ID, nil)
	rec := httptest.NewRecorder()
	h.HandleCheckpoints(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Chat        string       `json:"chat"`
		Checkpoints []Checkpoint `json:"checkpoints"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if payload.Chat != s.ID || len(payload.Checkpoints) != 1 {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	// 缺少 chat 参数应返回 400。
	rec = httptest.NewRecorder()
	h.HandleCheckpoints(rec, httptest.NewRequest(http.MethodGet, "/api/checkpoints", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing chat status = %d", rec.Code)
	}
}
