// 文件说明：测试 E2EE 握手演示接口与设备配对密钥交换流程。
package main

import (
	"net/http"
	"testing"

	"github.com/linanwanttodo/TNT/internal/server/e2ee"
)

// TestE2eeHandshakeDemoEndpoint 验证握手演示接口返回的回声、公钥、字节统计与错误处理。
func TestE2eeHandshakeDemoEndpoint(t *testing.T) {
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	mux := http.NewServeMux()
	registerE2eeRoutes(mux)

	// 发起带消息的握手演示并确认返回结果合法。
	rec, body := doJSON(t, mux, http.MethodGet, "/api/e2ee/handshake?message=hello+relay", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("handshake endpoint status = %d body=%s", rec.Code, rec.Body.String())
	}
	if ok, _ := body["ok"].(bool); !ok {
		t.Fatalf("handshake endpoint not ok: %s", rec.Body.String())
	}
	if body["protocol"] != e2ee.ProtocolName {
		t.Fatalf("protocol = %v, want %s", body["protocol"], e2ee.ProtocolName)
	}
	if body["echo"] != "hello relay" {
		t.Fatalf("echo = %v, want %q", body["echo"], "hello relay")
	}
	initPub, _ := body["initiatorPublicKey"].(string)
	respPub, _ := body["responderPublicKey"].(string)
	if _, err := e2ee.ParsePublicKey(initPub); err != nil {
		t.Fatalf("initiator public key invalid: %v", err)
	}
	if _, err := e2ee.ParsePublicKey(respPub); err != nil {
		t.Fatalf("responder public key invalid: %v", err)
	}
	if initPub == respPub {
		t.Fatal("initiator and responder used the same public key")
	}
	if msgs, _ := body["handshakeMessages"].(float64); msgs != 3 {
		t.Fatalf("handshakeMessages = %v, want 3", body["handshakeMessages"])
	}
	if bytes, _ := body["handshakeBytes"].(float64); bytes != 166 {
		t.Fatalf("handshakeBytes = %v, want 166", body["handshakeBytes"])
	}
	if ct, _ := body["ciphertextBytes"].(float64); ct != float64(len("hello relay")+16) {
		t.Fatalf("ciphertextBytes = %v, want %d", body["ciphertextBytes"], len("hello relay")+16)
	}
	if nonce, _ := body["initiatorSendNonce"].(float64); nonce != 1 {
		t.Fatalf("initiatorSendNonce = %v, want 1", body["initiatorSendNonce"])
	}
	if nonce, _ := body["responderSendNonce"].(float64); nonce != 1 {
		t.Fatalf("responderSendNonce = %v, want 1", body["responderSendNonce"])
	}

	rec, _ = doJSON(t, mux, http.MethodGet, "/api/e2ee/handshake", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("default message handshake status = %d", rec.Code)
	}

	// 超长消息应返回 400，POST 方法应返回 405。
	long := make([]byte, e2eeDemoMaxMessage+1)
	for i := range long {
		long[i] = 'a'
	}
	rec, _ = doJSON(t, mux, http.MethodGet, "/api/e2ee/handshake?message="+string(long), nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized message status = %d, want 400", rec.Code)
	}

	rec, _ = doJSON(t, mux, http.MethodPost, "/api/e2ee/handshake", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST handshake status = %d, want 405", rec.Code)
	}
}

// TestPairingKeyExchange 验证配对码申请、设备认领、设备列表与配对状态查询中的密钥交换信息。
func TestPairingKeyExchange(t *testing.T) {
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	mux := http.NewServeMux()
	registerPairingRoutes(mux)

	// 生成设备密钥，随后创建配对码并由设备携带公钥完成认领。
	deviceKey, err := e2ee.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}

	rec, created := doJSON(t, mux, http.MethodPost, "/link-pair/v0/pairing", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("create pairing status = %d body=%s", rec.Code, rec.Body.String())
	}
	code, _ := created["code"].(string)

	rec, paired := doJSON(t, mux, http.MethodPost, "/link-pair/v0/pairing/claim", map[string]any{
		"code":        code,
		"displayName": "Pixel 9",
		"platform":    "android",
		"publicKey":   deviceKey.Public.String(),
	})
	if rec.Code != http.StatusOK || paired["status"] != "paired" {
		t.Fatalf("claim = %d %s", rec.Code, rec.Body.String())
	}
	device, _ := paired["device"].(map[string]any)
	if device["publicKey"] != deviceKey.Public.String() {
		t.Fatalf("stored device public key = %v, want %s", device["publicKey"], deviceKey.Public.String())
	}
	hostPub, _ := paired["hostPublicKey"].(string)
	if hostPub == "" {
		t.Fatalf("claim response missing hostPublicKey: %s", rec.Body.String())
	}
	if _, err := e2ee.ParsePublicKey(hostPub); err != nil {
		t.Fatalf("host public key invalid: %v", err)
	}
	e2eeInfo, _ := paired["e2ee"].(map[string]any)
	if e2eeInfo["protocol"] != e2ee.ProtocolName || e2eeInfo["hostPublicKey"] != hostPub {
		t.Fatalf("e2ee info = %v", paired["e2ee"])
	}

	// 校验设备列表与扫码状态接口均返回已保存的公钥。
	rec, listed := doJSON(t, mux, http.MethodGet, "/link-pair/v0/devices", nil)
	devices, _ := listed["devices"].([]any)
	if rec.Code != http.StatusOK || len(devices) != 1 {
		t.Fatalf("list devices = %d %s", rec.Code, rec.Body.String())
	}
	listedDevice, _ := devices[0].(map[string]any)
	if listedDevice["publicKey"] != deviceKey.Public.String() {
		t.Fatalf("listed device public key = %v", listedDevice["publicKey"])
	}

	rec, scanStatus := doJSON(t, mux, http.MethodGet, "/link-pair/v0/pairing?code="+code, nil)
	if rec.Code != http.StatusOK || scanStatus["hostPublicKey"] != hostPub {
		t.Fatalf("status hostPublicKey = %d %v", rec.Code, scanStatus["hostPublicKey"])
	}

	// 使用非法公钥认领新配对码应返回 400。
	invalidCode := mustCode(t, mux)
	rec, _ = doJSON(t, mux, http.MethodPost, "/link-pair/v0/pairing/claim", map[string]any{
		"code":        invalidCode,
		"displayName": "Pixel 9",
		"platform":    "android",
		"publicKey":   "not-a-valid-key",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid public key claim status = %d, want 400", rec.Code)
	}
}

// mustCode 创建一个新配对码并返回其代码字符串。
func mustCode(t *testing.T, mux *http.ServeMux) string {
	t.Helper()
	rec, created := doJSON(t, mux, http.MethodPost, "/link-pair/v0/pairing", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("create pairing status = %d body=%s", rec.Code, rec.Body.String())
	}
	code, _ := created["code"].(string)
	if code == "" {
		t.Fatalf("missing pairing code: %s", rec.Body.String())
	}
	return code
}
