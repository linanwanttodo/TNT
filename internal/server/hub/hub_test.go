// 文件说明：Hub 核心行为测试，覆盖持久化、错误码、资源沙箱、会话操作、重连、ACP 流式输出与取消。
package hub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// int64Ptr 返回 int64 指针，便于构造请求 ID。
func int64Ptr(v int64) *int64 { return &v }

// newTestHub 使用临时数据目录并禁用 ACP 命令创建测试用 Hub。
func newTestHub(t *testing.T) *Hub {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	return newTestHubRaw(t)
}

// call 构造临时客户端直接调用 Hub 处理函数，并读取返回的响应。
func call(t *testing.T, h *Hub, method string, params map[string]any) protocol.Response {
	t.Helper()
	c := &Client{send: make(chan []byte, 128), subs: map[string]bool{}}
	req := protocol.Request{JSONRPC: "2.0", ID: int64Ptr(1), Method: method, Params: params}
	h.handle(c, req)
	select {
	case b := <-c.send:
		var resp protocol.Response
		if err := json.Unmarshal(b, &resp); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		return resp
	case <-time.After(time.Second):
		t.Fatalf("no response to %s", method)
		return protocol.Response{}
	}
}

// sessionIDFrom 从响应结果中提取会话 ID，缺失或出错时使测试失败。
func sessionIDFrom(t *testing.T, resp protocol.Response) string {
	t.Helper()
	if resp.Error != nil {
		t.Fatalf("unexpected error response: %+v", resp.Error)
	}
	result, ok := resp.Result.(map[string]any)
	if !ok {
		t.Fatalf("result is not an object: %#v", resp.Result)
	}
	session, ok := result["session"].(map[string]any)
	if !ok {
		t.Fatalf("result has no session: %#v", resp.Result)
	}
	id, _ := session["id"].(string)
	if id == "" {
		t.Fatalf("session has no id: %#v", session)
	}
	return id
}

// responseErrorCode 断言响应为错误并返回错误码。
func responseErrorCode(t *testing.T, resp protocol.Response) int {
	t.Helper()
	if resp.Error == nil {
		t.Fatalf("expected error response, got result %#v", resp.Result)
	}
	return resp.Error.Code
}

// TestPersistenceRoundTrip 验证创建会话、重命名、归档后状态能够持久化并在重启后恢复。
func TestPersistenceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)

	// 创建会话，并依次派发重命名与归档动作。
	resp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "persist me"})
	if resp.Error != nil {
		t.Fatalf("createSession failed: %+v", resp.Error)
	}
	sessionID := sessionIDFrom(t, resp)
	resp = call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": protocol.ChannelChat + sessionID,
		"action":  map[string]any{"type": "rename", "title": "Renamed task"},
	})
	if resp.Error != nil {
		t.Fatalf("rename failed: %+v", resp.Error)
	}
	resp = call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": protocol.ChannelChat + sessionID,
		"action":  map[string]any{"type": "setArchived", "isArchived": true},
	})
	if resp.Error != nil {
		t.Fatalf("setArchived failed: %+v", resp.Error)
	}

	// 确认状态文件已写出，并创建新的 Hub 实例从磁盘恢复。
	statePath := filepath.Join(dir, "sessions.json")
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("expected persisted state file: %v", err)
	}

	reloaded := newTestHubRaw(t)
	resp = call(t, reloaded, protocol.MethodListSessions, nil)
	if resp.Error != nil {
		t.Fatalf("listSessions failed: %+v", resp.Error)
	}
	items := resp.Result.(map[string]any)["items"].([]any)
	var found map[string]any
	for _, raw := range items {
		s := raw.(map[string]any)
		if s["id"] == sessionID {
			found = s
		}
	}
	if found == nil {
		t.Fatalf("session %s not restored from disk", sessionID)
	}
	if found["title"] != "Renamed task" {
		t.Fatalf("title = %v, want Renamed task", found["title"])
	}
	if archived, _ := found["isArchived"].(bool); !archived {
		t.Fatalf("isArchived not persisted")
	}
}

