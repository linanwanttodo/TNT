// 文件说明：测试设备注册、Hub 事件推送入队与派发，以及管理后台指标与遥测时序接口。
package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/hub"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// TestDeviceRegisterStoresToken 验证设备注册会持久化令牌，重复注册会更新记录，缺少令牌则报错。
func TestDeviceRegisterStoresToken(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)

	// 注册设备并检查写入 push-devices.json 的内容。
	body := `{"deviceId":"phone-1","platform":"android","token":"fcm-token-123","lastSeen":1700000000}`
	rec := testRequest(t, http.HandlerFunc(handleDeviceRegister), http.MethodPost, "/api/devices/register", body, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("register status = %d, body = %s", rec.Code, rec.Body.String())
	}
	raw, err := os.ReadFile(filepath.Join(dir, "push-devices.json"))
	if err != nil {
		t.Fatalf("read push-devices.json: %v", err)
	}
	var list []map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("decode push-devices.json: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("devices = %d, want 1", len(list))
	}
	d := list[0]
	if d["platform"] != "android" || d["token"] != "fcm-token-123" {
		t.Fatalf("stored device = %#v", d)
	}
	if int64(d["lastSeen"].(float64)) != 1700000000 {
		t.Fatalf("lastSeen = %v", d["lastSeen"])
	}

	// 使用相同令牌重新注册应更新已有记录而不是新增。
	update := `{"deviceId":"phone-1","platform":"android","token":"fcm-token-123","lastSeen":1700000123}`
	rec = testRequest(t, http.HandlerFunc(handleDeviceRegister), http.MethodPost, "/api/devices/register", update, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("re-register status = %d", rec.Code)
	}
	if got := len(listPushDevices()); got != 1 {
		t.Fatalf("devices after re-register = %d, want 1", got)
	}

	// 缺少令牌时返回 400。
	if rec := testRequest(t, http.HandlerFunc(handleDeviceRegister), http.MethodPost, "/api/devices/register", `{"platform":"android"}`, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing token status = %d, want 400", rec.Code)
	}
}

// TestHubPushHookEnqueuesAndDispatch 验证关注事件会入队且无关事件被忽略，并校验队列查询与派发。
func TestHubPushHookEnqueuesAndDispatch(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)

	// 发送三类关注事件与一个无关事件，预期只入队三条记录。
	handleHubPushEvent(protocol.EventMessage("chat/turnComplete", map[string]any{"chat": "s-1", "turnId": "turn-1"}))
	handleHubPushEvent(protocol.EventMessage("chat/inputRequested", map[string]any{"chat": "s-2", "requestId": "req-1"}))
	handleHubPushEvent(protocol.EventMessage("chat/toolCallAuthRequired", map[string]any{
		"chat": "s-3", "toolCallId": "tc-1", "auth": map[string]any{"toolName": "terminal"},
	}))
	handleHubPushEvent(protocol.EventMessage("chat/delta", map[string]any{"chat": "s-1", "content": "ignored"}))

	f, err := os.Open(filepath.Join(dir, "push-queue.jsonl"))
	if err != nil {
		t.Fatalf("open push-queue.jsonl: %v", err)
	}
	lines := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			lines++
		}
	}
	f.Close()
	if lines != 3 {
		t.Fatalf("queued lines = %d, want 3", lines)
	}

	// 查询队列并确认回合完成记录的内容与状态。
	queueRec := testRequest(t, http.HandlerFunc(handleAdminPushQueue), http.MethodGet, "/api/admin/push/queue", "", "")
	if queueRec.Code != http.StatusOK {
		t.Fatalf("queue status = %d", queueRec.Code)
	}
	var queueResp struct {
		Queue []pushRecord `json:"queue"`
		Total int          `json:"total"`
	}
	if err := json.Unmarshal(queueRec.Body.Bytes(), &queueResp); err != nil {
		t.Fatalf("decode queue: %v", err)
	}
	if queueResp.Total != 3 || len(queueResp.Queue) != 3 {
		t.Fatalf("pending queue = %d/%d, want 3", queueResp.Total, len(queueResp.Queue))
	}
	var complete *pushRecord
	for i := range queueResp.Queue {
		if queueResp.Queue[i].Event == "chat/turnComplete" {
			complete = &queueResp.Queue[i]
		}
	}
	if complete == nil || complete.ChatID != "s-1" || complete.Status != "queued" {
		t.Fatalf("turnComplete record = %#v", complete)
	}

	// 派发全部记录后队列应清空。
	dispatchRec := testRequest(t, http.HandlerFunc(handleAdminPushDispatch), http.MethodPost, "/api/admin/push/dispatch", "{}", "")
	if dispatchRec.Code != http.StatusOK {
		t.Fatalf("dispatch status = %d, body = %s", dispatchRec.Code, dispatchRec.Body.String())
	}
	var dispatchResp struct {
		Dispatched int `json:"dispatched"`
		Remaining  int `json:"remaining"`
	}
	if err := json.Unmarshal(dispatchRec.Body.Bytes(), &dispatchResp); err != nil {
		t.Fatalf("decode dispatch: %v", err)
	}
	if dispatchResp.Dispatched != 3 || dispatchResp.Remaining != 0 {
		t.Fatalf("dispatch response = %+v", dispatchResp)
	}

	queueRec = testRequest(t, http.HandlerFunc(handleAdminPushQueue), http.MethodGet, "/api/admin/push/queue", "", "")
	if err := json.Unmarshal(queueRec.Body.Bytes(), &queueResp); err != nil {
		t.Fatalf("decode queue after dispatch: %v", err)
	}
	if queueResp.Total != 0 {
		t.Fatalf("pending queue after dispatch = %d, want 0", queueResp.Total)
	}
}

