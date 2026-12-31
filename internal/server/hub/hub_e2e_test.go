// 文件说明：通过真实 WebSocket 连接验证 Hub 的初始化、会话列表、创建、订阅、消息派发与错误处理。
package hub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// e2eMessage 是端到端测试中收发的 JSON-RPC 消息结构。
type e2eMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  map[string]any  `json:"params,omitempty"`
	Result  map[string]any  `json:"result,omitempty"`
	Error   *protocol.Error `json:"error,omitempty"`
}

// e2eClient 封装测试用的 WebSocket 客户端。
type e2eClient struct {
	t    *testing.T
	conn *websocket.Conn
}

// send 发送一条 JSON-RPC 请求。
func (c *e2eClient) send(id int64, method string, params map[string]any) {
	c.t.Helper()
	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	if err := c.conn.WriteJSON(req); err != nil {
		c.t.Fatalf("write %s: %v", method, err)
	}
}

// read 带超时读取并解析一条消息。
func (c *e2eClient) read() e2eMessage {
	c.t.Helper()
	if err := c.conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		c.t.Fatalf("set read deadline: %v", err)
	}
	_, data, err := c.conn.ReadMessage()
	if err != nil {
		c.t.Fatalf("read message: %v", err)
	}
	var msg e2eMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		c.t.Fatalf("unmarshal message %q: %v", data, err)
	}
	return msg
}

// call 发送请求并忽略通知事件，直到收到匹配 ID 的响应。
func (c *e2eClient) call(id int64, method string, params map[string]any) e2eMessage {
	c.t.Helper()
	c.send(id, method, params)
	for {
		msg := c.read()
		if msg.Method != "" {
			continue
		}
		if msg.ID == nil || *msg.ID != id {
			continue
		}
		return msg
	}
}

// waitEvent 等待指定方法且聊天匹配的事件消息。
func (c *e2eClient) waitEvent(method, chat string) map[string]any {
	c.t.Helper()
	for {
		msg := c.read()
		if msg.Method != method {
			continue
		}
		if chat == "" || msg.Params["chat"] == chat {
			return msg.Params
		}
	}
}

// TestHubWebSocketE2E 启动测试 WebSocket 服务并走完主要协议方法。
func TestHubWebSocketE2E(t *testing.T) {
	// 使用临时数据目录并禁用真实 ACP 命令。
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
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	defer conn.Close()
	client := &e2eClient{t: t, conn: conn}

	// 初始化协议并校验协议版本。
	initResp := client.call(1, protocol.MethodInitialize, nil)
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}
	if initResp.Result["protocolVersion"] != protocol.ProtocolVersion {
		t.Fatalf("protocolVersion = %v, want %s", initResp.Result["protocolVersion"], protocol.ProtocolVersion)
	}

	// 会话列表应至少包含一个默认会话。
	listResp := client.call(2, protocol.MethodListSessions, nil)
	if listResp.Error != nil {
		t.Fatalf("listSessions error: %+v", listResp.Error)
	}
	items, _ := listResp.Result["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("listSessions returned no items")
	}

	// 创建新会话并订阅其聊天频道。
	createResp := client.call(3, protocol.MethodCreateSession, map[string]any{"prompt": "e2e chat"})
	if createResp.Error != nil {
		t.Fatalf("createSession error: %+v", createResp.Error)
	}
	session, _ := createResp.Result["session"].(map[string]any)
	sessionID, _ := session["id"].(string)
	if sessionID == "" {
		t.Fatalf("createSession returned no session id: %#v", createResp.Result)
	}
	chatID := protocol.ChannelChat + sessionID

	subResp := client.call(4, protocol.MethodSubscribe, map[string]any{"channel": chatID})
	if subResp.Error != nil {
		t.Fatalf("subscribe error: %+v", subResp.Error)
	}

	// 派发发送消息动作，并等待回合开始、增量输出与完成事件。
	dispatchResp := client.call(5, protocol.MethodDispatchAction, map[string]any{
		"channel": chatID,
		"action":  map[string]any{"type": "sendMessage", "text": "hello over websocket"},
	})
	if dispatchResp.Error != nil {
		t.Fatalf("dispatchAction error: %+v", dispatchResp.Error)
	}

	started := client.waitEvent("chat/turnStarted", sessionID)
	if started["turnId"] == nil || started["turnId"] == "" {
		t.Fatalf("chat/turnStarted missing turnId: %#v", started)
	}
	client.waitEvent("chat/delta", sessionID)
	complete := client.waitEvent("chat/turnComplete", sessionID)
	if complete["turnId"] != started["turnId"] {
		t.Fatalf("turnComplete turnId = %v, want %v", complete["turnId"], started["turnId"])
	}

	// 调用未知方法应返回方法不存在错误。
	unknownResp := client.call(6, "no/such/method", nil)
	if unknownResp.Error == nil {
		t.Fatalf("unknown method returned no error: %#v", unknownResp.Result)
	}
	if unknownResp.Error.Code != protocol.ErrMethodNotFound {
		t.Fatalf("unknown method error code = %d, want %d", unknownResp.Error.Code, protocol.ErrMethodNotFound)
	}
}