// TestErrorCodes 验证各类非法请求返回的协议错误码。
func TestErrorCodes(t *testing.T) {
	h := newTestHub(t)

	// 未知方法、未知会话与未知频道应返回各自对应的错误码。
	if code := responseErrorCode(t, call(t, h, "noSuchMethod", nil)); code != protocol.ErrMethodNotFound {
		t.Fatalf("unknown method code = %d, want %d", code, protocol.ErrMethodNotFound)
	}
	if code := responseErrorCode(t, call(t, h, protocol.MethodDisposeSession, map[string]any{"session": "missing"})); code != protocol.ErrSessionNotFound {
		t.Fatalf("dispose unknown session code = %d, want %d", code, protocol.ErrSessionNotFound)
	}
	if code := responseErrorCode(t, call(t, h, protocol.MethodFetchTurns, map[string]any{"channel": protocol.ChannelChat + "missing"})); code != protocol.ErrNotFound {
		t.Fatalf("fetch unknown channel code = %d, want %d", code, protocol.ErrNotFound)
	}
	// 路径穿越、绝对路径等越界资源访问应被拒绝。
	if code := responseErrorCode(t, call(t, h, protocol.MethodResourceRead, map[string]any{"path": "../../etc/passwd"})); code != protocol.ErrPermissionDenied {
		t.Fatalf("traversal read code = %d, want %d", code, protocol.ErrPermissionDenied)
	}
	if code := responseErrorCode(t, call(t, h, protocol.MethodResourceWrite, map[string]any{"path": "a/../../escape.txt", "content": "x"})); code != protocol.ErrPermissionDenied {
		t.Fatalf("traversal write code = %d, want %d", code, protocol.ErrPermissionDenied)
	}
	if code := responseErrorCode(t, call(t, h, protocol.MethodResourceDelete, map[string]any{"path": "/etc/hosts"})); code != protocol.ErrPermissionDenied {
		t.Fatalf("absolute delete code = %d, want %d", code, protocol.ErrPermissionDenied)
	}
	if code := responseErrorCode(t, call(t, h, protocol.MethodResourceRead, map[string]any{"path": "missing.txt"})); code != protocol.ErrNotFound {
		t.Fatalf("missing read code = %d, want %d", code, protocol.ErrNotFound)
	}
	if code := responseErrorCode(t, call(t, h, protocol.MethodAuthenticate, map[string]any{"token": "nope"})); code != protocol.ErrAuthRequired {
		t.Fatalf("authenticate without store code = %d, want %d", code, protocol.ErrAuthRequired)
	}
	// 设置令牌校验器后，非法令牌应被拒绝而合法令牌通过。
	h.SetTokenValidator(func(tok string) bool { return tok == "valid-token" })
	if resp := call(t, h, protocol.MethodAuthenticate, map[string]any{"token": "bad"}); responseErrorCode(t, resp) != protocol.ErrAuthRequired {
		t.Fatalf("bad token not rejected")
	}
	resp := call(t, h, protocol.MethodAuthenticate, map[string]any{"token": "valid-token"})
	if resp.Error != nil {
		t.Fatalf("valid token rejected: %+v", resp.Error)
	}
}

// TestResourceSandbox 验证资源写入、读取与删除均落在工作区沙箱内。
func TestResourceSandbox(t *testing.T) {
	h := newTestHub(t)

	// 写入文件后确认实际落盘位置，再读取并删除，最后确认文件已不存在。
	resp := call(t, h, protocol.MethodResourceWrite, map[string]any{"path": "src/hello.txt", "content": "hi there"})
	if resp.Error != nil {
		t.Fatalf("resourceWrite failed: %+v", resp.Error)
	}
	wantPath := filepath.Join(h.workspaceDir, "src", "hello.txt")
	if b, err := os.ReadFile(wantPath); err != nil || string(b) != "hi there" {
		t.Fatalf("file not written under workspace: %v %q", err, string(b))
	}
	resp = call(t, h, protocol.MethodResourceRead, map[string]any{"path": "src/hello.txt"})
	if resp.Error != nil {
		t.Fatalf("resourceRead failed: %+v", resp.Error)
	}
	if got := resp.Result.(map[string]any)["content"]; got != "hi there" {
		t.Fatalf("content = %v", got)
	}
	resp = call(t, h, protocol.MethodResourceDelete, map[string]any{"path": "src/hello.txt"})
	if resp.Error != nil {
		t.Fatalf("resourceDelete failed: %+v", resp.Error)
	}
	if _, err := os.Stat(wantPath); !os.IsNotExist(err) {
		t.Fatalf("file still exists after delete: %v", err)
	}
}

