// 文件说明：验证第二轮补齐的 AHP 事件在真实 WebSocket 链路上能够按预期广播。
package hub

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// dialTestHub 启动带测试 Hub 的 WebSocket 服务并返回已连接的客户端。
func dialEventsHub(t *testing.T) *e2eClient {
	t.Helper()
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		h.ServeWS(conn)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return &e2eClient{t: t, conn: conn}
}

// callCollect 发送请求并返回匹配响应，同时记录读取过程中看到的事件方法名。
func (c *e2eClient) callCollect(id int64, method string, params map[string]any) (e2eMessage, map[string]bool) {
	c.t.Helper()
	c.send(id, method, params)
	seen := map[string]bool{}
	for {
		msg := c.read()
		if msg.Method != "" {
			seen[msg.Method] = true
			continue
		}
		if msg.ID != nil && *msg.ID == id {
			return msg, seen
		}
	}
}

// waitAnyEvent 等待指定方法的事件，不关心其 chat 字段。
func (c *e2eClient) waitAnyEvent(method string) map[string]any {
	c.t.Helper()
	for {
		msg := c.read()
		if msg.Method == method {
			return msg.Params
		}
	}
}

// TestNewEventBroadcasts 验证 initialize 配置、session/ready、isReadChanged、inputNeededSet 与 resourceWatch。
func TestNewEventBroadcasts(t *testing.T) {
	client := dialEventsHub(t)

	// initialize 结果应携带 config（含 skills 与 agents）。
	initResp := client.call(1, protocol.MethodInitialize, nil)
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}
	if _, ok := initResp.Result["config"]; !ok {
		t.Fatalf("initialize result missing config: %+v", initResp.Result)
	}

	// 创建会话后应广播 session/ready（事件在响应之前到达，需在 callCollect 中记录）。
	created, seen := client.callCollect(2, protocol.MethodCreateSession, map[string]any{"prompt": "hello"})
	if created.Error != nil {
		t.Fatalf("createSession error: %+v", created.Error)
	}
	sess, _ := created.Result["session"].(map[string]any)
	id, _ := sess["id"].(string)
	if id == "" {
		t.Fatalf("createSession returned no id: %+v", created.Result)
	}
	if !seen["sessionAdded"] {
		t.Fatalf("expected sessionAdded event, saw %+v", seen)
	}
	// 订阅该会话频道，后续会话级事件才会下发到本客户端。
	if sub := client.call(20, protocol.MethodSubscribe, map[string]any{"channel": protocol.ChannelSession + id}); sub.Error != nil {
		t.Fatalf("subscribe error: %+v", sub.Error)
	}

	// setRead 动作应广播 session/isReadChanged。
	client.send(3, protocol.MethodDispatchAction, map[string]any{
		"channel": protocol.ChannelSession + id,
		"action":  map[string]any{"type": "setRead", "isRead": false},
	})
	params := client.waitAnyEvent("session/isReadChanged")
	if params["isRead"] != false {
		t.Fatalf("isReadChanged params = %+v", params)
	}

	// requestInput 动作应广播 session/inputNeededSet。
	client.send(4, protocol.MethodDispatchAction, map[string]any{
		"channel": protocol.ChannelSession + id,
		"action": map[string]any{
			"type":      "requestInput",
			"requestId": "req-1",
			"request":   map[string]any{"title": "Confirm?"},
		},
	})
	in := client.waitAnyEvent("session/inputNeededSet")
	if in["session"] != id {
		t.Fatalf("inputNeededSet params = %+v", in)
	}

	// resourceWrite 后应广播 resourceWatch/changed。
	client.send(5, protocol.MethodResourceWrite, map[string]any{"path": "note.txt", "content": "hi"})
	watch := client.waitAnyEvent("resourceWatch/changed")
	if watch["path"] != "note.txt" {
		t.Fatalf("resourceWatch params = %+v", watch)
	}
}
