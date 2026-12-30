// 文件说明：测试配对码过期、设备认领、撤销以及连接请求的完整 HTTP 流程。
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

const testDevicePublicKey = "QkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkI="

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}
}

func newTestPairingService(t *testing.T, clock *fakeClock) (*pairingService, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	if clock == nil {
		clock = newFakeClock()
	}
	return newPairingService(clock.now), dir
}

// TestPairingCodeExpiry 验证配对码的格式、过期时间、状态迁移与过期后认领行为。
func TestPairingCodeExpiry(t *testing.T) {
	clock := newFakeClock()
	svc, _ := newTestPairingService(t, clock)

	pc := svc.createCode()
	if got := normalizePairingCode(pc.Code); len(got) != 6 {
		t.Fatalf("pairing code %q is not 6 characters", pc.Code)
	}
	if pc.Status != "pending" {
		t.Fatalf("new code status = %q, want pending", pc.Status)
	}
	if want := clock.t.Add(5 * time.Minute); !pc.ExpiresAt.Equal(want) {
		t.Fatalf("expiresAt = %v, want %v", pc.ExpiresAt, want)
	}

	// 带分隔符的小写输入仍应能解析到待认领的配对码。
	scannedCode := strings.ToLower(pc.Code[:3]) + " " + strings.ToLower(pc.Code[3:])
	st, err := svc.status(scannedCode)
	if err != nil {
		t.Fatalf("status pending: %v", err)
	}
	if st.Status != "pending" {
		t.Fatalf("status before claim = %q, want pending", st.Status)
	}

	clock.advance(4 * time.Minute)
	if st, err = svc.status(pc.Code); err != nil || st.Status != "pending" {
		t.Fatalf("status at 4m = %q, %v; want pending", st.Status, err)
	}

	claimed, dev, err := svc.claim(claimInput{Code: pc.Code})
	if err != nil || dev != nil || claimed.Status != "scanned" {
		t.Fatalf("scan claim = %+v, %v, %v; want scanned with no device", claimed, dev, err)
	}

	clock.advance(2 * time.Minute)
	st, err = svc.status(pc.Code)
	if err != nil {
		t.Fatalf("status expired: %v", err)
	}
	if st.Status != "expired" {
		t.Fatalf("status at 6m = %q, want expired", st.Status)
	}

	if _, _, err = svc.claim(claimInput{Code: pc.Code, DisplayName: "Pixel 9", Platform: "android"}); !errors.Is(err, errPairingExpired) {
		t.Fatalf("claim expired code err = %v, want errPairingExpired", err)
	}
	if devices := svc.listDevices(true); len(devices) != 0 {
		t.Fatalf("expired claim created devices: %+v", devices)
	}

	// 过期后新生成的配对码仍可正常使用，且与旧码互不影响。
	clock.advance(time.Minute)
	fresh := svc.createCode()
	paired, dev, err := svc.claim(claimInput{Code: fresh.Code, DisplayName: "Pixel 9", Platform: "android"})
	if err != nil || dev == nil || paired.Status != "paired" {
		t.Fatalf("claim fresh code = %+v, %+v, %v", paired, dev, err)
	}
	if _, _, err = svc.claim(claimInput{Code: fresh.Code, DisplayName: "Other", Platform: "ios"}); !errors.Is(err, errPairingClaimed) {
		t.Fatalf("second claim err = %v, want errPairingClaimed", err)
	}
}