// TestDisposeSessionAndActions 验证请求输入、完成输入、确认与销毁会话等动作。
func TestDisposeSessionAndActions(t *testing.T) {
	h := newTestHub(t)

	resp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "hello"})
	sessionID := sessionIDFrom(t, resp)
	channel := protocol.ChannelChat + sessionID

	// 依次派发请求输入、完成输入与工具确认动作，然后销毁会话。
	resp = call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": channel,
		"action":  map[string]any{"type": "requestInput", "requestId": "req-1", "request": map[string]any{"message": "choose"}},
	})
	if resp.Error != nil {
		t.Fatalf("requestInput failed: %+v", resp.Error)
	}
	resp = call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": channel,
		"action":  map[string]any{"type": "completeInput", "requestId": "req-1", "response": "answered", "answers": map[string]any{"q": "a"}},
	})
	if resp.Error != nil {
		t.Fatalf("completeInput failed: %+v", resp.Error)
	}
	resp = call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": channel,
		"action":  map[string]any{"type": "confirm", "toolCallId": "tc-1", "approved": false},
	})
	if resp.Error != nil {
		t.Fatalf("confirm failed: %+v", resp.Error)
	}
	resp = call(t, h, protocol.MethodDisposeSession, map[string]any{"session": sessionID})
	if resp.Error != nil {
		t.Fatalf("disposeSession failed: %+v", resp.Error)
	}
	if code := responseErrorCode(t, call(t, h, protocol.MethodFetchTurns, map[string]any{"channel": channel})); code != protocol.ErrNotFound {
		t.Fatalf("disposed session fetch code = %d, want %d", code, protocol.ErrNotFound)
	}
}

// TestDeleteSessionCascade 验证 DeleteSession 会同时删除子会话并在持久化后保持移除状态。
func TestDeleteSessionCascade(t *testing.T) {
	h := newTestHub(t)
	parentID := sessionIDFrom(t, call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "parent"}))
	childResp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "child", "parentChatId": parentID})
	if childResp.Error != nil {
		t.Fatalf("create child failed: %+v", childResp.Error)
	}
	childID := sessionIDFrom(t, childResp)

	ids, ok := h.DeleteSession(parentID)
	if !ok {
		t.Fatalf("DeleteSession returned false for existing session")
	}
	if len(ids) != 2 {
		t.Fatalf("DeleteSession ids = %v, want parent and child", ids)
	}
	// 父会话与子会话都应从集合中移除。
	if _, exists := h.ExportSession(parentID); exists {
		t.Fatalf("parent session still exists after delete")
	}
	if _, exists := h.ExportSession(childID); exists {
		t.Fatalf("child session still exists after delete")
	}
	if _, ok := h.DeleteSession(parentID); ok {
		t.Fatalf("second DeleteSession should report not found")
	}
	if _, ok := h.DeleteSession("  "); ok {
		t.Fatalf("DeleteSession with blank id should report not found")
	}

	// 重新加载后不应恢复已删除会话。
	reloaded := newTestHubRaw(t)
	resp := call(t, reloaded, protocol.MethodListSessions, nil)
	if resp.Error != nil {
		t.Fatalf("listSessions failed: %+v", resp.Error)
	}
	for _, raw := range resp.Result.(map[string]any)["items"].([]any) {
		s := raw.(map[string]any)
		if s["id"] == parentID || s["id"] == childID {
			t.Fatalf("deleted session %v reappeared after reload", s["id"])
		}
	}
}

