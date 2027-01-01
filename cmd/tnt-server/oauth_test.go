// 文件说明：测试 OAuth2 设备授权流程的申请、轮询、确认、令牌签发以及过期与错误分支。
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tntstore "github.com/linanwanttodo/TNT/internal/server/store"
)

// storeDeviceCode 构造用于直接写入存储的授权码记录。
func storeDeviceCode(deviceCode, userCode string, expiresAt int64) tntstore.DeviceCode {
	return tntstore.DeviceCode{
		DeviceCode: deviceCode,
		UserCode:   userCode,
		Status:     "pending",
		CreatedAt:  expiresAt - 60,
		ExpiresAt:  expiresAt,
	}
}

// setOAuthPollInterval 在测试期间临时替换轮询最小间隔，并在测试结束后恢复。
func setOAuthPollInterval(d time.Duration) func() {
	old := oauthDevicePollInterval
	oauthDevicePollInterval = d
	return func() { oauthDevicePollInterval = old }
}

// oauthTestMux 构造挂载了设备授权与账号路由的测试多路复用器。
func oauthTestMux() *http.ServeMux {
	mux := http.NewServeMux()
	registerOAuthRoutes(mux)
	registerAccountRoutes(mux)
	registerAPIRoutes(mux)
	return mux
}

// decodeJSON 解析响应体为通用 map，便于断言字段。
func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return out
}

