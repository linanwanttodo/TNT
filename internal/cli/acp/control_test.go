// 内置 ACP 控制端的会话表、live 会话转发、外部智能体托管与 socket 桥接测试。
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/protocol"
	"github.com/linanwanttodo/TNT/internal/relay"
)

// TestControlHelperAgent 作为被控外部 ACP 智能体运行（由 startAgent 以子进程启动）。
func TestControlHelperAgent(t *testing.T) {
	if os.Getenv("TNT_FAKE_ACP_AGENT") != "1" {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			if json.Unmarshal(line, &msg) == nil && msg.Method != "" {
				switch msg.Method {
				case "initialize":
					writeFakeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{}}})
				case "session/new":
					writeFakeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"sessionId": "agent-sess-1"}})
				case "session/prompt":
					writeFakeLine(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
						"sessionId": "agent-sess-1",
						"update":    map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "hello from fake"}},
					}})
					writeFakeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"stopReason": "end_turn"}})
				default:
					if len(msg.ID) > 0 {
						writeFakeLine(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{}})
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	os.Exit(0)
}

func writeFakeLine(v any) {
	data, _ := json.Marshal(v)
	_, _ = os.Stdout.Write(append(data, '\n'))
}

// controlClient 是对端 ACP 客户端句柄，收集 session/update 通知。
type controlClient struct {
	conn   *ACPConnection
	mu     sync.Mutex
	events []map[string]any
}

func connectControlClient(control *Control) *controlClient {
	toServerR, toServerW := io.Pipe()
	toClientR, toClientW := io.Pipe()
	control.Serve(&ACPStream{Reader: toServerR, Writer: toClientW})
	app := NewACPApp("test-client")
	client := &controlClient{}
	app.OnNotification("session/update", func(_ context.Context, params json.RawMessage) {
		var payload map[string]any
		if json.Unmarshal(params, &payload) == nil {
			client.mu.Lock()
			client.events = append(client.events, payload)
			client.mu.Unlock()
		}
	})
	client.conn = app.Connect(&ACPStream{Reader: toClientR, Writer: toServerW})
	return client
}

func (c *controlClient) updates() []map[string]any {
	time.Sleep(50 * time.Millisecond)
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]map[string]any{}, c.events...)
}

