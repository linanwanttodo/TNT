// 文件说明：实现手机与宿主之间的 WebSocket 中继：accept 连接请求后发放的
// relaySession 授权同一 sid 下挂一条宿主连接与若干手机连接，消息按方向透传。
package main

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type relayConn struct {
	conn *websocket.Conn
	send chan []byte
	mu   sync.Mutex
	// closed 标记发送队列已关闭，避免重复关闭 channel。
	closed bool
}

func newRelayConn(conn *websocket.Conn) *relayConn {
	return &relayConn{conn: conn, send: make(chan []byte, 64)}
}

func (c *relayConn) enqueue(data []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false
	}
	select {
	case c.send <- data:
		return true
	default:
		return false
	}
}

func (c *relayConn) close() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.send)
	}
	c.mu.Unlock()
	_ = c.conn.Close()
}

// writeLoop 把发送队列中的帧写到 WebSocket，写失败即断开连接。
func (c *relayConn) writeLoop() {
	for msg := range c.send {
		_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			_ = c.conn.Close()
			return
		}
	}
}

type relaySession struct {
	sid       string
	token     string
	sessionID string
	expiresAt time.Time
	host      *relayConn
	phones    map[*relayConn]struct{}
}

type relayBroker struct {
	mu       sync.Mutex
	sessions map[string]*relaySession
}

var relaySessions = &relayBroker{sessions: map[string]*relaySession{}}

// registerRelaySession 记录一份 accept 下发的中继授权。
func registerRelaySession(grant *relaySessionGrant, sessionID string) {
	if grant == nil || grant.SID == "" || grant.Token == "" {
		return
	}
	expiresAt := time.UnixMilli(grant.ExpiresAt)
	if grant.ExpiresAt <= 0 {
		expiresAt = time.Now().Add(relaySessionTTL)
	}
	relaySessions.mu.Lock()
	now := time.Now()
	for sid, session := range relaySessions.sessions {
		if !session.expiresAt.After(now) {
			delete(relaySessions.sessions, sid)
		}
	}
	relaySessions.sessions[grant.SID] = &relaySession{
		sid:       grant.SID,
		token:     grant.Token,
		sessionID: sessionID,
		expiresAt: expiresAt,
		phones:    map[*relayConn]struct{}{},
	}
	relaySessions.mu.Unlock()
}

func relaySessionFor(sid, token string) *relaySession {
	relaySessions.mu.Lock()
	defer relaySessions.mu.Unlock()
	session := relaySessions.sessions[sid]
	if session == nil || !session.expiresAt.After(time.Now()) {
		return nil
	}
	if subtle.ConstantTimeCompare([]byte(session.token), []byte(token)) != 1 {
		return nil
	}
	return session
}

func encodeRelayPresence(key string, value bool) []byte {
	raw, _ := json.Marshal(map[string]any{
		"type":    "presence",
		"payload": map[string]any{key: value},
	})
	return raw
}

// handleRelayWS 处理 /ws?sid=&token=&role=host|phone 的中继连接。
func handleRelayWS(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	sid := strings.TrimSpace(query.Get("sid"))
	token := strings.TrimSpace(query.Get("token"))
	role := strings.ToLower(strings.TrimSpace(query.Get("role")))
	if role == "" {
		role = "phone"
	}
	if sid == "" || token == "" {
		writeErr(w, http.StatusBadRequest, "sid and token required")
		return
	}
	session := relaySessionFor(sid, token)
	if session == nil {
		writeErr(w, http.StatusForbidden, "invalid relay session")
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	rc := newRelayConn(conn)
	go rc.writeLoop()

	relaySessions.mu.Lock()
	if role == "host" {
		if previous := session.host; previous != nil {
			previous.close()
		}
		session.host = rc
	}
	phoneCount := len(session.phones)
	hostConnected := session.host != nil
	if role != "host" {
		session.phones[rc] = struct{}{}
		phoneCount = len(session.phones)
	}
	host := session.host
	phones := make([]*relayConn, 0, len(session.phones))
	for p := range session.phones {
		phones = append(phones, p)
	}
	relaySessions.mu.Unlock()

	if role == "host" {
		rc.enqueue(encodeRelayPresence("phoneConnected", phoneCount > 0))
		for _, phone := range phones {
			phone.enqueue(encodeRelayPresence("hostConnected", true))
		}
	} else {
		rc.enqueue(encodeRelayPresence("hostConnected", hostConnected))
		if host != nil {
			host.enqueue(encodeRelayPresence("phoneConnected", true))
		}
	}

	defer func() {
		rc.close()
		relaySessions.mu.Lock()
		var remainingPhones int
		var remainingHost *relayConn
		if role == "host" {
			if session.host == rc {
				session.host = nil
			}
			remainingHost = session.host
			for p := range session.phones {
				remainingPhones++
				p.enqueue(encodeRelayPresence("hostConnected", remainingHost != nil))
			}
		} else {
			delete(session.phones, rc)
			remainingPhones = len(session.phones)
			remainingHost = session.host
			if remainingHost != nil {
				remainingHost.enqueue(encodeRelayPresence("phoneConnected", remainingPhones > 0))
			}
		}
		_ = remainingHost
		relaySessions.mu.Unlock()
	}()

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if role == "host" {
			relaySessions.mu.Lock()
			targets := make([]*relayConn, 0, len(session.phones))
			for phone := range session.phones {
				targets = append(targets, phone)
			}
			relaySessions.mu.Unlock()
			for _, phone := range targets {
				phone.enqueue(data)
			}
		} else {
			relaySessions.mu.Lock()
			target := session.host
			relaySessions.mu.Unlock()
			if target != nil {
				target.enqueue(data)
			}
		}
	}
}