// TestDeviceRevocation 验证设备配对、连接请求、撤销及撤销后状态持久化。
func TestDeviceRevocation(t *testing.T) {
	clock := newFakeClock()
	svc, dir := newTestPairingService(t, clock)

	pc := svc.createCode()
	_, dev, err := svc.claim(claimInput{
		Code:        pc.Code,
		DisplayName: "Pixel 9",
		Platform:    "android",
		PublicKey:   testDevicePublicKey,
	})
	if err != nil || dev == nil {
		t.Fatalf("claim device: %+v, %v", dev, err)
	}
	if dev.Revoked {
		t.Fatalf("new device is revoked")
	}
	if dev.PairedAt == 0 || dev.LastSeen == 0 || dev.PublicKey != testDevicePublicKey {
		t.Fatalf("unexpected device fields: %+v", dev)
	}

	raw, err := os.ReadFile(filepath.Join(dir, pairingStoreFile))
	if err != nil {
		t.Fatalf("pairing store not persisted: %v", err)
	}
	var stored pairingStore
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("pairing store invalid json: %v", err)
	}
	if len(stored.Devices) != 1 || stored.Devices[0].ID != dev.ID {
		t.Fatalf("pairing store contents = %+v", stored.Devices)
	}

	req, err := svc.createConnectRequest(connectRequestInput{
		DeviceID: dev.ID, MachineID: "machine-local", IDEInstanceID: "ide-1", SessionID: "s-1", Protocol: "ahp",
	})
	if err != nil {
		t.Fatalf("create connect request: %v", err)
	}
	if req.Status != "pending" {
		t.Fatalf("connect request status = %q, want pending", req.Status)
	}
	accepted, err := svc.acceptConnectRequest(req.ID, "ws://localhost/ws", "")
	if err != nil {
		t.Fatalf("accept connect request: %v", err)
	}
	if accepted.Status != "accepted" || accepted.RelaySession == nil || accepted.RelaySession.Token == "" {
		t.Fatalf("accepted connect request = %+v", accepted)
	}

	pending, err := svc.createConnectRequest(connectRequestInput{DeviceID: dev.ID})
	if err != nil {
		t.Fatalf("create pending connect request: %v", err)
	}

	revoked, err := svc.revokeDevice(dev.ID)
	if err != nil {
		t.Fatalf("revoke device: %v", err)
	}
	if !revoked.Revoked {
		t.Fatalf("device not marked revoked")
	}
	if devices := svc.listDevices(false); len(devices) != 0 {
		t.Fatalf("revoked device still listed as active: %+v", devices)
	}
	if devices := svc.listDevices(true); len(devices) != 1 || !devices[0].Revoked {
		t.Fatalf("revoked device missing from full listing: %+v", devices)
	}

	if _, err := svc.createConnectRequest(connectRequestInput{DeviceID: dev.ID}); !errors.Is(err, errDeviceRevoked) {
		t.Fatalf("connect request from revoked device err = %v, want errDeviceRevoked", err)
	}
	if _, err := svc.acceptConnectRequest(pending.ID, "ws://localhost/ws", ""); !errors.Is(err, errDeviceRevoked) {
		t.Fatalf("accept pending request after revocation err = %v, want errDeviceRevoked", err)
	}
	if _, err := svc.revokeDevice("dev-missing"); !errors.Is(err, errDeviceNotFound) {
		t.Fatalf("revoke unknown device err = %v, want errDeviceNotFound", err)
	}

	// 撤销状态在重新加载持久化注册表后仍然保留。
	reloaded := newPairingService(clock.now)
	if devices := reloaded.listDevices(false); len(devices) != 0 {
		t.Fatalf("revoked device active after reload: %+v", devices)
	}
	if devices := reloaded.listDevices(true); len(devices) != 1 || !devices[0].Revoked {
		t.Fatalf("revoked device lost after reload: %+v", devices)
	}
}