func TestControlLiveSessionPrompt(t *testing.T) {
	protocol.ResetLiveHubForTesting()
	t.Cleanup(protocol.ResetLiveHubForTesting)
	protocol.LiveHubSingleton.Bind(&protocol.LiveRuntime{
		RuntimeID: "test-live",
		HandleUserMessage: func(text string) {
			go func() {
				protocol.LiveHubSingleton.PublishTurnStarted(text)
				protocol.LiveHubSingleton.PublishContent("done: " + text)
				protocol.LiveHubSingleton.PublishTurnCompleted(protocol.TurnCompletedOptions{Content: "done: " + text})
			}()
		},
		Session: func() protocol.LiveSessionInfo {
			return protocol.LiveSessionInfo{SessionID: "sess-live"}
		},
	})
	control := NewControl(LiveControlSource{
		Session: func() ControlSession {
			return ControlSession{SessionID: "sess-live", Title: "live", CWD: t.TempDir()}
		},
	})
	defer control.Close()

	client := connectControlClient(control)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := client.conn.Request(ctx, "initialize", map[string]any{"protocolVersion": 1}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	listed, err := client.conn.Request(ctx, "session/list", map[string]any{})
	if err != nil {
		t.Fatalf("session/list: %v", err)
	}
	sessions, _ := listed.(map[string]any)["sessions"].([]any)
	if len(sessions) != 1 {
		t.Fatalf("expected one live session, got %#v", listed)
	}
	result, err := client.conn.Request(ctx, "session/prompt", map[string]any{
		"sessionId": "sess-live",
		"prompt":    []any{map[string]any{"type": "text", "text": "hi"}},
	})
	if err != nil {
		t.Fatalf("session/prompt: %v", err)
	}
	if reason, _ := result.(map[string]any)["stopReason"].(string); reason != "end_turn" {
		t.Fatalf("stopReason = %#v", result)
	}
	updates := client.updates()
	found := false
	for _, payload := range updates {
		update, _ := payload["update"].(map[string]any)
		if update["sessionUpdate"] == "agent_message_chunk" {
			content, _ := update["content"].(map[string]any)
			if text, _ := content["text"].(string); strings.Contains(text, "done: hi") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("missing agent_message_chunk update: %#v", updates)
	}
}

func shortControlDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "tnt-acp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func shellTestBinaryPath() string {
	path := os.Args[0]
	if runtime.GOOS == "windows" {
		slash := filepath.ToSlash(path)
		if len(slash) >= 2 && slash[1] == ':' {
			slash = "/" + strings.ToLower(slash[:1]) + slash[2:]
		}
		path = slash
	}
	return "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
}

func TestControlHostsExternalAgent(t *testing.T) {
	command := "TNT_FAKE_ACP_AGENT=1 " + shellTestBinaryPath() + " -test.run=TestControlHelperAgent"
	control := NewControl(LiveControlSource{})
	defer control.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	entry, err := control.startAgent(ctx, t.TempDir(), command)
	if err != nil {
		t.Fatalf("startAgent: %v", err)
	}
	sessions := control.Sessions()
	if len(sessions) != 1 || sessions[0].Kind != "agent" || sessions[0].SessionID != entry.SessionID {
		t.Fatalf("sessions = %#v", sessions)
	}

	client := connectControlClient(control)
	result, err := client.conn.Request(ctx, "session/prompt", map[string]any{
		"sessionId": entry.SessionID,
		"prompt":    []any{map[string]any{"type": "text", "text": "hi"}},
	})
	if err != nil {
		t.Fatalf("session/prompt: %v", err)
	}
	if reason, _ := result.(map[string]any)["stopReason"].(string); reason != "end_turn" {
		t.Fatalf("stopReason = %#v", result)
	}
	updates := client.updates()
	found := false
	for _, payload := range updates {
		update, _ := payload["update"].(map[string]any)
		if update["sessionUpdate"] == "agent_message_chunk" {
			content, _ := update["content"].(map[string]any)
			if text, _ := content["text"].(string); text == "hello from fake" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("missing agent update: %#v", updates)
	}

	if _, err := client.conn.Request(ctx, "session/close", map[string]any{"sessionId": entry.SessionID}); err != nil {
		t.Fatalf("session/close: %v", err)
	}
	if len(control.Sessions()) != 0 {
		t.Fatalf("expected empty session list after close")
	}
}

func TestControlHostSocketAndStandaloneBridge(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix domain sockets are not available on Windows")
	}
	dir := shortControlDir(t)
	t.Setenv("TNT_GLOBAL_DIR", dir)
	t.Cleanup(func() { relay.SetACPSessionsProvider(nil) })

	host, err := StartControlHost(LiveControlSource{
		Session: func() ControlSession {
			return ControlSession{SessionID: "sess-socket", Title: "socket", CWD: dir}
		},
	})
	if err != nil {
		t.Fatalf("StartControlHost: %v", err)
	}
	defer host.Close()

	registered, _ := relay.ACPSessions().([]ControlSession)
	if len(registered) != 1 || registered[0].SessionID != "sess-socket" {
		t.Fatalf("remote session table = %#v", relay.ACPSessions())
	}

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- RunControlCommand([]string{"--socket", ControlSocketPath()}, stdinReader, stdoutWriter, io.Discard)
	}()
	reader := bufio.NewReader(stdoutReader)
	_, _ = stdinWriter.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"session/list","params":{}}` + "\n"))
	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	var response struct {
		Result struct {
			Sessions []ControlSession `json:"sessions"`
		} `json:"result"`
	}
	if err := json.Unmarshal(line, &response); err != nil {
		t.Fatalf("decode response: %v (%s)", err, string(line))
	}
	if len(response.Result.Sessions) != 1 || response.Result.Sessions[0].SessionID != "sess-socket" {
		t.Fatalf("bridged sessions = %#v", response.Result)
	}
	_ = stdinWriter.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("bridge did not exit after stdin closed")
	}
}
