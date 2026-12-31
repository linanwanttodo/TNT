// 文件说明：测试服务端 /ws/terminal 的 PTY 会话输入输出、窗口尺寸调整与退出通知。
package main

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// readServerTermUntil 持续读取终端消息，直到输出累计文本包含全部指定片段或超时。
func readServerTermUntil(t *testing.T, conn *websocket.Conn, wants ...string) string {
	t.Helper()
	var acc strings.Builder
	deadline := time.Now().Add(8 * time.Second)
	done := func(text string) bool {
		for _, w := range wants {
			if !strings.Contains(text, w) {
				return false
			}
		}
		return true
	}
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		var m serverTermMessage
		if err := conn.ReadJSON(&m); err != nil {
			t.Fatalf("read terminal message: %v (output so far: %q)", err, acc.String())
		}
		if m.Type == "output" {
			acc.WriteString(m.Data)
			if done(acc.String()) {
				return acc.String()
			}
		}
	}
	t.Fatalf("terminal output did not contain %v, got %q", wants, acc.String())
	return ""
}

// TestServerTerminalPTY 覆盖 init 握手、命令输出、resize 与 shell 退出。
func TestServerTerminalPTY(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("终端用例依赖 POSIX shell 命令（stty/$(())），Windows 上跳过")
	}
	t.Setenv("SHELL", "/bin/sh")
	mux := http.NewServeMux()
	mux.HandleFunc("/ws/terminal", func(w http.ResponseWriter, r *http.Request) { handleServerTerminal(w, r, nil) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/terminal?cols=100&rows=30"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial server terminal: %v", err)
	}
	defer conn.Close()

	// 首条消息应为 init，包含 shell 与当前目录。
	var initMsg serverTermMessage
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := conn.ReadJSON(&initMsg); err != nil {
		t.Fatalf("read init: %v", err)
	}
	if initMsg.Type != "init" || initMsg.Shell == "" || initMsg.Cwd == "" {
		t.Fatalf("unexpected init message: %+v", initMsg)
	}

	// 输入命令应通过 PTY 执行并回显结果。
	if err := conn.WriteJSON(serverTermMessage{Type: "input", Data: "echo srv-$((40+2)); stty size\n"}); err != nil {
		t.Fatalf("send input: %v", err)
	}
	readServerTermUntil(t, conn, "srv-42", "30 100")

	// resize 后新命令应看到更新后的行列数。
	if err := conn.WriteJSON(serverTermMessage{Type: "resize", Cols: 120, Rows: 40}); err != nil {
		t.Fatalf("send resize: %v", err)
	}
	if err := conn.WriteJSON(serverTermMessage{Type: "input", Data: "stty size\n"}); err != nil {
		t.Fatalf("send second input: %v", err)
	}
	readServerTermUntil(t, conn, "40 120")

	// 退出 shell 应收到 exit 消息且退出码为 0。
	if err := conn.WriteJSON(serverTermMessage{Type: "input", Data: "exit\n"}); err != nil {
		t.Fatalf("send exit: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var m serverTermMessage
		if err := conn.ReadJSON(&m); err != nil {
			t.Fatalf("read exit: %v", err)
		}
		if m.Type == "exit" {
			if m.Code == nil || *m.Code != 0 {
				t.Fatalf("exit message = %+v", m)
			}
			return
		}
	}
	t.Fatalf("exit message not received")
}