func doJSON(t *testing.T, mux *http.ServeMux, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

// TestPairingHTTPFlow 验证配对创建、扫码、认领、设备列表、连接请求与撤销的 HTTP 流程。
func TestPairingHTTPFlow(t *testing.T) {
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	mux := http.NewServeMux()
	registerPairingRoutes(mux)

	rec, created := doJSON(t, mux, http.MethodPost, "/link-pair/v0/pairing", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("create pairing code status = %d body=%s", rec.Code, rec.Body.String())
	}
	code, _ := created["code"].(string)
	if len(code) != 6 {
		t.Fatalf("pairing code %q is not 6 characters", code)
	}
	if created["expiresAt"] == nil || created["expiresAt"] == "" {
		t.Fatalf("create pairing response missing expiresAt: %s", rec.Body.String())
	}

	rec, status := doJSON(t, mux, http.MethodGet, "/link-pair/v0/pairing?code="+code, nil)
	if rec.Code != http.StatusOK || status["status"] != "pending" {
		t.Fatalf("GET pairing status = %d %s", rec.Code, rec.Body.String())
	}

	rec, scanned := doJSON(t, mux, http.MethodPost, "/link-pair/v0/pairing/claim", map[string]any{"code": code})
	if rec.Code != http.StatusOK || scanned["status"] != "scanned" {
		t.Fatalf("scan claim = %d %s", rec.Code, rec.Body.String())
	}

	rec, paired := doJSON(t, mux, http.MethodPost, "/link-pair/v0/pairing/claim", map[string]any{
		"code": code, "displayName": "Pixel 9", "platform": "android", "publicKey": testDevicePublicKey,
	})
	if rec.Code != http.StatusOK || paired["status"] != "paired" {
		t.Fatalf("device claim = %d %s", rec.Code, rec.Body.String())
	}
	device, _ := paired["device"].(map[string]any)
	deviceID, _ := device["id"].(string)
	if deviceID == "" {
		t.Fatalf("claim response missing device id: %s", rec.Body.String())
	}

	rec, listed := doJSON(t, mux, http.MethodGet, "/link-pair/v0/devices", nil)
	devices, _ := listed["devices"].([]any)
	if rec.Code != http.StatusOK || len(devices) != 1 {
		t.Fatalf("list devices = %d %s", rec.Code, rec.Body.String())
	}

	rec, reqBody := doJSON(t, mux, http.MethodPost, "/link-pair/v0/connect-requests", map[string]any{
		"deviceId": deviceID, "machineId": "machine-local", "ideInstanceId": "ide-1", "protocol": "ahp",
	})
	if rec.Code != http.StatusOK || reqBody["status"] != "pending" {
		t.Fatalf("create connect request = %d %s", rec.Code, rec.Body.String())
	}
	requestID, _ := reqBody["requestId"].(string)
	if requestID == "" {
		t.Fatalf("connect request missing requestId: %s", rec.Body.String())
	}

	rec, list := doJSON(t, mux, http.MethodGet, "/link-pair/v0/connect-requests", nil)
	requests, _ := list["requests"].([]any)
	if rec.Code != http.StatusOK || len(requests) != 1 {
		t.Fatalf("list connect requests = %d %s", rec.Code, rec.Body.String())
	}

	rec, accepted := doJSON(t, mux, http.MethodPost, "/link-pair/v0/connect-requests/"+requestID+"/accept", map[string]any{})
	if rec.Code != http.StatusOK || accepted["status"] != "accepted" {
		t.Fatalf("accept connect request = %d %s", rec.Code, rec.Body.String())
	}
	if relay, _ := accepted["relaySession"].(map[string]any); relay == nil || relay["token"] == "" {
		t.Fatalf("accepted connect request missing relay session: %s", rec.Body.String())
	}

	rec, _ = doJSON(t, mux, http.MethodDelete, "/link-pair/v0/devices/"+deviceID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke device = %d %s", rec.Code, rec.Body.String())
	}
	rec, listed = doJSON(t, mux, http.MethodGet, "/link-pair/v0/devices", nil)
	devices, _ = listed["devices"].([]any)
	if rec.Code != http.StatusOK || len(devices) != 0 {
		t.Fatalf("devices after revoke = %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, mux, http.MethodPost, "/link-pair/v0/connect-requests", map[string]any{"deviceId": deviceID})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("connect request from revoked device status = %d, want 403", rec.Code)
	}
}
