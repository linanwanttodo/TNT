// 文件说明：使用内存总线桩验证水平扩展模式下的跨实例广播、在线状态键与会话路由键行为。
package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/bus"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// waitBusKey 在超时时间内轮询总线键值，直到满足期望。
func waitBusKey(t *testing.T, b bus.Bus, key string) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		val, err := b.Get(context.Background(), key)
		if err == nil && val != "" {
			return val
		}
		if time.Now().After(deadline) {
			t.Fatalf("bus key %s not ready", key)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitBusKeyGone 在超时时间内轮询，直到总线键被删除。
func waitBusKeyGone(t *testing.T, b bus.Bus, key string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		val, err := b.Get(context.Background(), key)
		if err == nil && val == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("bus key %s still present", key)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// decodeEvent 从客户端发送通道读取一条事件消息。
func decodeEvent(t *testing.T, c *Client) protocol.Event {
	t.Helper()
	select {
	case raw := <-c.send:
		var ev protocol.Event
		if err := json.Unmarshal(raw, &ev); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		return ev
	case <-time.After(2 * time.Second):
		t.Fatalf("no event received")
		return protocol.Event{}
	}
}

// TestBusBroadcastAcrossHubs 验证两个 Hub 通过共享总线互通广播且不产生回环重复。
func TestBusBroadcastAcrossHubs(t *testing.T) {
	t.Setenv("BAREZEN_REDIS_ADDR", "")
	h1 := newTestHub(t)
	h2 := newTestHub(t)
	shared := bus.NewMemory()
	h1.AttachBus(shared)
	h2.AttachBus(shared)
	defer h1.Close()
	defer h2.Close()

	c1 := &Client{send: make(chan []byte, 16), done: make(chan struct{}), subs: map[string]bool{}, email: "a@example.com"}
	c2 := &Client{send: make(chan []byte, 16), done: make(chan struct{}), subs: map[string]bool{}, email: "b@example.com"}
	h1.addClient(c1)
	h1.subscribeChannel(c1, protocol.ChannelSession+"s-1")
	h2.addClient(c2)
	h2.subscribeChannel(c2, protocol.ChannelSession+"s-1")

	var hook1, hook2 atomic.Int32
	h1.SetEventHook(func(protocol.Event) { hook1.Add(1) })
	h2.SetEventHook(func(protocol.Event) { hook2.Add(1) })

	h1.broadcast(protocol.EventMessage("session/titleChanged", map[string]any{
		"session": "s-1",
		"title":   "共享标题",
	}))

	// 本实例客户端与对端实例客户端都应恰好收到一条事件。
	ev1 := decodeEvent(t, c1)
	ev2 := decodeEvent(t, c2)
	if ev1.Method != "session/titleChanged" || ev2.Method != "session/titleChanged" {
		t.Fatalf("unexpected events: %+v %+v", ev1, ev2)
	}
	if got := ev2.Params["title"]; got != "共享标题" {
		t.Fatalf("peer title = %v", got)
	}
	// 事件钩子只在产生事件的实例上触发一次，避免对端重复推送。
	if hook1.Load() != 1 || hook2.Load() != 0 {
		t.Fatalf("hooks = %d/%d, want 1/0", hook1.Load(), hook2.Load())
	}
	// 等待一小段时间确认没有回环重复事件。
	select {
	case raw := <-c1.send:
		t.Fatalf("unexpected duplicate event on origin: %s", raw)
	case <-time.After(100 * time.Millisecond):
	}
	select {
	case raw := <-c2.send:
		t.Fatalf("unexpected duplicate event on peer: %s", raw)
	case <-time.After(100 * time.Millisecond):
	}
}

// TestPresenceAndSessionRouteKeys 验证在线状态键与路由键随连接、会话生命周期写入与删除。
func TestPresenceAndSessionRouteKeys(t *testing.T) {
	t.Setenv("BAREZEN_REDIS_ADDR", "")
	h := newTestHub(t)
	shared := bus.NewMemory()
	h.AttachBus(shared)
	defer h.Close()

	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		h.ServeWSAs(conn, "alice@example.com")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	// 发送首帧触发会话建立：acceptWS 预读首帧后才登记连接与在线状态。
	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`)); err != nil {
		t.Fatalf("send initialize: %v", err)
	}
	// 连接建立后应写入在线状态键，并可从 OnlineUsers 汇总看到该用户。
	presenceKey := bus.PresenceKey("alice@example.com", h.instanceID)
	if val := waitBusKey(t, shared, presenceKey); val != "1" {
		t.Fatalf("presence value = %q, want 1", val)
	}
	if users := h.OnlineUsers(); len(users) != 1 || users[0] != "alice@example.com" {
		t.Fatalf("online users = %#v", users)
	}

	// 创建会话应写入指向当前实例的路由键。
	resp := call(t, h, protocol.MethodCreateSession, map[string]any{"prompt": "route me"})
	sessionID := sessionIDFrom(t, resp)
	if owner := waitBusKey(t, shared, bus.RouteKey(sessionID)); owner != h.instanceID {
		t.Fatalf("route owner = %q, want %q", owner, h.instanceID)
	}
	if owner := h.SessionOwner(sessionID); owner != h.instanceID {
		t.Fatalf("SessionOwner = %q, want %q", owner, h.instanceID)
	}

	// 删除会话应同步删除路由键。
	dispose := call(t, h, protocol.MethodDisposeSession, map[string]any{"session": sessionID})
	if dispose.Error != nil {
		t.Fatalf("dispose error: %+v", dispose.Error)
	}
	waitBusKeyGone(t, shared, bus.RouteKey(sessionID))
	if owner := h.SessionOwner(sessionID); owner != "" {
		t.Fatalf("SessionOwner after dispose = %q, want empty", owner)
	}

	// 关闭连接后在线状态键应被删除。
	_ = conn.Close()
	waitBusKeyGone(t, shared, presenceKey)
	if users := h.OnlineUsers(); len(users) != 0 {
		t.Fatalf("online users after close = %#v", users)
	}
}

// TestSubscribeRefreshesRouteKey 验证订阅本地会话会重新写入路由键。
func TestSubscribeRefreshesRouteKey(t *testing.T) {
	t.Setenv("BAREZEN_REDIS_ADDR", "")
	h := newTestHub(t)
	shared := bus.NewMemory()
	h.AttachBus(shared)
	defer h.Close()

	c := &Client{send: make(chan []byte, 16), done: make(chan struct{}), subs: map[string]bool{}, email: "bob@example.com"}
	h.mu.Lock()
	h.clients[c] = true
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, c)
		h.mu.Unlock()
	}()

	ch := protocol.ChannelChat + "s-1"
	req := protocol.Request{JSONRPC: "2.0", ID: int64Ptr(1), Method: protocol.MethodSubscribe, Params: map[string]any{"channel": ch}}
	h.handle(c, req)
	if _, ok := <-c.send; !ok {
		t.Fatalf("no subscribe response")
	}
	if owner := waitBusKey(t, shared, bus.RouteKey("s-1")); owner != h.instanceID {
		t.Fatalf("route owner = %q, want %q", owner, h.instanceID)
	}
}

// TestInProcessWithoutBus 验证未启用总线时保持原有的单进程行为。
func TestInProcessWithoutBus(t *testing.T) {
	t.Setenv("BAREZEN_REDIS_ADDR", "")
	h := newTestHub(t)
	if h.bus != nil {
		t.Fatalf("bus should be nil without BAREZEN_REDIS_ADDR")
	}
	c := &Client{send: make(chan []byte, 16), done: make(chan struct{}), subs: map[string]bool{}, email: "local@example.com"}
	h.addClient(c)
	h.subscribeChannel(c, protocol.ChannelSession+"s-1")

	var hooked atomic.Int32
	h.SetEventHook(func(protocol.Event) { hooked.Add(1) })
	h.broadcast(protocol.EventMessage("session/titleChanged", map[string]any{"session": "s-1", "title": "本地"}))
	ev := decodeEvent(t, c)
	if ev.Method != "session/titleChanged" {
		t.Fatalf("unexpected event: %+v", ev)
	}
	if hooked.Load() != 1 {
		t.Fatalf("hook count = %d, want 1", hooked.Load())
	}
	if users := h.OnlineUsers(); len(users) != 1 || users[0] != "local@example.com" {
		t.Fatalf("local online users = %#v", users)
	}
	if owner := h.SessionOwner("s-1"); owner != h.instanceID {
		t.Fatalf("local SessionOwner = %q, want %q", owner, h.instanceID)
	}
	if owner := h.SessionOwner("missing"); owner != "" {
		t.Fatalf("missing SessionOwner = %q, want empty", owner)
	}
}

// TestRedisEnvUnavailableFallsBack 验证 Redis 不可达时 Hub 回退到单进程模式而不是启动失败。
func TestRedisEnvUnavailableFallsBack(t *testing.T) {
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	t.Setenv("BAREZEN_REDIS_ADDR", "127.0.0.1:1")
	h := newTestHubRaw(t)
	if h.bus != nil {
		t.Fatalf("bus should stay nil when redis is unreachable")
	}
}
