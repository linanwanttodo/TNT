// 文件说明：测试套餐配额计算、配额查询接口、管理端套餐修改以及 Hub 配额拦截。
package main

import (
	"encoding/json"
	"fmt"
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

// writeQuotaTelemetry 写入指定安装标识在今日的 token 用量遥测数据。
func writeQuotaTelemetry(t *testing.T, dir, installID string, tokens int, day string) {
	t.Helper()
	if day == "" {
		day = todayLabel(time.Now())
	}
	line := fmt.Sprintf(`{"installationId":%q,"entries":[{"modelId":"m1","tokensIn":%d,"tokensOut":0,"day":%q}]}`, installID, tokens, day)
	if err := os.WriteFile(filepath.Join(dir, "telemetry.jsonl"), []byte(line+"\n"), 0o600); err != nil {
		t.Fatalf("write telemetry: %v", err)
	}
}

// TestPlanQuotaLimits 验证套餐名称规范化与每日 token 上限映射。
func TestPlanQuotaLimits(t *testing.T) {
	if normalizePlan("free") != "Free" || normalizePlan("PRO") != "Pro" || normalizePlan(" team ") != "Team" || normalizePlan("unknown") != "Free" {
		t.Fatalf("normalizePlan returned unexpected values")
	}
	if !validPlan("Pro") || !validPlan("team") || validPlan("enterprise") {
		t.Fatalf("validPlan returned unexpected values")
	}
	if planDailyLimit("Free") != freeDailyTokenLimit || planDailyLimit("Pro") != proDailyTokenLimit || planDailyLimit("Team") != teamDailyTokenLimit || planDailyLimit("other") != freeDailyTokenLimit {
		t.Fatalf("planDailyLimit returned unexpected values")
	}
	q := buildQuota("Free", 150_000, time.Now())
	if q.Limit != freeDailyTokenLimit || q.Used != 150_000 || q.Remaining != 0 || !q.Exceeded || q.Plan != "Free" {
		t.Fatalf("unexpected quota for over-limit free user: %+v", q)
	}
}

// TestQuotaEndpointAndAdminPlan 验证 /api/quota 返回当日用量与上限，管理员接口可切换套餐并同步配额。
func TestQuotaEndpointAndAdminPlan(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	email := "quota-endpoint@example.com"
	u := seedTestUser(email, "password123")
	defer dropTestUser(email)
	u.Plan = "Pro"
	u.InstallationIDs = []string{"inst-quota"}
	usersMu.Lock()
	tok := "tok-quota-endpoint"
	tokens[tok] = email
	usersMu.Unlock()
	defer func() {
		usersMu.Lock()
		delete(tokens, tok)
		usersMu.Unlock()
	}()
	writeQuotaTelemetry(t, dir, "inst-quota", 420_000, "")

	mux := http.NewServeMux()
	registerAccountRoutes(mux)
	registerAdminRoutes(mux)
	h := http.HandlerFunc(mux.ServeHTTP)

	rec := testRequest(t, h, http.MethodGet, "/api/quota", "", tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/quota status = %d (%s)", rec.Code, rec.Body.String())
	}
	var q quotaResp
	if err := json.Unmarshal(rec.Body.Bytes(), &q); err != nil {
		t.Fatalf("decode quota: %v", err)
	}
	if q.Plan != "Pro" || q.Limit != proDailyTokenLimit || q.Used != 420_000 || q.Remaining != proDailyTokenLimit-420_000 || q.Exceeded {
		t.Fatalf("unexpected quota body: %+v", q)
	}

	// 未授权请求不应访问管理端套餐接口。
	unauth := testRequest(t, h, http.MethodPost, "/api/admin/users/plan", fmt.Sprintf(`{"email":%q,"plan":"team"}`, email), "")
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized admin plan status = %d, want 401", unauth.Code)
	}
	// 管理员将套餐改为 team 后，配额上限应提升。
	upd := testRequest(t, h, http.MethodPost, "/api/admin/users/plan", fmt.Sprintf(`{"email":%q,"plan":"team"}`, email), adminToken())
	if upd.Code != http.StatusOK {
		t.Fatalf("admin plan status = %d (%s)", upd.Code, upd.Body.String())
	}
	var updBody map[string]any
	if err := json.Unmarshal(upd.Body.Bytes(), &updBody); err != nil {
		t.Fatalf("decode admin plan: %v", err)
	}
	if updBody["ok"] != true {
		t.Fatalf("admin plan response = %#v", updBody)
	}
	rec = testRequest(t, h, http.MethodGet, "/api/quota", "", tok)
	if err := json.Unmarshal(rec.Body.Bytes(), &q); err != nil {
		t.Fatalf("decode quota after plan change: %v", err)
	}
	if q.Plan != "Team" || q.Limit != teamDailyTokenLimit || q.Used != 420_000 {
		t.Fatalf("quota after plan change = %+v", q)
	}

	// 非法套餐与不存在的用户应返回 400 与 404。
	bad := testRequest(t, h, http.MethodPost, "/api/admin/users/plan", fmt.Sprintf(`{"email":%q,"plan":"enterprise"}`, email), adminToken())
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid plan status = %d, want 400", bad.Code)
	}
	missing := testRequest(t, h, http.MethodPost, "/api/admin/users/plan", `{"email":"nobody@example.com","plan":"pro"}`, adminToken())
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing user status = %d, want 404", missing.Code)
	}
	// 未登录访问 /api/quota 返回 401。
	if rec := testRequest(t, h, http.MethodGet, "/api/quota", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous /api/quota status = %d, want 401", rec.Code)
	}
}

