// 文件说明：测试遥测批次接口的白名单过滤、关闭开关以及管理后台路由的冒烟流程。
package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testRequest(t *testing.T, handler http.Handler, method, path, body, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	var reqBody *bytes.Reader
	if body != "" {
		reqBody = bytes.NewReader([]byte(body))
	} else {
		reqBody = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reqBody)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// TestTelemetryBatchHandler 验证遥测批次的白名单过滤、非法方法拒绝与关闭开关。
func TestTelemetryBatchHandler(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)

	body := `{
		"installationId": "inst-1",
		"os": "linux",
		"unexpected": "drop me",
		"entries": [
			{"agentId": "claude-code", "modelId": "m1", "requests": 2, "tokensIn": 10, "tokensOut": 20, "secret": "nope"}
		]
	}`
	rec := testRequest(t, http.HandlerFunc(handleTelemetryBatch), http.MethodPost, "/api/telemetry/batch", body, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if ok, _ := resp["ok"].(bool); !ok {
		t.Fatalf("response ok = %v: %s", resp["ok"], rec.Body.String())
	}

	raw, err := os.ReadFile(filepath.Join(dir, "telemetry.jsonl"))
	if err != nil {
		t.Fatalf("read telemetry log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("telemetry log lines = %d, want 1", len(lines))
	}
	var stored map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &stored); err != nil {
		t.Fatalf("decode stored entry: %v", err)
	}
	if _, ok := stored["unexpected"]; ok {
		t.Fatalf("top-level unexpected field was persisted: %#v", stored)
	}
	entries, _ := stored["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("entries = %#v", stored["entries"])
	}
	entry := entries[0].(map[string]any)
	if _, ok := entry["secret"]; ok {
		t.Fatalf("entry secret field was persisted: %#v", entry)
	}
	if entry["agentId"] != "claude-code" {
		t.Fatalf("agentId = %v", entry["agentId"])
	}

	if rec := testRequest(t, http.HandlerFunc(handleTelemetryBatch), http.MethodGet, "/api/telemetry/batch", "", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", rec.Code)
	}

	if err := os.WriteFile(filepath.Join(dir, "telemetry-off"), []byte("off\n"), 0o600); err != nil {
		t.Fatalf("write telemetry-off: %v", err)
	}
	rec = testRequest(t, http.HandlerFunc(handleTelemetryBatch), http.MethodPost, "/api/telemetry/batch", `{"installationId":"inst-2"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("disabled status = %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode disabled response: %v", err)
	}
	if disabled, _ := resp["disabled"].(bool); !disabled {
		t.Fatalf("expected disabled response, got %s", rec.Body.String())
	}
	rawAfter, err := os.ReadFile(filepath.Join(dir, "telemetry.jsonl"))
	if err != nil {
		t.Fatalf("re-read telemetry log: %v", err)
	}
	if string(rawAfter) != string(raw) {
		t.Fatalf("telemetry log changed while disabled")
	}
}

// TestAdminRoutesSmoke 验证管理后台登录、鉴权、用户列表、页面、遥测开关与版本接口可用。
func TestAdminRoutesSmoke(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ADMIN_TOKEN", "test-admin-token")

	mux := http.NewServeMux()
	registerAdminRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := srv.Client()
	resp, err := client.Get(srv.URL + "/api/admin/users")
	if err != nil {
		t.Fatalf("unauthorized request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated admin users status = %d, want 401", resp.StatusCode)
	}

	login, err := client.Post(srv.URL+"/api/admin/login", "application/json", strings.NewReader(`{"token":"test-admin-token"}`))
	if err != nil {
		t.Fatalf("login request: %v", err)
	}
	var loginBody map[string]any
	if err := json.NewDecoder(login.Body).Decode(&loginBody); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	login.Body.Close()
	if login.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d", login.StatusCode)
	}
	token, _ := loginBody["token"].(string)
	if token != "test-admin-token" {
		t.Fatalf("login token = %q", token)
	}

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/admin/users", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	usersResp, err := client.Do(req)
	if err != nil {
		t.Fatalf("admin users request: %v", err)
	}
	var usersBody map[string]any
	if err := json.NewDecoder(usersResp.Body).Decode(&usersBody); err != nil {
		t.Fatalf("decode users: %v", err)
	}
	usersResp.Body.Close()
	if usersResp.StatusCode != http.StatusOK {
		t.Fatalf("admin users status = %d", usersResp.StatusCode)
	}
	if _, ok := usersBody["users"].([]any); !ok {
		t.Fatalf("admin users response missing users array: %#v", usersBody)
	}

	adminPage, err := client.Get(srv.URL + "/admin")
	if err != nil {
		t.Fatalf("admin page request: %v", err)
	}
	adminPage.Body.Close()
	if adminPage.StatusCode != http.StatusOK {
		t.Fatalf("admin page status = %d", adminPage.StatusCode)
	}

	toggleReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/admin/telemetry/toggle", strings.NewReader(`{"enabled":false}`))
	toggleReq.Header.Set("Authorization", "Bearer "+token)
	toggleResp, err := client.Do(toggleReq)
	if err != nil {
		t.Fatalf("telemetry toggle: %v", err)
	}
	toggleResp.Body.Close()
	if toggleResp.StatusCode != http.StatusOK {
		t.Fatalf("telemetry toggle status = %d", toggleResp.StatusCode)
	}
	statusResp, err := client.Get(srv.URL + "/api/telemetry/status")
	if err != nil {
		t.Fatalf("telemetry status: %v", err)
	}
	var statusBody map[string]any
	if err := json.NewDecoder(statusResp.Body).Decode(&statusBody); err != nil {
		t.Fatalf("decode telemetry status: %v", err)
	}
	statusResp.Body.Close()
	if enabled, _ := statusBody["enabled"].(bool); enabled {
		t.Fatalf("telemetry enabled after toggle off: %#v", statusBody)
	}

	versionResp, err := client.Get(srv.URL + "/api/version")
	if err != nil {
		t.Fatalf("version request: %v", err)
	}
	versionResp.Body.Close()
	if versionResp.StatusCode != http.StatusOK {
		t.Fatalf("version status = %d", versionResp.StatusCode)
	}
}
