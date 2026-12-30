// 文件说明：实现 AirPair 的 host-events WebSocket 端点，用于向宿主/设备推送
// 鉴权确认、在线状态、连接请求更新与需要关注的会话等实时事件。
package main

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// hostEventsBroker 维护 host-events 订阅者并广播事件。
type hostEventsBroker struct {
	mu      sync.Mutex
	clients map[*hostEventsConn]struct{}
}

// hostEventsConn 表示一个 host-events WebSocket 连接。
type hostEventsConn struct {
	conn *websocket.Conn
	send chan []byte
}

// hostEvents 是全局的 host-events 广播器。
var hostEvents = &hostEventsBroker{clients: map[*hostEventsConn]struct{}{}}

// subscribe 注册一个新连接并返回其句柄。
func (b *hostEventsBroker) subscribe(c *hostEventsConn) {
	b.mu.Lock()
	b.clients[c] = struct{}{}
	b.mu.Unlock()
}

// unsubscribe 移除连接并关闭其发送队列。
func (b *hostEventsBroker) unsubscribe(c *hostEventsConn) {
	b.mu.Lock()
	if _, ok := b.clients[c]; ok {
		delete(b.clients, c)
		close(c.send)
	}
	b.mu.Unlock()
}

// publish 向所有订阅者广播一条事件信封，慢客户端会被跳过。
func (b *hostEventsBroker) publish(eventType string, payload any) {
	data, err := json.Marshal(map[string]any{"type": eventType, "payload": payload})
	if err != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.clients {
		select {
		case c.send <- data:
		default:
		}
	}
}

// hostEventsPublish 是广播事件的包级快捷函数。
func hostEventsPublish(eventType string, payload any) { hostEvents.publish(eventType, payload) }

// handleHostEventsWS 处理 /link-pair/v0/host-events 的 WebSocket 升级与消息循环。
func handleHostEventsWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &hostEventsConn{conn: conn, send: make(chan []byte, 32)}
	hostEvents.subscribe(c)
	defer func() {
		hostEvents.unsubscribe(c)
		_ = conn.Close()
	}()
	// 写循环：把广播事件发送给客户端。
	go func() {
		for msg := range c.send {
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		}
	}()
	// 读循环：处理客户端的 auth 消息并回复 ack。
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var envelope struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(data, &envelope) != nil {
			continue
		}
		if envelope.Type == "auth" {
			// 校验 auth 负载里的令牌；非法令牌直接返回错误并关闭连接。
			var authPayload struct {
				Token string `json:"token"`
			}
			_ = json.Unmarshal(envelope.Payload, &authPayload)
			if !hostEventsTokenValid(authPayload.Token) {
				errFrame, _ := json.Marshal(map[string]any{"type": "error", "payload": map[string]any{"message": "unauthorized"}})
				_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				_ = conn.WriteMessage(websocket.TextMessage, errFrame)
				_ = conn.Close()
				return
			}
			ack := map[string]any{
				"type": "ack",
				"payload": map[string]any{
					"authRefreshBeforeSeconds": 600,
					"serverTime":               time.Now().UnixMilli(),
					"reconnectBackoff":         map[string]any{"baseMs": 500, "maxMs": 30000},
				},
			}
			if raw, err := json.Marshal(ack); err == nil {
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				_ = conn.WriteMessage(websocket.TextMessage, raw)
			}
			// 鉴权通过后立即推送当前在线机器列表。
			hostEventsPublish("machineUpdated", map[string]any{"machine": map[string]any{"machineId": "local", "online": true}})
		}
	}
}