// TestOAuthDeviceFlowHappyPath 验证完整的设备授权流程：申请、轮询、确认、换取令牌并可用令牌访问 /api/me。
func TestOAuthDeviceFlowHappyPath(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	useHighLimit(t)
	t.Cleanup(setOAuthPollInterval(0))
	mux := oauthTestMux()

	email := "oauth-device@example.com"
	password := "devicepass123"
	seedTestUser(email, password)
	defer dropTestUser(email)

	// 1. 申请设备授权码。
	rec := testRequest(t, mux, http.MethodPost, "/api/oauth/device/code", `{"client_id":"cli-1"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("申请授权码状态 = %d, 响应 = %s", rec.Code, rec.Body.String())
	}
	body := decodeJSON(t, rec)
	deviceCode, _ := body["device_code"].(string)
	userCode, _ := body["user_code"].(string)
	if deviceCode == "" || userCode == "" {
		t.Fatalf("响应缺少 device_code 或 user_code: %#v", body)
	}
	if !strings.Contains(userCode, "-") {
		t.Fatalf("user_code 格式异常: %q", userCode)
	}
	if exp, _ := body["expires_in"].(float64); exp <= 0 {
		t.Fatalf("expires_in 应为正数: %#v", body)
	}
	if uri, _ := body["verification_uri"].(string); !strings.HasPrefix(uri, "http") || !strings.Contains(uri, "/oauth/device") {
		t.Fatalf("verification_uri 异常: %q", uri)
	}

	// 2. 未确认前轮询应返回 authorization_pending。
	pollBody := fmt.Sprintf(`{"device_code":%q}`, deviceCode)
	rec = testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", pollBody, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("待确认轮询状态 = %d, 响应 = %s", rec.Code, rec.Body.String())
	}
	if got := decodeJSON(t, rec)["error"]; got != "authorization_pending" {
		t.Fatalf("待确认错误码 = %v", got)
	}

	// 3. 审批密码错误应返回 401 且授权码保持待确认。
	badApprove := fmt.Sprintf(`{"user_code":%q,"email":%q,"password":"wrongpass123"}`, userCode, email)
	rec = testRequest(t, mux, http.MethodPost, "/api/oauth/device/approve", badApprove, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("错误密码审批状态 = %d, 响应 = %s", rec.Code, rec.Body.String())
	}

	// 4. 正确邮箱密码审批成功。
	approveBody := fmt.Sprintf(`{"user_code":%q,"email":%q,"password":%q}`, strings.ToLower(userCode), email, password)
	rec = testRequest(t, mux, http.MethodPost, "/api/oauth/device/approve", approveBody, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("审批状态 = %d, 响应 = %s", rec.Code, rec.Body.String())
	}
	if ok, _ := decodeJSON(t, rec)["ok"].(bool); !ok {
		t.Fatalf("审批响应缺少 ok")
	}

	// 5. 轮询应签发 Bearer 令牌。
	rec = testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", pollBody, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("换取令牌状态 = %d, 响应 = %s", rec.Code, rec.Body.String())
	}
	tokenBody := decodeJSON(t, rec)
	accessToken, _ := tokenBody["access_token"].(string)
	if accessToken == "" {
		t.Fatalf("响应缺少 access_token: %#v", tokenBody)
	}
	if tokenBody["token_type"] != "Bearer" || tokenBody["token"] != accessToken {
		t.Fatalf("令牌响应字段异常: %#v", tokenBody)
	}

	// 6. 令牌可与 /api/auth/login 一样访问受保护接口。
	me := testRequest(t, mux, http.MethodGet, "/api/me", "", accessToken)
	if me.Code != http.StatusOK {
		t.Fatalf("/api/me 状态 = %d, 响应 = %s", me.Code, me.Body.String())
	}
	if got := decodeJSON(t, me)["email"]; got != email {
		t.Fatalf("/api/me 邮箱 = %v, 期望 %s", got, email)
	}

	// 7. 同一设备码不能重复兑换，已确认的授权码不能再次审批。
	rec = testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", pollBody, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("重复兑换状态 = %d, 期望 400", rec.Code)
	}
	rec = testRequest(t, mux, http.MethodPost, "/api/oauth/device/approve", approveBody, "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("重复审批状态 = %d, 期望 409", rec.Code)
	}
}

// TestOAuthDevicePollSlowDown 验证轮询间隔不足时返回 slow_down。
func TestOAuthDevicePollSlowDown(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	useHighLimit(t)
	t.Cleanup(setOAuthPollInterval(time.Hour))
	mux := oauthTestMux()

	rec := testRequest(t, mux, http.MethodPost, "/api/oauth/device/code", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("申请授权码状态 = %d, 响应 = %s", rec.Code, rec.Body.String())
	}
	deviceCode, _ := decodeJSON(t, rec)["device_code"].(string)
	pollBody := fmt.Sprintf(`{"device_code":%q}`, deviceCode)

	first := testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", pollBody, "")
	if got := decodeJSON(t, first)["error"]; got != "authorization_pending" {
		t.Fatalf("首次轮询错误码 = %v, 期望 authorization_pending", got)
	}
	second := testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", pollBody, "")
	if second.Code != http.StatusBadRequest {
		t.Fatalf("过快轮询状态 = %d, 期望 400", second.Code)
	}
	if got := decodeJSON(t, second)["error"]; got != "slow_down" {
		t.Fatalf("过快轮询错误码 = %v, 期望 slow_down", got)
	}
}

// TestOAuthDeviceExpiredAndInvalid 验证过期授权码在审批与轮询时均被拒绝，未知授权码返回错误。
func TestOAuthDeviceExpiredAndInvalid(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	useHighLimit(t)
	t.Cleanup(setOAuthPollInterval(0))
	mux := oauthTestMux()

	email := "oauth-expired@example.com"
	password := "devicepass123"
	seedTestUser(email, password)
	defer dropTestUser(email)

	// 直接写入一条已过期的授权码记录。
	db := appDB()
	if db == nil {
		t.Fatalf("SQLite 存储未初始化")
	}
	past := time.Now().Add(-time.Minute).Unix()
	const expiredUserCode = "EXPIRD12"
	if err := db.SaveDeviceCode(storeDeviceCode("expired-device-code", expiredUserCode, past)); err != nil {
		t.Fatalf("写入过期授权码: %v", err)
	}

	// 审批过期授权码应返回 400。
	approve := fmt.Sprintf(`{"user_code":"EXPIR-D12","email":%q,"password":%q}`, email, password)
	rec := testRequest(t, mux, http.MethodPost, "/api/oauth/device/approve", approve, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("过期授权码审批状态 = %d, 响应 = %s", rec.Code, rec.Body.String())
	}

	// 重新写入过期记录用于轮询校验（审批时已将其删除）。
	if err := db.SaveDeviceCode(storeDeviceCode("expired-device-code", expiredUserCode, past)); err != nil {
		t.Fatalf("重新写入过期授权码: %v", err)
	}
	rec = testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", `{"device_code":"expired-device-code"}`, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("过期授权码轮询状态 = %d, 响应 = %s", rec.Code, rec.Body.String())
	}
	if got := decodeJSON(t, rec)["error"]; got != "expired_token" {
		t.Fatalf("过期轮询错误码 = %v, 期望 expired_token", got)
	}

	// 不存在的授权码应被拒绝。
	rec = testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", `{"device_code":"no-such-code"}`, "")
	if rec.Code != http.StatusBadRequest || decodeJSON(t, rec)["error"] != "invalid_grant" {
		t.Fatalf("未知授权码响应 = %d %s", rec.Code, rec.Body.String())
	}
}

// TestOAuthDeviceValidation 验证未知字段、缺少参数与非法请求方法均被正确拒绝。
func TestOAuthDeviceValidation(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	useHighLimit(t)
	mux := oauthTestMux()

	for _, path := range []string{"/api/oauth/device/code", "/api/oauth/device/token", "/api/oauth/device/approve"} {
		if rec := testRequest(t, mux, http.MethodGet, path, "", ""); rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s 状态 = %d, 期望 405", path, rec.Code)
		}
	}
	cases := []struct {
		path string
		body string
	}{
		{"/api/oauth/device/code", `{"client_id":"c","extra":true}`},
		{"/api/oauth/device/token", `{"device_code":"d","extra":true}`},
		{"/api/oauth/device/approve", `{"user_code":"AAAA-AAAA","email":"a@example.com","password":"password123","extra":true}`},
	}
	for _, tc := range cases {
		rec := testRequest(t, mux, http.MethodPost, tc.path, tc.body, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s 未知字段状态 = %d, 期望 400 (%s)", tc.path, rec.Code, rec.Body.String())
		}
	}
	// 缺少 device_code 时返回 invalid_request。
	rec := testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", `{}`, "")
	if rec.Code != http.StatusBadRequest || decodeJSON(t, rec)["error"] != "invalid_request" {
		t.Fatalf("缺少 device_code 响应 = %d %s", rec.Code, rec.Body.String())
	}
	// 审批时邮箱或密码格式非法返回 400。
	rec = testRequest(t, mux, http.MethodPost, "/api/oauth/device/approve",
		`{"user_code":"AAAA-AAAA","email":"bad","password":"password123"}`, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法邮箱审批状态 = %d, 期望 400", rec.Code)
	}
	rec = testRequest(t, mux, http.MethodPost, "/api/oauth/device/approve",
		`{"user_code":"AAAA-AAAA","email":"a@example.com","password":"short"}`, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("短密码审批状态 = %d, 期望 400", rec.Code)
	}
}

// TestOAuthDeviceApproveWithSessionAndRefresh 验证已登录会话可直接确认授权，
// refresh_token 能续期且轮换后旧值失效。
func TestOAuthDeviceApproveWithSessionAndRefresh(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	useHighLimit(t)
	t.Cleanup(setOAuthPollInterval(0))
	mux := oauthTestMux()

	email := "oauth-session@example.com"
	password := "devicepass123"
	seedTestUser(email, password)
	defer dropTestUser(email)

	// 模拟浏览器里已登录的网页会话。
	sess := "web-sess-" + email
	usersMu.Lock()
	tokens[sess] = email
	usersMu.Unlock()

	code := decodeJSON(t, testRequest(t, mux, http.MethodPost, "/api/oauth/device/code", `{"client_id":"cli-1"}`, ""))
	deviceCode, _ := code["device_code"].(string)
	userCode, _ := code["user_code"].(string)
	if deviceCode == "" || userCode == "" {
		t.Fatalf("申请授权码响应异常: %#v", code)
	}

	// 未登录且缺密码确认应被拒绝，授权码保持待确认。
	if rec := testRequest(t, mux, http.MethodPost, "/api/oauth/device/approve", fmt.Sprintf(`{"user_code":%q}`, userCode), ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("无会话无密码审批状态 = %d, 响应 = %s", rec.Code, rec.Body.String())
	}

	// 带会话令牌确认，无需再传邮箱密码。
	if rec := testRequest(t, mux, http.MethodPost, "/api/oauth/device/approve", fmt.Sprintf(`{"user_code":%q}`, userCode), sess); rec.Code != http.StatusOK {
		t.Fatalf("会话审批状态 = %d, 响应 = %s", rec.Code, rec.Body.String())
	}

	tokenBody := decodeJSON(t, testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", fmt.Sprintf(`{"device_code":%q}`, deviceCode), ""))
	refresh, _ := tokenBody["refresh_token"].(string)
	if refresh == "" {
		t.Fatalf("令牌响应缺少 refresh_token: %#v", tokenBody)
	}
	if exp, _ := tokenBody["expires_in"].(float64); exp <= 0 {
		t.Fatalf("令牌响应缺少 expires_in: %#v", tokenBody)
	}

	// 用 refresh_token 续期拿到新令牌，旧 refresh_token 立即失效。
	refreshBody := fmt.Sprintf(`{"grant_type":"refresh_token","refresh_token":%q}`, refresh)
	renewed := testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", refreshBody, "")
	if renewed.Code != http.StatusOK {
		t.Fatalf("续期状态 = %d, 响应 = %s", renewed.Code, renewed.Body.String())
	}
	renewedBody := decodeJSON(t, renewed)
	newAccess, _ := renewedBody["access_token"].(string)
	if newAccess == "" || renewedBody["refresh_token"] == refresh {
		t.Fatalf("续期响应异常: %#v", renewedBody)
	}
	me := testRequest(t, mux, http.MethodGet, "/api/me", "", newAccess)
	if me.Code != http.StatusOK || decodeJSON(t, me)["email"] != email {
		t.Fatalf("续期后的访问令牌无效: %d %s", me.Code, me.Body.String())
	}
	if rec := testRequest(t, mux, http.MethodPost, "/api/oauth/device/token", refreshBody, ""); rec.Code != http.StatusBadRequest || decodeJSON(t, rec)["error"] != "invalid_grant" {
		t.Fatalf("旧 refresh_token 应失效: %d %s", rec.Code, rec.Body.String())
	}
}
