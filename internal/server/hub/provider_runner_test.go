// 文件说明：测试按所选提供方启动对应 ACP 命令、缺少二进制时的快速失败与命令覆盖优先级。
package hub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// writeProviderFakeACP 写入一个最小 ACP 假进程并命名为指定二进制。
// 该脚本响应 initialize/session/new/session/prompt，并回传一段固定文本。
func writeProviderFakeACP(t *testing.T, dir, binary string) {
	t.Helper()
	// 脚本模拟 ACP 协议握手与消息流。
	script := `#!/bin/sh
while IFS= read -r line; do
  id=$(printf '%s\n' "$line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*) printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1}}\n' "$id" ;;
    *'"method":"session/new"'*) printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"provider-session"}}\n' "$id" ;;
    *'"method":"session/load"'*) printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id" ;;
    *'"method":"session/prompt"'*)
      printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"provider-session","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"provider ok"}}}}\n'
      printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id" ;;
  esac
done
`
	// 写入带执行权限的假二进制文件。
	path := filepath.Join(dir, binary)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake provider binary: %v", err)
	}
}

// collectHubEvents 注册一个测试客户端并把广播事件转发到通道。
// 调用方负责在测试结束时通过 cleanup 断开该客户端。
func collectHubEvents(t *testing.T, h *Hub) (chan protocol.Event, *Client) {
	t.Helper()
	// 使用带缓冲通道接收事件，避免阻塞 hub 广播。
	events := make(chan protocol.Event, 256)
	c := &Client{send: make(chan []byte, 512), subs: map[string]bool{}}
	h.addClient(c)
	go func() {
		for b := range c.send {
			var ev protocol.Event
			if json.Unmarshal(b, &ev) == nil && ev.Method != "" {
				events <- ev
			}
		}
	}()
	return events, c
}

// waitHubEvent 等待指定方法名与聊天标识的事件，超时则使测试失败。
func waitHubEvent(t *testing.T, events chan protocol.Event, method, chatID string) protocol.Event {
	t.Helper()
	// 在限定时间内轮询事件通道。
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Method == method && (chatID == "" || ev.Params["chat"] == chatID) {
				return ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %s", method)
		}
	}
}

// TestProviderRunnerUsesSelectedAgentCommand 验证选中提供方时启动对应二进制。
func TestProviderRunnerUsesSelectedAgentCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("假 ACP 二进制是 POSIX shell 脚本，Windows 上无法按提供方解析并执行")
	}
	// 准备假二进制目录并前置到 PATH，同时保留 sh 等系统命令。
	dir := t.TempDir()
	writeProviderFakeACP(t, dir, "codex-acp")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)
	events, client := collectHubEvents(t, h)

	// 显式选择对应 provider 创建会话并发送消息。
	resp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "provider test", "agentId": "codex"})
	sessionID := sessionIDFrom(t, resp)
	chat := protocol.ChannelChat + sessionID
	h.subscribeChannel(client, chat)
	resp = call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": chat,
		"action":  map[string]any{"type": "sendMessage", "text": "hello"},
	})
	if resp.Error != nil {
		t.Fatalf("sendMessage failed: %+v", resp.Error)
	}

	// 假二进制回传 provider ok，说明运行器使用了对应 provider 的 ACP 命令。
	var got string
	deadline := time.After(5 * time.Second)
	for done := false; !done; {
		select {
		case ev := <-events:
			if ev.Params["chat"] != sessionID {
				continue
			}
			switch ev.Method {
			case "chat/delta":
				text, _ := ev.Params["content"].(string)
				got += text
			case "session/creationFailed":
				t.Fatalf("unexpected creation failure: %v", ev.Params)
			case "chat/turnComplete":
				done = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for provider turn, got %q", got)
		}
	}
	if got != "provider ok" {
		t.Fatalf("provider output = %q, want provider ok", got)
	}
}

// TestProviderRunnerMissingBinaryFailsFast 验证二进制缺失时立即上报创建失败。
func TestProviderRunnerMissingBinaryFailsFast(t *testing.T) {
	// 使用空 PATH 确保所选提供方二进制不存在。
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)
	events, client := collectHubEvents(t, h)

	// 显式选择 gemini 后发送消息，应在短时间内收到失败事件并结束回合。
	resp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "missing binary", "agentId": "gemini"})
	sessionID := sessionIDFrom(t, resp)
	chat := protocol.ChannelChat + sessionID
	h.subscribeChannel(client, chat)
	call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": chat,
		"action":  map[string]any{"type": "sendMessage", "text": "hello"},
	})

	failed := waitHubEvent(t, events, "session/creationFailed", sessionID)
	msg, _ := failed.Params["message"].(string)
	if msg == "" {
		t.Fatalf("creation failure lacks message: %v", failed.Params)
	}
	turnDone := waitHubEvent(t, events, "chat/turnComplete", sessionID)
	if turnDone.Params["turnId"] == nil {
		t.Fatalf("turnComplete lacks turnId: %v", turnDone.Params)
	}
	// 会话状态应回到 idle，不能被卡在 running。
	h.mu.Lock()
	status := h.sessions[sessionID].Status
	h.mu.Unlock()
	if status != "idle" {
		t.Fatalf("session status = %q, want idle", status)
	}
}

// TestProviderRunnerEnvOverrideWins 验证 BAREZEN_ACP_CMD 始终覆盖提供方命令。
func TestProviderRunnerEnvOverrideWins(t *testing.T) {
	// 使用系统 PATH 保证 sh 可用，同时设置覆盖命令。
	dir := t.TempDir()
	writeProviderFakeACP(t, dir, "override-acp")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", filepath.Join(dir, "override-acp"))
	h := newTestHubRaw(t)
	events, client := collectHubEvents(t, h)

	// 即使显式选择未安装的 provider，也应通过覆盖命令成功运行。
	resp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "override", "agentId": "claude-code"})
	sessionID := sessionIDFrom(t, resp)
	chat := protocol.ChannelChat + sessionID
	h.subscribeChannel(client, chat)
	call(t, h, protocol.MethodDispatchAction, map[string]any{
		"channel": chat,
		"action":  map[string]any{"type": "sendMessage", "text": "hi"},
	})
	complete := waitHubEvent(t, events, "chat/turnComplete", sessionID)
	if complete.Params["turnId"] == nil {
		t.Fatalf("turnComplete lacks turnId: %v", complete.Params)
	}
}