// TestReconnectUsesServerSeq 验证重连接口按服务端序列号补发动作并报告缺失频道。
func TestReconnectUsesServerSeq(t *testing.T) {
	h := newTestHub(t)
	resp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "one"})
	sessionID := sessionIDFrom(t, resp)
	channel := protocol.ChannelChat + sessionID
	call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": channel,
		"action":  map[string]any{"type": "rename", "title": "two"},
	})

	// 从序列号 0 重连应返回全部已记录动作。
	resp = call(t, h, protocol.MethodReconnect, map[string]any{"serverSeq": 0, "channels": []any{channel}})
	if resp.Error != nil {
		t.Fatalf("reconnect failed: %+v", resp.Error)
	}
	result := resp.Result.(map[string]any)
	actions := result["actions"].([]any)
	if len(actions) == 0 {
		t.Fatalf("expected logged actions after serverSeq 0")
	}
	last := actions[len(actions)-1].(map[string]any)
	seq := last["seq"].(float64)
	resp = call(t, h, protocol.MethodReconnect, map[string]any{"serverSeq": seq})
	actions = resp.Result.(map[string]any)["actions"].([]any)
	if len(actions) != 0 {
		t.Fatalf("expected no actions after latest seq, got %d", len(actions))
	}
	// 不存在的频道应出现在 missing 列表中。
	resp = call(t, h, protocol.MethodReconnect, map[string]any{"serverSeq": 0, "channels": []any{protocol.ChannelChat + "gone"}})
	missing := resp.Result.(map[string]any)["missing"].([]any)
	if len(missing) != 1 || missing[0] != protocol.ChannelChat+"gone" {
		t.Fatalf("expected stale channel in missing, got %v", missing)
	}
}

