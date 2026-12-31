// 文件说明：测试附件发送落盘、回合中的附件描述与下载接口，以及 MIME 与大小限制。
package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/hub"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// wsTestClient 是附件测试使用的简化 WebSocket JSON-RPC 客户端。
type wsTestClient struct {
	t    *testing.T
	conn *websocket.Conn
}

// wsTestMessage 是测试中读取到的 JSON-RPC 响应结构。
type wsTestMessage struct {
	ID     *int64          `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params map[string]any  `json:"params,omitempty"`
	Result map[string]any  `json:"result,omitempty"`
	Error  *protocol.Error `json:"error,omitempty"`
}

// call 发送请求并等待对应 ID 的响应，忽略期间的事件通知。
func (c *wsTestClient) call(id int64, method string, params map[string]any) wsTestMessage {
	c.t.Helper()
	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	if err := c.conn.WriteJSON(req); err != nil {
		c.t.Fatalf("write %s: %v", method, err)
	}
	for {
		if err := c.conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
			c.t.Fatalf("set read deadline: %v", err)
		}
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			c.t.Fatalf("read message: %v", err)
		}
		var msg wsTestMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			c.t.Fatalf("unmarshal message: %v", err)
		}
		if msg.Method != "" || msg.ID == nil || *msg.ID != id {
			continue
		}
		return msg
	}
}

// newAttachmentTestServer 启动带 Hub、附件路由与 WebSocket 的测试服务。
func newAttachmentTestServer(t *testing.T) (*hub.Hub, *httptest.Server, *wsTestClient, string) {
	t.Helper()
	dir := t.TempDir()
	setTestDataDir(t, dir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := hub.New()
	t.Cleanup(h.Close)
	prev := activeHub()
	setActiveHub(h)
	t.Cleanup(func() { setActiveHub(prev) })

	mux := http.NewServeMux()
	registerAttachmentRoutes(mux)
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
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
	t.Cleanup(func() { conn.Close() })
	return h, srv, &wsTestClient{t: t, conn: conn}, dir
}

// createTestSession 创建一个测试会话并返回其 ID。
func createTestSession(t *testing.T, c *wsTestClient, id int64) string {
	t.Helper()
	resp := c.call(id, protocol.MethodCreateSession, map[string]any{"prompt": "attachment test"})
	if resp.Error != nil {
		t.Fatalf("createSession error: %+v", resp.Error)
	}
	session, _ := resp.Result["session"].(map[string]any)
	sessionID, _ := session["id"].(string)
	if sessionID == "" {
		t.Fatalf("createSession returned no session: %#v", resp.Result)
	}
	return sessionID
}

// TestAttachmentSendFetchAndDownload 验证附件落盘、fetchTurns 描述以及下载接口。
func TestAttachmentSendFetchAndDownload(t *testing.T) {
	_, srv, client, dir := newAttachmentTestServer(t)

	sessionID := createTestSession(t, client, 1)
	chatID := protocol.ChannelChat + sessionID
	payload := []byte("你好，附件内容")
	b64 := base64.StdEncoding.EncodeToString(payload)

	// 发送带文本附件的消息。
	dispatch := client.call(2, protocol.MethodDispatchAction, map[string]any{
		"channel": chatID,
		"action": map[string]any{
			"type": "sendMessage",
			"text": "请查看附件",
			"attachments": []any{map[string]any{
				"name":       "note.txt",
				"mime":       "text/plain",
				"dataBase64": b64,
			}},
		},
	})
	if dispatch.Error != nil {
		t.Fatalf("dispatchAction error: %+v", dispatch.Error)
	}

	// 校验附件文件已写入 data/attachments/<sessionId>/<sha256>.txt。
	sum := sha256.Sum256(payload)
	shaHex := hex.EncodeToString(sum[:])
	storedPath := filepath.Join(dir, "attachments", sessionID, shaHex+".txt")
	raw, err := os.ReadFile(storedPath)
	if err != nil {
		t.Fatalf("read stored attachment %s: %v", storedPath, err)
	}
	if string(raw) != string(payload) {
		t.Fatalf("stored attachment content = %q, want %q", raw, payload)
	}

	// 校验 fetchTurns 返回附件描述。
	turnsResp := client.call(3, protocol.MethodFetchTurns, map[string]any{"channel": chatID})
	if turnsResp.Error != nil {
		t.Fatalf("fetchTurns error: %+v", turnsResp.Error)
	}
	turns, _ := turnsResp.Result["turns"].([]any)
	if len(turns) == 0 {
		t.Fatalf("fetchTurns returned no turns")
	}
	var found map[string]any
	for _, item := range turns {
		turn, _ := item.(map[string]any)
		if turn["role"] != "user" {
			continue
		}
		atts, _ := turn["attachments"].([]any)
		if len(atts) > 0 {
			found, _ = atts[0].(map[string]any)
			break
		}
	}
	if found == nil {
		t.Fatalf("fetchTurns missing attachment descriptor: %#v", turnsResp.Result)
	}
	if found["name"] != "note.txt" || found["mime"] != "text/plain" || found["sha256"] != shaHex {
		t.Fatalf("unexpected attachment descriptor: %#v", found)
	}
	urlStr, _ := found["url"].(string)
	if urlStr != "/api/attachments/"+shaHex {
		t.Fatalf("attachment url = %q", urlStr)
	}

	// 校验 GET /api/attachments/<id> 返回原始内容。
	resp, err := srv.Client().Get(srv.URL + urlStr)
	if err != nil {
		t.Fatalf("GET attachment: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET attachment status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type = %q", ct)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("downloaded content = %q, want %q", got, payload)
	}

	// 校验元数据索引文件已持久化。
	metaRaw, err := os.ReadFile(filepath.Join(dir, "attachments.json"))
	if err != nil || !strings.Contains(string(metaRaw), shaHex) {
		t.Fatalf("attachments.json missing record: err=%v body=%s", err, metaRaw)
	}
}

// TestAttachmentLimits 验证 MIME 白名单、单文件 5MB 与请求 20MB 限制。
func TestAttachmentLimits(t *testing.T) {
	_, _, client, _ := newAttachmentTestServer(t)

	sessionID := createTestSession(t, client, 1)
	chatID := protocol.ChannelChat + sessionID

	// 不允许的 MIME 类型应被拒绝。
	badMime := client.call(2, protocol.MethodDispatchAction, map[string]any{
		"channel": chatID,
		"action": map[string]any{
			"type": "sendMessage",
			"text": "bad mime",
			"attachments": []any{map[string]any{
				"name":       "run.exe",
				"mime":       "application/octet-stream",
				"dataBase64": base64.StdEncoding.EncodeToString([]byte("abc")),
			}},
		},
	})
	if badMime.Error == nil {
		t.Fatalf("disallowed mime was accepted")
	}

	// 单文件超过 5MB 应被拒绝。
	tooBig := make([]byte, hub.MaxAttachmentBytes+1)
	bigResp := client.call(3, protocol.MethodDispatchAction, map[string]any{
		"channel": chatID,
		"action": map[string]any{
			"type": "sendMessage",
			"text": "too big",
			"attachments": []any{map[string]any{
				"name":       "big.txt",
				"mime":       "text/plain",
				"dataBase64": base64.StdEncoding.EncodeToString(tooBig),
			}},
		},
	})
	if bigResp.Error == nil {
		t.Fatalf("oversized single attachment was accepted")
	}

	// 单次请求附件总量超过 20MB 应被拒绝。
	part := make([]byte, 4_300_000)
	partB64 := base64.StdEncoding.EncodeToString(part)
	items := make([]any, 0, 5)
	for i := 0; i < 5; i++ {
		items = append(items, map[string]any{
			"name":       "part.txt",
			"mime":       "text/plain",
			"dataBase64": partB64,
		})
	}
	totalResp := client.call(4, protocol.MethodDispatchAction, map[string]any{
		"channel": chatID,
		"action": map[string]any{
			"type":        "sendMessage",
			"text":        "too many",
			"attachments": items,
		},
	})
	if totalResp.Error == nil {
		t.Fatalf("oversized request attachments were accepted")
	}
}
