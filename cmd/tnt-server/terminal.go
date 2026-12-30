// 文件说明：服务端终端 WebSocket 接口，为远程客户端提供基于 PTY 的交互式 shell。
package main

import (
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
	"github.com/linanwanttodo/TNT/internal/server/termpty"
)

// serverTermMessage 与服务端终端 WebSocket 的消息格式保持一致，
// 兼容桌面端 /ws/terminal 的 init/input/output/resize/exit/error 协议。
type serverTermMessage struct {
	Type    string `json:"type"`
	Data    string `json:"data,omitempty"`
	Code    *int   `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Cwd     string `json:"cwd,omitempty"`
	Shell   string `json:"shell,omitempty"`
	ID      string `json:"id,omitempty"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
}

// terminalQueryInt 从查询参数解析正整数，缺失或非法时返回默认值。
func terminalQueryInt(r *http.Request, key string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get(key)))
	if err != nil || n <= 0 || n > 1000 {
		return def
	}
	return n
}

// handleServerTerminal 处理 /ws/terminal：鉴权后升级 WebSocket，
// 启动 PTY shell 并双向转发输入输出，支持 resize 调整窗口尺寸。
func handleServerTerminal(w http.ResponseWriter, r *http.Request, broadcast func(protocol.Event)) {
	// emitTerm 在存在广播函数时发送一条终端事件，供手机端同步终端状态。
	emitTerm := func(method string, payload map[string]any) {
		if broadcast == nil {
			return
		}
		broadcast(protocol.EventMessage(method, payload))
	}
	if _, ok := authorizeWS(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !wsBudget.Acquire() {
		rejectWSBusy(w, r)
		return
	}
	defer wsBudget.Release()
	cols := terminalQueryInt(r, "cols", 80)
	rows := terminalQueryInt(r, "rows", 24)
	sess, err := termpty.Start("", uint16(cols), uint16(rows))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "start terminal: "+err.Error())
		return
	}
	defer sess.Close()
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("server terminal upgrade: %v", err)
		return
	}
	defer conn.Close()

	var writeMu sync.Mutex
	send := func(m serverTermMessage) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(m)
	}
	cwd, _ := os.Getwd()
	shell := termpty.ShellName(sess.Shell)
	_ = send(serverTermMessage{Type: "init", ID: "server", Shell: shell, Cwd: cwd})
	// 终端就绪：广播 claimed / cwdChanged / titleChanged / commandDetectionAvailable。
	emitTerm("terminal/claimed", map[string]any{"terminalId": "server", "channel": protocol.ChannelTerminal + "server"})
	emitTerm("terminal/cwdChanged", map[string]any{"terminalId": "server", "cwd": cwd})
	emitTerm("terminal/titleChanged", map[string]any{"terminalId": "server", "title": shell})
	emitTerm("terminal/commandDetectionAvailable", map[string]any{"terminalId": "server"})

	// 将 PTY 输出持续转发给客户端。
	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := sess.Read(buf)
			if n > 0 {
				data := string(buf[:n])
				_ = send(serverTermMessage{Type: "output", ID: "server", Data: data})
				emitTerm("terminal/data", map[string]any{"terminalId": "server", "data": data})
			}
			if err != nil {
				return
			}
		}
	}()

	// 等待 shell 退出并在退出时通知客户端。
	exitCh := make(chan int, 1)
	go func() {
		code := 0
		if err := sess.Cmd.Wait(); err != nil {
			code = -1
		}
		exitCh <- code
	}()

	// 读取客户端输入与窗口尺寸消息。
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			var m serverTermMessage
			if err := conn.ReadJSON(&m); err != nil {
				return
			}
			switch m.Type {
			case "input":
				if m.Data != "" {
					if _, err := sess.Write([]byte(m.Data)); err != nil {
						return
					}
					emitTerm("terminal/input", map[string]any{"terminalId": "server", "data": m.Data})
					// 输入回车时按命令行启发式广播命令执行事件。
					if strings.HasSuffix(m.Data, "\r") || strings.HasSuffix(m.Data, "\n") {
						emitTerm("terminal/commandExecuted", map[string]any{"terminalId": "server", "commandLine": strings.TrimSpace(m.Data)})
					}
				}
			case "resize":
				_ = sess.Resize(uint16(m.Cols), uint16(m.Rows))
				emitTerm("terminal/resized", map[string]any{"terminalId": "server", "cols": m.Cols, "rows": m.Rows})
			}
		}
	}()

	select {
	case code := <-exitCh:
		_ = send(serverTermMessage{Type: "exit", ID: "server", Code: &code})
		emitTerm("terminal/commandFinished", map[string]any{"terminalId": "server", "exitCode": code})
		emitTerm("terminal/exited", map[string]any{"terminalId": "server", "exitCode": code})
		emitTerm("terminal/cleared", map[string]any{"terminalId": "server"})
	case <-readDone:
		// 客户端断开后结束会话并释放 PTY。
	}
}