// TestHubEventHookWiredToBroadcast 验证 Hub 广播事件会通过事件钩子写入推送队列。
func TestHubEventHookWiredToBroadcast(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_WORKSPACE_DIR", filepath.Join(dir, "workspace"))

	h := hub.New()
	h.SetEventHook(handleHubPushEvent)
	if _, err := h.CreateSessionAndPrompt("demo", "hello"); err != nil {
		t.Fatalf("CreateSessionAndPrompt: %v", err)
	}
	// 轮询等待异步产生推送记录。
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(listPendingPushes()) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	pending := listPendingPushes()
	if len(pending) == 0 {
		t.Fatalf("hub event did not enqueue a push record")
	}
	if pending[0].Event != "chat/turnComplete" {
		t.Fatalf("queued event = %q, want chat/turnComplete", pending[0].Event)
	}
}

// TestAdminMetrics 验证管理指标接口的各项计数与运行时长字段。
func TestAdminMetrics(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_WORKSPACE_DIR", filepath.Join(dir, "workspace"))

	// 准备测试用户、遥测数据、会话与推送记录。
	seedTestUser("metrics-test@example.com", "pass1234")
	defer dropTestUser("metrics-test@example.com")

	if err := os.WriteFile(filepath.Join(dir, "telemetry.jsonl"), []byte("{\"installationId\":\"a\"}\n{\"installationId\":\"b\"}\n"), 0o600); err != nil {
		t.Fatalf("write telemetry: %v", err)
	}
	handleHubPushEvent(protocol.EventMessage("chat/turnComplete", map[string]any{"chat": "s-1"}))
	handleHubPushEvent(protocol.EventMessage("chat/inputRequested", map[string]any{"chat": "s-2"}))
	if _, _, err := dispatchPushes(nil); err != nil {
		t.Fatalf("dispatchPushes: %v", err)
	}

	prev := activeHub()
	h := hub.New()
	setActiveHub(h)
	defer setActiveHub(prev)

	// 请求指标接口并校验各字段数值。
	rec := testRequest(t, http.HandlerFunc(handleAdminMetrics), http.MethodGet, "/api/admin/metrics", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode metrics: %v", err)
	}
	if m["totalUsers"].(float64) < 1 {
		t.Fatalf("totalUsers = %v", m["totalUsers"])
	}
	if int(m["totalSessions"].(float64)) != 4 {
		t.Fatalf("totalSessions = %v, want 4", m["totalSessions"])
	}
	if int(m["activeSessions"].(float64)) != 2 {
		t.Fatalf("activeSessions = %v, want 2", m["activeSessions"])
	}
	if int(m["telemetryBatches"].(float64)) != 2 {
		t.Fatalf("telemetryBatches = %v, want 2", m["telemetryBatches"])
	}
	if int(m["pushesQueued"].(float64)) != 2 || int(m["pushesDispatched"].(float64)) != 2 {
		t.Fatalf("push counters = queued %v dispatched %v", m["pushesQueued"], m["pushesDispatched"])
	}
	if _, ok := m["uptime"]; !ok {
		t.Fatalf("metrics missing uptime: %#v", m)
	}
	if rec := testRequest(t, http.HandlerFunc(handleAdminMetrics), http.MethodPost, "/api/admin/metrics", "", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST metrics status = %d, want 405", rec.Code)
	}
}

