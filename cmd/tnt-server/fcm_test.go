// 文件说明：使用假 FCM 服务测试 FCM HTTP v1 派发流程，覆盖 JWT 签名、令牌换取、消息投递、
// 结果记录以及失败时保留排队并可重试的行为。
package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeFCMHost 模拟 Google OAuth 令牌接口与 FCM HTTP v1 发送接口。
type fakeFCMHost struct {
	t           *testing.T
	server      *httptest.Server
	publicKey   *rsa.PublicKey
	projectID   string
	clientEmail string

	mu            sync.Mutex
	tokenRequests int
	messages      []map[string]any
	rejectTokens  map[string]string
}

// newFakeFCMHost 启动假 FCM 服务并返回其地址与测试服务账号私钥。
func newFakeFCMHost(t *testing.T, projectID, clientEmail string) (*fakeFCMHost, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("生成测试 RSA 私钥失败: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("编码测试私钥失败: %v", err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	host := &fakeFCMHost{
		t: t, publicKey: &key.PublicKey, projectID: projectID, clientEmail: clientEmail,
		rejectTokens: map[string]string{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", host.handleToken)
	mux.HandleFunc("/v1/projects/"+projectID+"/messages:send", host.handleSend)
	host.server = httptest.NewServer(mux)
	t.Cleanup(host.server.Close)
	return host, pemKey
}

// serviceAccountJSON 生成指向假服务的服务账号 JSON。
func (h *fakeFCMHost) serviceAccountJSON(pemKey string) string {
	b, _ := json.Marshal(map[string]string{
		"type":           "service_account",
		"project_id":     h.projectID,
		"private_key_id": "test-key-1",
		"private_key":    pemKey,
		"client_email":   h.clientEmail,
		"token_uri":      h.server.URL + "/token",
	})
	return string(b)
}

// setRejectTokens 设置对指定设备令牌返回错误的映射（空字符串表示恢复成功）。
func (h *fakeFCMHost) setRejectTokens(rejects map[string]string) {
	h.mu.Lock()
	h.rejectTokens = rejects
	h.mu.Unlock()
}

// verifyAssertion 校验 JWT 断言格式与 RS256 签名。
func (h *fakeFCMHost) verifyAssertion(assertion string) error {
	parts := strings.Split(assertion, ".")
	if len(parts) != 3 {
		return fmt.Errorf("JWT 段数 = %d", len(parts))
	}
	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return err
	}
	var header map[string]string
	if err := json.Unmarshal(headerRaw, &header); err != nil {
		return err
	}
	if header["alg"] != "RS256" || header["typ"] != "JWT" {
		return fmt.Errorf("JWT header = %+v", header)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(h.publicKey, crypto.SHA256, digest[:], sig); err != nil {
		return fmt.Errorf("JWT 签名校验失败: %w", err)
	}
	claimsRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return err
	}
	var claims map[string]any
	if err := json.Unmarshal(claimsRaw, &claims); err != nil {
		return err
	}
	if claims["iss"] != h.clientEmail {
		return fmt.Errorf("JWT iss = %v", claims["iss"])
	}
	if claims["aud"] != h.server.URL+"/token" {
		return fmt.Errorf("JWT aud = %v", claims["aud"])
	}
	if claims["scope"] != "https://www.googleapis.com/auth/firebase.messaging" {
		return fmt.Errorf("JWT scope = %v", claims["scope"])
	}
	exp, _ := claims["exp"].(float64)
	if exp <= float64(time.Now().Unix()) {
		return fmt.Errorf("JWT 已过期: exp = %v", claims["exp"])
	}
	return nil
}

// handleToken 处理 OAuth 令牌请求并返回假访问令牌。
func (h *fakeFCMHost) handleToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		http.Error(w, "bad grant_type", http.StatusBadRequest)
		return
	}
	if err := h.verifyAssertion(r.Form.Get("assertion")); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	h.tokenRequests++
	h.mu.Unlock()
	writeJSON(w, map[string]any{"access_token": "fake-access-token", "expires_in": 3600, "token_type": "Bearer"})
}

