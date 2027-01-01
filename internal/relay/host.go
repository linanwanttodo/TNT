// 宿主端 WebSocket 中继客户端：带着 relaySession 授权连接服务端 relay，
// 接收手机消息并回传会话输出，断线后按退避自动重连。
package relay

import (
	"context"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// HostCallbacks 是宿主端中继循环的回调集合。
type HostCallbacks struct {
	// OnUserMessage 收到手机发来的用户输入。
	OnUserMessage func(text string)
	// OnPhonePresence 手机在线状态变化。
	OnPhonePresence func(connected bool)
	// OnConnected 中继连接建立（含重连）。
	OnConnected func()
	// OnStateRequest 手机请求当前会话快照。
	OnStateRequest func()
}

// Host 维护宿主端到服务端中继的连接。
type Host struct {
	grant     Grant
	callbacks HostCallbacks

	writeMu sync.Mutex
	mu      sync.Mutex
	conn    *websocket.Conn
	closed  bool
}

// NewHost 创建宿主端中继，调用 Run 启动连接循环。
func NewHost(grant Grant, callbacks HostCallbacks) *Host {
	return &Host{grant: grant, callbacks: callbacks}
}

// DialURL 生成带授权参数的中继地址。
func (h *Host) DialURL() string {
	return dialURL(h.grant, "host")
}

func dialURL(grant Grant, role string) string {
	parsed, err := url.Parse(grant.RelayURL)
	if err != nil {
		return grant.RelayURL
	}
	query := parsed.Query()
	query.Set("sid", grant.SID)
	query.Set("token", grant.Token)
	query.Set("role", role)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// Run 连接中继并在断开后重连，阻塞到 ctx 结束或 Close 调用。
func (h *Host) Run(ctx context.Context) {
	backoff := 500 * time.Millisecond
	const maxBackoff = 30 * time.Second
	for ctx.Err() == nil {
		conn, _, err := websocket.DefaultDialer.DialContext(ctx, h.DialURL(), nil)
		if err != nil {
			if !sleepContext(ctx, backoff) {
				return
			}
			backoff = minDuration(backoff*2, maxBackoff)
			continue
		}
		backoff = 500 * time.Millisecond
		if !h.setConn(conn) {
			_ = conn.Close()
			return
		}
		if h.callbacks.OnConnected != nil {
			h.callbacks.OnConnected()
		}
		h.readLoop(conn)
		h.clearConn(conn)
		_ = conn.Close()
		if !sleepContext(ctx, backoff) {
			return
		}
	}
}

func (h *Host) readLoop(conn *websocket.Conn) {
	conn.SetReadLimit(4 * 1024 * 1024)
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		frame, err := DecodeFrame(data)
		if err != nil {
			continue
		}
		switch frame.Type {
		case TypeMessage:
			if text := frame.String("text"); text != "" && h.callbacks.OnUserMessage != nil {
				h.callbacks.OnUserMessage(text)
			}
		case TypeStateRequest:
			if h.callbacks.OnStateRequest != nil {
				h.callbacks.OnStateRequest()
			}
		case TypePresence:
			if connected, ok := frame.Bool("phoneConnected"); ok && h.callbacks.OnPhonePresence != nil {
				h.callbacks.OnPhonePresence(connected)
			}
		}
	}
}

func (h *Host) setConn(conn *websocket.Conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.conn = conn
	return true
}

func (h *Host) clearConn(conn *websocket.Conn) {
	h.mu.Lock()
	if h.conn == conn {
		h.conn = nil
	}
	h.mu.Unlock()
}

// Send 发送一条中继帧；未连接时返回 false。
func (h *Host) Send(frame Frame) bool {
	data, err := frame.Encode()
	if err != nil {
		return false
	}
	h.mu.Lock()
	conn := h.conn
	h.mu.Unlock()
	if conn == nil {
		return false
	}
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return conn.WriteMessage(websocket.TextMessage, data) == nil
}

// Close 关闭当前连接并停止后续重连。
func (h *Host) Close() {
	h.mu.Lock()
	h.closed = true
	conn := h.conn
	h.conn = nil
	h.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func sleepContext(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