// TestAdminTelemetryTimeseries 覆盖图表数据接口：按日序列、Top 排行、OS 分布与会话字段。
func TestAdminTelemetryTimeseries(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ADMIN_TOKEN", "test-admin-token")

	lines := strings.Join([]string{
		`{"installationId":"inst-1","os":"linux","entries":[{"agentId":"claude-code","modelId":"m1","requests":2,"tokensIn":100,"tokensOut":50,"os":"linux","day":"2026-12-01"}]}`,
		`{"installationId":"inst-2","entries":[{"agentId":"codex","modelId":"m2","requests":5,"tokensIn":300,"tokensOut":200,"os":"macos","day":"2026-12-02"},{"agentId":"claude-code","modelId":"m1","requests":1,"tokensIn":10,"tokensOut":5,"os":"linux","day":"2026-12-02"}]}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "telemetry.jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatalf("write telemetry: %v", err)
	}

	// 注册管理路由，未带令牌的请求应被拒绝。
	mux := http.NewServeMux()
	registerAdminRoutes(mux)

	unauth := testRequest(t, mux, http.MethodGet, "/api/admin/telemetry/timeseries", "", "")
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated timeseries status = %d, want 401", unauth.Code)
	}

	// 携带管理令牌请求时序接口，并校验序列排序与聚合结果。
	rec := testRequest(t, mux, http.MethodGet, "/api/admin/telemetry/timeseries", "", "test-admin-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("timeseries status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Series    []map[string]any `json:"series"`
		TopAgents []map[string]any `json:"topAgents"`
		TopModels []map[string]any `json:"topModels"`
		OSSplit   []map[string]any `json:"osSplit"`
		Sessions  map[string]any   `json:"sessions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode timeseries: %v", err)
	}
	if len(resp.Series) != 2 {
		t.Fatalf("series length = %d, want 2", len(resp.Series))
	}
	if resp.Series[0]["day"] != "2026-12-01" || resp.Series[1]["day"] != "2026-12-02" {
		t.Fatalf("series not sorted ascending by day: %+v", resp.Series)
	}
	if resp.Series[0]["requests"].(float64) != 2 || resp.Series[1]["requests"].(float64) != 6 {
		t.Fatalf("series requests = %v / %v", resp.Series[0]["requests"], resp.Series[1]["requests"])
	}
	if resp.Series[1]["tokens"].(float64) != 515 {
		t.Fatalf("series[1].tokens = %v, want 515", resp.Series[1]["tokens"])
	}
	if len(resp.TopAgents) != 2 || resp.TopAgents[0]["agentId"] != "codex" {
		t.Fatalf("topAgents = %+v, want codex first", resp.TopAgents)
	}
	if resp.TopAgents[0]["tokens"].(float64) != 500 {
		t.Fatalf("top agent tokens = %v, want 500", resp.TopAgents[0]["tokens"])
	}
	if len(resp.TopModels) != 2 || resp.TopModels[0]["modelId"] != "m2" {
		t.Fatalf("topModels = %+v, want m2 first", resp.TopModels)
	}
	if len(resp.OSSplit) != 2 || resp.OSSplit[0]["os"] != "macos" {
		t.Fatalf("osSplit = %+v, want macos first", resp.OSSplit)
	}
	if _, ok := resp.Sessions["active"]; !ok {
		t.Fatalf("sessions missing active: %+v", resp.Sessions)
	}
	if _, ok := resp.Sessions["total"]; !ok {
		t.Fatalf("sessions missing total: %+v", resp.Sessions)
	}

	if rec := testRequest(t, http.HandlerFunc(handleTelemetryTimeseries), http.MethodPost, "/api/admin/telemetry/timeseries", "", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST timeseries status = %d, want 405", rec.Code)
	}
}

// TestAdminVersionChannel 验证版本表单的 channel 与 notes 会被持久化并回读。
func TestAdminVersionChannel(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)

	// 保存版本信息后回读，确认各字段一致。
	rec := testRequest(t, http.HandlerFunc(handleAdminVersion), http.MethodPost, "/api/admin/version",
		`{"version":"1.2.3","channel":"beta","notes":"测试版本","forceUpdate":true}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("save version status = %d, body = %s", rec.Code, rec.Body.String())
	}
	getRec := testRequest(t, http.HandlerFunc(handleAdminVersion), http.MethodGet, "/api/admin/version", "", "")
	if getRec.Code != http.StatusOK {
		t.Fatalf("get version status = %d", getRec.Code)
	}
	var v versionInfo
	if err := json.Unmarshal(getRec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode version: %v", err)
	}
	if v.Version != "1.2.3" || v.Channel != "beta" || v.Notes != "测试版本" || !v.ForceUpdate {
		t.Fatalf("version = %+v", v)
	}
}