// TestACPRunnerStreamsAndCancels 使用假 ACP 脚本验证流式事件、工具调用、权限请求与回合落库。
func TestACPRunnerStreamsAndCancels(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("假 ACP 进程是 POSIX shell 脚本，Windows 上无法执行")
	}
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_AUTO_APPROVE", "1")
	// 配置假 ACP 脚本与自动批准开关，并注册事件收集客户端。
	script := writeFakeACPScript(t, dir)
	t.Setenv("BAREZEN_ACP_CMD", script)
	// 以长时间睡眠命令作为 ACP 进程，并收集广播事件。
	h := newTestHubRaw(t)
	events := make(chan protocol.Event, 128)
	c := &Client{send: make(chan []byte, 256), subs: map[string]bool{}}
	h.addClient(c)
	go func() {
		for b := range c.send {
			var ev protocol.Event
			if json.Unmarshal(b, &ev) == nil && ev.Method != "" {
				events <- ev
			}
		}
	}()
	resp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "acp"})
	sessionID := sessionIDFrom(t, resp)
	channel := protocol.ChannelChat + sessionID
	h.subscribeChannel(c, channel)
	call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": channel,
		"action":  map[string]any{"type": "sendMessage", "text": "ping"},
	})
	// 监听事件流直至回合完成，同时校验各类事件的参数内容。
	seen := map[string]bool{}
	var deltas []string
	deadline := time.After(5 * time.Second)
	for !seen["chat/turnComplete"] {
		select {
		case ev := <-events:
			seen[ev.Method] = true
			switch ev.Method {
			case "chat/delta":
				text, _ := ev.Params["content"].(string)
				deltas = append(deltas, text)
			case "chat/reasoning":
				if ev.Params["content"] != "plan" {
					t.Fatalf("unexpected reasoning content: %v", ev.Params)
				}
			case "chat/toolCallStart":
				if ev.Params["toolCallId"] != "tc-1" || ev.Params["toolName"] != "execute" || ev.Params["title"] != "Run ls" {
					t.Fatalf("unexpected toolCallStart: %v", ev.Params)
				}
			case "chat/toolCallComplete":
				result, _ := ev.Params["result"].(map[string]any)
				if ev.Params["toolCallId"] != "tc-1" || result["status"] != "completed" || result["content"] == nil {
					t.Fatalf("unexpected toolCallComplete: %v", ev.Params)
				}
			case "chat/toolCallAuthRequired":
				if ev.Params["toolCallId"] != "tc-1" {
					t.Fatalf("unexpected auth event: %v", ev.Params)
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for turnComplete, seen=%v", seen)
		}
	}
	for _, want := range []string{"chat/delta", "chat/reasoning", "chat/toolCallStart", "chat/toolCallComplete", "chat/toolCallAuthRequired"} {
		if !seen[want] {
			t.Fatalf("missing event %s (seen=%v deltas=%v)", want, seen, deltas)
		}
	}
	if strings.Join(deltas, "") != "ping pong" {
		t.Fatalf("unexpected deltas: %v", deltas)
	}
	// 回合结束后确认助手回复已写入会话回合列表。
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[sessionID]
	if s == nil || len(s.Turns) < 2 || s.Turns[len(s.Turns)-1].Text != "ping pong" {
		t.Fatalf("assistant turn not stored from ACP output: %+v", s)
	}
}

// writeFakeACPScript 生成模拟 ACP 提供方的 Shell 脚本，按 JSON-RPC 协议返回初始化、会话与流式更新。
func writeFakeACPScript(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "fake-acp.sh")
	script := `#!/bin/sh
mode=""
prompt_id=""
while IFS= read -r line; do
  if [ "$mode" = "perm" ]; then
    mode=""
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"fake-session","update":{"sessionUpdate":"tool_call_update","toolCallId":"tc-1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"done"}}]}}}\n'
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"fake-session","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"pong"}}}}\n'
    printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$prompt_id"
    continue
  fi
  id=$(printf '%s\n' "$line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1}}\n' "$id" ;;
    *'"method":"session/new"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"fake-session"}}\n' "$id" ;;
    *'"method":"session/load"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id" ;;
    *'"method":"session/prompt"'*)
      prompt_id="$id"
      printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"fake-session","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"plan"}}}}\n'
      printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"fake-session","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ping "}}}}\n'
      printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"fake-session","update":{"sessionUpdate":"tool_call","toolCallId":"tc-1","title":"Run ls","kind":"execute","status":"in_progress"}}}\n'
      printf '{"jsonrpc":"2.0","id":"perm-1","method":"session/request_permission","params":{"sessionId":"fake-session","toolCall":{"toolCallId":"tc-1","title":"Run ls","kind":"execute"},"options":[{"optionId":"allow-1","name":"Allow","kind":"allow_once"},{"optionId":"deny-1","name":"Deny","kind":"reject_once"}]}}\n'
      mode="perm" ;;
  esac
done
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestACPCancelKillsProcess 验证取消动作会终止挂起的 ACP 进程，广播取消事件并将会话恢复为空闲。
func TestACPCancelKillsProcess(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", `sleep 30`)
	h := newTestHubRaw(t)
	events := make(chan protocol.Event, 128)
	c := &Client{send: make(chan []byte, 256), subs: map[string]bool{}}
	h.addClient(c)
	go func() {
		for b := range c.send {
			var ev protocol.Event
			if json.Unmarshal(b, &ev) == nil && ev.Method != "" {
				events <- ev
			}
		}
	}()
	resp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "acp"})
	sessionID := sessionIDFrom(t, resp)
	channel := protocol.ChannelChat + sessionID
	h.subscribeChannel(c, channel)
	call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": channel,
		"action":  map[string]any{"type": "sendMessage", "text": "hang"},
	})
	// 等待回合开始事件后再发起取消。
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Method == "chat/turnStarted" {
				goto started
			}
		case <-deadline:
			t.Fatalf("turn never started")
		}
	}
started:
	// 派发取消动作并等待取消事件广播。
	resp = call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": channel,
		"action":  map[string]any{"type": "cancel"},
	})
	if resp.Error != nil {
		t.Fatalf("cancel failed: %+v", resp.Error)
	}
	deadline = time.After(3 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Method == "chat/turnCancelled" {
				goto cancelled
			}
		case <-deadline:
			t.Fatalf("turnCancelled not broadcast")
		}
	}
cancelled:
	// 轮询确认运行标记已清理且会话状态恢复为空闲。
	deadline = time.After(3 * time.Second)
	for {
		h.mu.Lock()
		runCount := len(h.runs)
		status := h.sessions[sessionID].Status
		h.mu.Unlock()
		if runCount == 0 {
			if status != "idle" {
				t.Fatalf("after cancel: status=%q", status)
			}
			break
		}
		select {
		case <-deadline:
			t.Fatalf("runner did not stop after cancel: runs=%d", runCount)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// newTestHubRaw 创建测试用 Hub 并注册清理，确保 SQLite 句柄在临时目录清理前释放。
func newTestHubRaw(t *testing.T) *Hub {
	t.Helper()
	h := New()
	t.Cleanup(h.Close)
	return h
}
