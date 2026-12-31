// 文件说明：推送队列端到端集成测试，覆盖启动真实 HTTP/WebSocket 服务、连接客户端、
// 注册设备、通过 WebSocket 触发回合完成、推送入队以及管理端派发标记的完整流程。
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/hub"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// pushFlowWSClient 封装集成测试中使用的 WebSocket JSON-RPC 客户端。
type pushFlowWSClient struct {
	t    *testing.T
	conn *websocket.Conn
}

type pushFlowWSMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  map[string]any  `json:"params,omitempty"`
	Result  map[string]any  `json:"result,omitempty"`
	Error   *protocol.Error `json:"error,omitempty"`
}

// send 发送一条 JSON-RPC 请求。
func (c *pushFlowWSClient) send(id int64, method string, params map[string]any) {
	c.t.Helper()
	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	if err := c.conn.WriteJSON(req); err != nil {
		c.t.Fatalf("写入 %s 请求失败: %v", method, err)
	}
}

// read 在超时时间内读取并解析一条消息。
func (c *pushFlowWSClient) read() pushFlowWSMessage {
	c.t.Helper()
	if err := c.conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		c.t.Fatalf("设置读取超时失败: %v", err)
	}
	_, data, err := c.conn.ReadMessage()
	if err != nil {
		c.t.Fatalf("读取 WebSocket 消息失败: %v", err)
	}
	var msg pushFlowWSMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		c.t.Fatalf("解析 WebSocket 消息 %q 失败: %v", data, err)
	}
	return msg
}

