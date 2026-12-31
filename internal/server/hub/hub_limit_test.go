// 文件说明：测试 Hub WebSocket 对超限消息的拒绝行为及连接可用性。
package hub

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

func dialTestHub(t *testing.T, h *Hub, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// TestHubWebSocketRejectsOversizedMessage 验证超限 WebSocket 消息返回错误且连接与服务保持可用。
func TestHubWebSocketRejectsOversizedMessage(t *testing.T) {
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

	conn := dialTestHub(t, h, srv)
	client := &e2eClient{t: t, conn: conn}
	if resp := client.call(1, protocol.MethodPing, nil); resp.Error != nil {
		t.Fatalf("ping error: %+v", resp.Error)
	}

	// 边界常量必须为 256KB。
	if maxWSMessageBytes != 256*1024 {
		t.Fatalf("maxWSMessageBytes = %d, 期望 256KB", maxWSMessageBytes)
	}

	// 上限以内的较大消息仍可正常处理。
	nearLimit := strings.Repeat("a", maxWSMessageBytes-4096)
	if resp := client.call(2, protocol.MethodPing, map[string]any{"pad": nearLimit}); resp.Error != nil {
		t.Fatalf("接近上限的消息被错误拒绝: %+v", resp.Error)
	}

	// 超过 256KB 的普通消息应返回 JSON-RPC 错误且连接保持可用，而不是使服务崩溃。
	overLimit := strings.Repeat("a", 256*1024+1)
	bigResp := client.call(3, protocol.MethodPing, map[string]any{"pad": overLimit})
	if bigResp.Error == nil {
		t.Fatalf("超限消息应返回错误")
	}
	if bigResp.Error.Code != protocol.ErrInvalidRequest {
		t.Fatalf("超限消息错误码 = %d, 期望 %d", bigResp.Error.Code, protocol.ErrInvalidRequest)
	}
	if resp := client.call(4, protocol.MethodPing, nil); resp.Error != nil {
		t.Fatalf("拒绝超限消息后连接不可用: %+v", resp.Error)
	}

	// 服务仍应可接受新连接。
	conn2 := dialTestHub(t, h, srv)
	client2 := &e2eClient{t: t, conn: conn2}
	if resp := client2.call(1, protocol.MethodPing, nil); resp.Error != nil {
		t.Fatalf("拒绝超限消息后新连接 ping 失败: %+v", resp.Error)
	}
}