// TestHubQuotaEnforcement 验证 createSession 与 sendMessage 在配额超限时返回明确的 JSON-RPC 错误。
func TestHubQuotaEnforcement(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	email := "quota-ws@example.com"
	u := seedTestUser(email, "password123")
	defer dropTestUser(email)
	u.Plan = "Free"
	u.InstallationIDs = []string{"inst-ws"}
	writeQuotaTelemetry(t, dir, "inst-ws", 150_000, "")

	h := hub.New()
	h.SetQuotaChecker(quotaErrorForEmail)
	mux := http.NewServeMux()
	up := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		h.ServeWSAs(conn, email)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()
	client := &wsTestClient{t: t, conn: conn}

	// Free 套餐已超限：createSession 应返回配额错误及配额明细。
	resp := client.call(1, protocol.MethodCreateSession, map[string]any{"prompt": "quota"})
	if resp.Error == nil || resp.Error.Code != protocol.ErrQuotaExceeded {
		t.Fatalf("createSession error = %+v, want ErrQuotaExceeded", resp.Error)
	}
	data, _ := resp.Error.Data.(map[string]any)
	if data["plan"] != "Free" || fmt.Sprint(data["used"]) != "150000" {
		t.Fatalf("quota error data = %#v", resp.Error.Data)
	}

	// 升级到 Pro 后 createSession 应成功。
	usersMu.Lock()
	u.Plan = "Pro"
	usersMu.Unlock()
	resp = client.call(2, protocol.MethodCreateSession, map[string]any{"prompt": "quota pro"})
	if resp.Error != nil {
		t.Fatalf("createSession under pro plan error = %+v", resp.Error)
	}
	session, _ := resp.Result["session"].(map[string]any)
	sessionID, _ := session["id"].(string)
	if sessionID == "" {
		t.Fatalf("createSession returned no session: %#v", resp.Result)
	}

	// 再次降回 Free 且仍超限：sendMessage 应被配额错误拦截。
	usersMu.Lock()
	u.Plan = "Free"
	usersMu.Unlock()
	resp = client.call(3, protocol.MethodDispatchAction, map[string]any{
		"channel": protocol.ChannelChat + sessionID,
		"action":  map[string]any{"type": "sendMessage", "text": "hello"},
	})
	if resp.Error == nil || resp.Error.Code != protocol.ErrQuotaExceeded {
		t.Fatalf("sendMessage error = %+v, want ErrQuotaExceeded", resp.Error)
	}
}
