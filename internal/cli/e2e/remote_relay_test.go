package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"

	"github.com/linanwanttodo/TNT/internal/relay"
)

type tuiOutputBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *tuiOutputBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *tuiOutputBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func httpJSON(t *testing.T, method, url string, body any) map[string]any {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		t.Fatalf("%s %s = %d: %s", method, url, resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return out
}

func TestE2ERemoteRelayClosedLoop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("pty is not supported on Windows")
	}
	root, _ := filepath.Abs(filepath.Join("..", "..", ".."))
	serverBin := filepath.Join(t.TempDir(), "tnt-server")
	if runtime.GOOS == "windows" {
		serverBin += ".exe"
	}
	build := exec.Command("go", "build", "-o", serverBin, "./cmd/tnt-server")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build server: %v\n%s", err, out)
	}
	port := freeTCPPort(t)
	server := exec.Command(serverBin, "-addr", fmt.Sprintf("127.0.0.1:%d", port))
	server.Env = append(os.Environ(), "BAREZEN_DATA_DIR="+t.TempDir())
	var serverOut bytes.Buffer
	server.Stdout = &serverOut
	server.Stderr = &serverOut
	if err := server.Start(); err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer func() {
		_ = server.Process.Kill()
		_, _ = server.Process.Wait()
	}()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get(base + "/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start: %s", serverOut.String())
		}
		time.Sleep(100 * time.Millisecond)
	}

	// TUI + mock LLM.
	ctx := createTestContext(t)
	setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "PONG-FROM-MOCK"})
	globalDir := filepath.Join(ctx.TestDir, ".tnt")
	t.Setenv("TNT_GLOBAL_DIR", globalDir)

	tuiCtx, cancelTUI := context.WithCancel(context.Background())
	defer cancelTUI()
	tui := exec.CommandContext(tuiCtx, ctx.CLIPath, "--config", ctx.ConfigPath)
	env := buildEnv(ctx.TestDir, []string{"--config", ctx.ConfigPath}, map[string]string{"TERM": "xterm-256color"})
	// buildEnv 未给 TUI 分支设置 TNT_GLOBAL_DIR 时已按 testDir/.tnt 生成。
	tui.Env = env
	ptmx, err := pty.StartWithSize(tui, &pty.Winsize{Rows: 30, Cols: 100})
	if err != nil {
		t.Fatalf("start tui: %v", err)
	}
	var tuiOut tuiOutputBuffer
	go func() { _, _ = io.Copy(&tuiOut, ptmx) }()
	defer func() {
		cancelTUI()
		_ = tui.Process.Kill()
		_, _ = tui.Process.Wait()
		_ = ptmx.Close()
	}()

	// 等待 TUI 写入当前会话指针。
	pointerPath := filepath.Join(globalDir, "remote-session.json")
	var pointer relay.SessionPointer
	deadline = time.Now().Add(15 * time.Second)
	for {
		raw, err := os.ReadFile(pointerPath)
		if err == nil && json.Unmarshal(raw, &pointer) == nil && pointer.SessionID != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("TUI did not write session pointer; output:\n%s", tuiOut.text())
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("TUI session pointer: %+v", pointer)

	// 配对设备 → 连接请求 → accept 拿到 relaySession。
	created := httpJSON(t, http.MethodPost, base+"/link-pair/v0/pairing", map[string]any{})
	code, _ := created["code"].(string)
	claim := httpJSON(t, http.MethodPost, base+"/link-pair/v0/pairing/claim", map[string]any{
		"code": code, "displayName": "Test Phone", "platform": "android",
	})
	device, _ := claim["device"].(map[string]any)
	deviceID, _ := device["id"].(string)
	if deviceID == "" {
		t.Fatalf("claim returned no device: %v", claim)
	}
	request := httpJSON(t, http.MethodPost, base+"/link-pair/v0/connect-requests", map[string]any{
		"deviceId": deviceID, "sessionId": pointer.SessionID,
	})
	requestID, _ := request["requestId"].(string)
	accepted := httpJSON(t, http.MethodPost, base+"/link-pair/v0/connect-requests/"+requestID+"/accept", map[string]any{
		"sessionId": pointer.SessionID,
	})
	relaySession, _ := accepted["relaySession"].(map[string]any)
	sid, _ := relaySession["sid"].(string)
	token, _ := relaySession["token"].(string)
	relayURL, _ := relaySession["relayUrl"].(string)
	if sid == "" || token == "" || relayURL == "" {
		t.Fatalf("accepted relaySession incomplete: %v", accepted)
	}

	// 模拟 `tnt --remote` 写入中继授权。
	if err := relay.WriteGrant(relay.Grant{
		SID: sid, RelayURL: relayURL, Token: token, SessionID: pointer.SessionID,
	}); err != nil {
		t.Fatalf("write grant: %v", err)
	}

	// 模拟手机端 WebSocket 客户端。
	phoneURL := relayURL + "?sid=" + sid + "&token=" + token + "&role=phone"
	phone, _, err := websocket.DefaultDialer.Dial(phoneURL, nil)
	if err != nil {
		t.Fatalf("phone dial %s: %v", phoneURL, err)
	}
	defer phone.Close()

	// 等宿主端（TUI）连上中继。
	_ = phone.SetReadDeadline(time.Now().Add(15 * time.Second))
	hostReady := false
	for !hostReady {
		_, raw, err := phone.ReadMessage()
		if err != nil {
			t.Fatalf("wait hostConnected: %v\nTUI output:\n%s", err, tuiOut.text())
		}
		var frame map[string]any
		_ = json.Unmarshal(raw, &frame)
		if frame["type"] == "presence" {
			if payload, _ := frame["payload"].(map[string]any); payload["hostConnected"] == true {
				hostReady = true
			}
		}
	}
	if err := phone.WriteJSON(map[string]any{
		"type": "message", "payload": map[string]any{"text": "hello from phone"},
	}); err != nil {
		t.Fatalf("phone send: %v", err)
	}

	// 等会话执行并收到输出。
	_ = phone.SetReadDeadline(time.Now().Add(30 * time.Second))
	gotDelta, gotStateWithReply := false, false
	for !gotDelta || !gotStateWithReply {
		_, raw, err := phone.ReadMessage()
		if err != nil {
			t.Fatalf("wait output: %v\nTUI output:\n%s", err, tuiOut.text())
		}
		var frame map[string]any
		_ = json.Unmarshal(raw, &frame)
		if frame["type"] == "event" {
			payload, _ := frame["payload"].(map[string]any)
			if payload["type"] == "content.delta" {
				if delta, _ := payload["delta"].(string); strings.Contains(delta, "PONG") {
					gotDelta = true
				}
			}
		}
		if frame["type"] == "state" {
			if raw, _ := json.Marshal(frame["payload"]); strings.Contains(string(raw), "PONG-FROM-MOCK") {
				gotStateWithReply = true
			}
		}
	}
	t.Log("closed loop OK: phone message -> TUI session -> mock LLM -> events + state back")
}