// handleSend 记录消息请求，并可按令牌返回错误。
func (h *fakeFCMHost) handleSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Authorization") != "Bearer fake-access-token" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	msg, _ := payload["message"].(map[string]any)
	token, _ := msg["token"].(string)
	h.mu.Lock()
	h.messages = append(h.messages, payload)
	rejectMsg, rejected := h.rejectTokens[token]
	h.mu.Unlock()
	if rejected {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"code": 500, "message": rejectMsg, "status": "INTERNAL"},
		})
		return
	}
	writeJSON(w, map[string]any{"name": "projects/" + h.projectID + "/messages/fake-" + token})
}

// TestFCMDispatchSendsToRegisteredDevices 验证配置凭据后会向所有匹配设备发送 FCM 消息并记录结果。
func TestFCMDispatchSendsToRegisteredDevices(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	host, pemKey := newFakeFCMHost(t, "test-project", "sender@test.iam.gserviceaccount.com")
	t.Setenv("BAREZEN_FCM_API", host.server.URL)
	t.Setenv("BAREZEN_FCM_CREDENTIALS", host.serviceAccountJSON(pemKey))

	// 注册两台不同平台的设备。
	registerPushDevice(pushDevice{DeviceID: "phone-android", Platform: "android", Token: "fcm-token-android"})
	registerPushDevice(pushDevice{DeviceID: "phone-ios", Platform: "ios", Token: "fcm-token-ios"})

	// 入队一条面向全部设备的推送。
	entry, err := enqueuePush(pushRecord{
		ID: "push-fcm-ok", DeviceID: "all", Platform: "all",
		Title: "Task complete", Body: "The agent finished a turn", Event: "chat/turnComplete", ChatID: "s-1",
	})
	if err != nil {
		t.Fatalf("enqueuePush: %v", err)
	}

	// 调用派发接口。
	rec := testRequest(t, http.HandlerFunc(handleAdminPushDispatch), http.MethodPost, "/api/admin/push/dispatch", "{}", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("dispatch status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK         bool                 `json:"ok"`
		Dispatched int                  `json:"dispatched"`
		Remaining  int                  `json:"remaining"`
		Failed     int                  `json:"failed"`
		Results    []pushDispatchResult `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode dispatch: %v", err)
	}
	if !resp.OK || resp.Dispatched != 1 || resp.Remaining != 0 || resp.Failed != 0 {
		t.Fatalf("dispatch response = %+v", resp)
	}
	if len(resp.Results) != 1 || resp.Results[0].ID != entry.ID || resp.Results[0].Devices != 2 || resp.Results[0].Sent != 2 || resp.Results[0].Failed != 0 {
		t.Fatalf("dispatch results = %+v", resp.Results)
	}

	// 校验假 FCM 服务收到的令牌请求与两条消息内容。
	host.mu.Lock()
	tokenRequests := host.tokenRequests
	messages := append([]map[string]any(nil), host.messages...)
	host.mu.Unlock()
	if tokenRequests != 1 {
		t.Fatalf("token requests = %d, want 1", tokenRequests)
	}
	if len(messages) != 2 {
		t.Fatalf("FCM messages = %d, want 2", len(messages))
	}
	gotTokens := map[string]bool{}
	for _, m := range messages {
		msg, _ := m["message"].(map[string]any)
		token, _ := msg["token"].(string)
		gotTokens[token] = true
		notif, _ := msg["notification"].(map[string]any)
		if notif["title"] != "Task complete" || notif["body"] != "The agent finished a turn" {
			t.Fatalf("notification = %+v", notif)
		}
		data, _ := msg["data"].(map[string]any)
		if data["pushId"] != entry.ID || data["event"] != "chat/turnComplete" || data["chatId"] != "s-1" {
			t.Fatalf("message data = %+v", data)
		}
	}
	if !gotTokens["fcm-token-android"] || !gotTokens["fcm-token-ios"] {
		t.Fatalf("FCM tokens = %+v", gotTokens)
	}

	// 校验队列记录已标记为 dispatched 并保存投递计数。
	list, err := appDB().ListPushQueue()
	if err != nil {
		t.Fatalf("ListPushQueue: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("queue length = %d, want 1", len(list))
	}
	row := list[0]
	if row.Status != "dispatched" || row.DispatchedAt == 0 || row.Devices != 2 || row.Sent != 2 || row.Failed != 0 || row.LastError != "" {
		t.Fatalf("push record after dispatch = %+v", row)
	}
}

// TestFCMDispatchFailureKeepsQueuedAndRetries 验证 FCM 拒绝消息时保留排队状态、记录错误，
// 并在下次派发成功后才标记为已派发。
func TestFCMDispatchFailureKeepsQueuedAndRetries(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	host, pemKey := newFakeFCMHost(t, "test-project", "retry@test.iam.gserviceaccount.com")
	t.Setenv("BAREZEN_FCM_API", host.server.URL)
	t.Setenv("BAREZEN_FCM_CREDENTIALS", host.serviceAccountJSON(pemKey))

	// 注册两台设备，仅 android 推送，并让假服务拒绝该设备的令牌。
	registerPushDevice(pushDevice{DeviceID: "phone-bad", Platform: "android", Token: "bad-token"})
	registerPushDevice(pushDevice{DeviceID: "phone-good", Platform: "ios", Token: "good-token"})
	host.setRejectTokens(map[string]string{"bad-token": "Unregistered token"})

	if _, err := enqueuePush(pushRecord{
		ID: "push-fcm-retry", DeviceID: "all", Platform: "android",
		Title: "Input requested", Body: "Waiting for input",
	}); err != nil {
		t.Fatalf("enqueuePush: %v", err)
	}

	// 第一次派发失败：记录仍为 queued 且写入错误信息。
	rec := testRequest(t, http.HandlerFunc(handleAdminPushDispatch), http.MethodPost, "/api/admin/push/dispatch", `{"id":"push-fcm-retry"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("dispatch status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Dispatched int `json:"dispatched"`
		Remaining  int `json:"remaining"`
		Failed     int `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode dispatch: %v", err)
	}
	if resp.Dispatched != 0 || resp.Remaining != 1 || resp.Failed != 1 {
		t.Fatalf("failed dispatch response = %+v", resp)
	}
	list, err := appDB().ListPushQueue()
	if err != nil || len(list) != 1 {
		t.Fatalf("ListPushQueue = %+v, err = %v", list, err)
	}
	row := list[0]
	if row.Status != "queued" || row.Devices != 1 || row.Sent != 0 || row.Failed != 1 || !strings.Contains(row.LastError, "Unregistered token") {
		t.Fatalf("push record after failure = %+v", row)
	}
	if row.DispatchedAt != 0 {
		t.Fatalf("dispatchedAt = %d, want 0", row.DispatchedAt)
	}
	host.mu.Lock()
	firstMessages := len(host.messages)
	host.mu.Unlock()
	if firstMessages != 1 {
		t.Fatalf("FCM messages after first dispatch = %d, want 1", firstMessages)
	}

	// 恢复假服务后重试，记录应变为 dispatched。
	host.setRejectTokens(map[string]string{})
	rec = testRequest(t, http.HandlerFunc(handleAdminPushDispatch), http.MethodPost, "/api/admin/push/dispatch", "{}", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("retry dispatch status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode retry dispatch: %v", err)
	}
	if resp.Dispatched != 1 || resp.Remaining != 0 || resp.Failed != 0 {
		t.Fatalf("retry dispatch response = %+v", resp)
	}
	list, err = appDB().ListPushQueue()
	if err != nil || len(list) != 1 {
		t.Fatalf("ListPushQueue after retry = %+v, err = %v", list, err)
	}
	row = list[0]
	if row.Status != "dispatched" || row.DispatchedAt == 0 || row.Devices != 1 || row.Sent != 1 || row.Failed != 0 || row.LastError != "" {
		t.Fatalf("push record after retry = %+v", row)
	}
	host.mu.Lock()
	totalMessages := len(host.messages)
	host.mu.Unlock()
	if totalMessages != 2 {
		t.Fatalf("FCM messages after retry = %d, want 2", totalMessages)
	}
}