// call 发送请求并跳过普通事件，直到收到匹配 ID 的响应。
func (c *pushFlowWSClient) call(id int64, method string, params map[string]any) pushFlowWSMessage {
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

// waitEvent 等待指定方法且属于目标聊天的推送事件。
func (c *pushFlowWSClient) waitEvent(method, chatID string) map[string]any {
	c.t.Helper()
	for {
		msg := c.read()
		if msg.Method != method {
			continue
		}
		if chatID == "" || msg.Params["chat"] == chatID {
			return msg.Params
		}
	}
}

// TestPushQueueEndToEnd 验证推送队列完整链路：
// 启动服务 -> 连接 WebSocket -> 注册设备 -> 触发回合完成 -> 推送入队 -> 管理端派发标记。
func TestPushQueueEndToEnd(t *testing.T) {
	dir := t.TempDir()
	setTestDataDir(t, dir)
	t.Setenv("BAREZEN_WORKSPACE_DIR", filepath.Join(dir, "workspace"))
	// 禁用真实 ACP 命令，让回合走内置模拟回复并正常发出 chat/turnComplete。
	t.Setenv("BAREZEN_ACP_CMD", "")
	t.Setenv("BAREZEN_ADMIN_TOKEN", "test-admin-token")
	t.Setenv("BAREZEN_REQUIRE_AUTH", "off")

	// 创建 Hub 并挂接推送钩子与全局引用。
	h := hub.New()
	t.Cleanup(h.Close)
	h.SetEventHook(handleHubPushEvent)
	prevHub := activeHub()
	setActiveHub(h)
	defer setActiveHub(prevHub)

	// 按主程序方式装配路由并启动真实 HTTP 服务。
	mux := http.NewServeMux()
	registerPublicRateLimitedRoutes(mux, h)
	registerAPIRoutes(mux)
	registerAdminRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// 连接 WebSocket 客户端并完成 initialize 握手。
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("连接 WebSocket %s 失败: %v", wsURL, err)
	}
	defer conn.Close()
	client := &pushFlowWSClient{t: t, conn: conn}

	initResp := client.call(1, protocol.MethodInitialize, nil)
	if initResp.Error != nil {
		t.Fatalf("initialize 失败: %+v", initResp.Error)
	}

	// 通过 POST /api/devices/register 注册推送设备并校验落库结果。
	deviceBody := `{"deviceId":"phone-push-e2e","displayName":"测试手机","platform":"android","token":"fcm-token-e2e","lastSeen":1700000000}`
	deviceResp, err := srv.Client().Post(srv.URL+"/api/devices/register", "application/json", strings.NewReader(deviceBody))
	if err != nil {
		t.Fatalf("注册设备请求失败: %v", err)
	}
	defer deviceResp.Body.Close()
	if deviceResp.StatusCode != http.StatusOK {
		t.Fatalf("注册设备状态码 = %d, 期望 200", deviceResp.StatusCode)
	}
	var registered struct {
		OK     bool       `json:"ok"`
		Device pushDevice `json:"device"`
	}
	if err := json.NewDecoder(deviceResp.Body).Decode(&registered); err != nil {
		t.Fatalf("解析设备注册响应失败: %v", err)
	}
	if !registered.OK || registered.Device.Token != "fcm-token-e2e" || registered.Device.Platform != "android" {
		t.Fatalf("设备注册响应异常: %+v", registered)
	}
	devices := listPushDevices()
	if len(devices) != 1 || devices[0].Token != "fcm-token-e2e" {
		t.Fatalf("设备列表异常: %+v", devices)
	}

	// 创建会话并通过 dispatchAction 触发回合。
	createResp := client.call(2, protocol.MethodCreateSession, map[string]any{"prompt": "推送队列端到端测试"})
	if createResp.Error != nil {
		t.Fatalf("创建会话失败: %+v", createResp.Error)
	}
	session, _ := createResp.Result["session"].(map[string]any)
	sessionID, _ := session["id"].(string)
	if sessionID == "" {
		t.Fatalf("创建会话未返回 session id: %#v", createResp.Result)
	}
	chatID := protocol.ChannelChat + sessionID
	if subResp := client.call(3, protocol.MethodSubscribe, map[string]any{"channel": chatID}); subResp.Error != nil {
		t.Fatalf("订阅会话频道失败: %+v", subResp.Error)
	}

	dispatchResp := client.call(4, protocol.MethodDispatchAction, map[string]any{
		"channel": chatID,
		"action":  map[string]any{"type": "sendMessage", "text": "请执行推送测试回合"},
	})
	if dispatchResp.Error != nil {
		t.Fatalf("触发回合失败: %+v", dispatchResp.Error)
	}

	// 等待客户端收到 chat/turnComplete，确认回合正常结束并触发推送钩子。
	complete := client.waitEvent("chat/turnComplete", sessionID)
	if complete["turnId"] == nil || complete["turnId"] == "" {
		t.Fatalf("turnComplete 缺少 turnId: %#v", complete)
	}

	// 轮询 push_queue 表，等待与本次回合对应的推送记录入队。
	var entry pushRecord
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		db := appDB()
		if db == nil {
			t.Fatalf("无法打开应用数据库")
		}
		list, err := db.ListPushQueue()
		if err != nil {
			t.Fatalf("读取 push_queue 失败: %v", err)
		}
		if len(list) > 0 {
			entry = pushRecord{
				ID: list[0].ID, DeviceID: list[0].DeviceID, Platform: list[0].Platform,
				Title: list[0].Title, Body: list[0].Body, Event: list[0].Event,
				ChatID: list[0].ChatID, Status: list[0].Status,
				CreatedAt: list[0].CreatedAt, DispatchedAt: list[0].DispatchedAt,
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if entry.ID == "" {
		t.Fatalf("push_queue 中未出现推送记录")
	}
	if entry.Event != "chat/turnComplete" || entry.ChatID != sessionID || entry.Status != "queued" {
		t.Fatalf("push_queue 记录异常: %+v", entry)
	}
	if entry.Title != "Task complete" {
		t.Fatalf("push_queue 标题 = %q, 期望 Task complete", entry.Title)
	}

	// 通过管理端队列接口再次确认待发送条目。
	adminClient := srv.Client()
	queueURL := srv.URL + "/api/admin/push/queue"
	httpReq, _ := http.NewRequest(http.MethodGet, queueURL, nil)
	httpReq.Header.Set("Authorization", "Bearer test-admin-token")
	queueResp, err := adminClient.Do(httpReq)
	if err != nil {
		t.Fatalf("查询推送队列请求失败: %v", err)
	}
	defer queueResp.Body.Close()
	if queueResp.StatusCode != http.StatusOK {
		t.Fatalf("查询推送队列状态码 = %d, 期望 200", queueResp.StatusCode)
	}
	var queueBody struct {
		Queue []pushRecord `json:"queue"`
		Total int          `json:"total"`
	}
	if err := json.NewDecoder(queueResp.Body).Decode(&queueBody); err != nil {
		t.Fatalf("解析推送队列响应失败: %v", err)
	}
	if queueBody.Total != 1 || len(queueBody.Queue) != 1 || queueBody.Queue[0].ID != entry.ID {
		t.Fatalf("管理端推送队列异常: %+v", queueBody)
	}

	// 调用 /api/admin/push/dispatch 将条目标记为已派发。
	dispatchURL := srv.URL + "/api/admin/push/dispatch"
	dispatchBody := fmt.Sprintf(`{"id":%q}`, entry.ID)
	httpReq, _ = http.NewRequest(http.MethodPost, dispatchURL, strings.NewReader(dispatchBody))
	httpReq.Header.Set("Authorization", "Bearer test-admin-token")
	httpReq.Header.Set("Content-Type", "application/json")
	dispatchHTTPResp, err := adminClient.Do(httpReq)
	if err != nil {
		t.Fatalf("派发推送队列请求失败: %v", err)
	}
	defer dispatchHTTPResp.Body.Close()
	if dispatchHTTPResp.StatusCode != http.StatusOK {
		t.Fatalf("派发推送队列状态码 = %d, 期望 200", dispatchHTTPResp.StatusCode)
	}
	var dispatchBodyResp struct {
		OK         bool `json:"ok"`
		Dispatched int  `json:"dispatched"`
		Remaining  int  `json:"remaining"`
	}
	if err := json.NewDecoder(dispatchHTTPResp.Body).Decode(&dispatchBodyResp); err != nil {
		t.Fatalf("解析派发响应失败: %v", err)
	}
	if !dispatchBodyResp.OK || dispatchBodyResp.Dispatched != 1 || dispatchBodyResp.Remaining != 0 {
		t.Fatalf("派发响应异常: %+v", dispatchBodyResp)
	}

	// 确认数据库中的记录已变为 dispatched 并写入派发时间戳。
	list, err := appDB().ListPushQueue()
	if err != nil {
		t.Fatalf("派发后读取 push_queue 失败: %v", err)
	}
	if len(list) != 1 || list[0].Status != "dispatched" || list[0].DispatchedAt == 0 {
		t.Fatalf("派发后 push_queue 记录异常: %+v", list)
	}

	// 管理端待发送队列应为空。
	httpReq, _ = http.NewRequest(http.MethodGet, queueURL, nil)
	httpReq.Header.Set("Authorization", "Bearer test-admin-token")
	queueResp2, err := adminClient.Do(httpReq)
	if err != nil {
		t.Fatalf("派发后查询推送队列请求失败: %v", err)
	}
	defer queueResp2.Body.Close()
	if err := json.NewDecoder(queueResp2.Body).Decode(&queueBody); err != nil {
		t.Fatalf("解析派发后推送队列响应失败: %v", err)
	}
	if queueBody.Total != 0 || len(queueBody.Queue) != 0 {
		t.Fatalf("派发后待发送队列未清空: %+v", queueBody)
	}
}
