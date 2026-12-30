// 来源：core/auth/opencodeLogin.vitest.ts
package auth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func mockResponse(status int, body any) *http.Response {
	encoded, _ := json.Marshal(body)
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(string(encoded))),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
}

func TestResolveVerificationURL(t *testing.T) {
	got, err := ResolveVerificationURL("https://opencode.ai/console", "/console/device?user_code=ABCD")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://opencode.ai/console/device?user_code=ABCD" {
		t.Errorf("ResolveVerificationURL = %q", got)
	}
}

func TestRequestOpenCodeDeviceCode(t *testing.T) {
	var captured *http.Request
	var body map[string]any
	fetcher := func(req *http.Request) (*http.Response, error) {
		captured = req
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &body)
		return mockResponse(200, map[string]any{
			"device_code":               "dev",
			"user_code":                 "ABCD-EFGH",
			"verification_uri":          "/console/device",
			"verification_uri_complete": "/console/device?user_code=ABCD-EFGH&client_id=opencode-cli",
			"expires_in":                600,
			"interval":                  5,
		}), nil
	}
	device, err := RequestOpenCodeDeviceCode(context.Background(), "https://opencode.ai/console", fetcher)
	if err != nil {
		t.Fatal(err)
	}
	if device.DeviceCode != "dev" || device.UserCode != "ABCD-EFGH" || device.IntervalMs != 5000 {
		t.Errorf("device = %+v", device)
	}
	if !strings.Contains(device.VerificationURL, "opencode.ai/console/device") {
		t.Errorf("verificationUrl = %q", device.VerificationURL)
	}
	if captured == nil || body["client_id"] != "opencode-cli" {
		t.Errorf("request body = %v", body)
	}
}

func TestPollsThroughAuthorizationPending(t *testing.T) {
	calls := 0
	fetcher := func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(req.URL.String(), "/auth/device/token"):
			calls++
			if calls == 1 {
				return mockResponse(400, map[string]any{"error": "authorization_pending"}), nil
			}
			return mockResponse(200, map[string]any{
				"access_token":  "access",
				"refresh_token": "refresh",
				"expires_in":    3600,
				"org_id":        "org-1",
			}), nil
		case strings.HasSuffix(req.URL.String(), "/api/user"):
			return mockResponse(200, map[string]any{"id": "user-1", "email": "dev@example.com"}), nil
		}
		return mockResponse(404, map[string]any{}), nil
	}
	sleeps := 0
	sleep := func(ctx context.Context, ms int64) error {
		sleeps++
		return nil
	}
	session, err := CompleteOpenCodeDeviceSignIn(context.Background(), OpenCodeDeviceCode{
		DeviceCodeInfo: DeviceCodeInfo{
			UserCode:        "ABCD",
			VerificationURL: "https://opencode.ai/console/device",
			ExpiresAt:       nowMs() + 60_000,
		},
		DeviceCode: "dev",
		IntervalMs: 1,
		Server:     "https://opencode.ai/console",
	}, SignInOptions{Fetcher: fetcher, Sleep: sleep})
	if err != nil {
		t.Fatal(err)
	}
	if session.AccessToken != "access" || session.RefreshToken != "refresh" || session.OrgID != "org-1" || session.Email != "dev@example.com" {
		t.Errorf("session = %+v", session)
	}
	if sleeps != 2 {
		t.Errorf("sleep calls = %d, want 2", sleeps)
	}
}

func TestStoresSessionWithOwnerOnlyPermissions(t *testing.T) {
	dir, err := os.MkdirTemp("", "tnt-opencode-login-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	err = SaveOpenCodeLogin(OpenCodeLoginSession{
		AccessToken:  "access",
		RefreshToken: "refresh",
		ExpiresAt:    123,
		Server:       OpenCodeConsoleServer,
	}, dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded := LoadOpenCodeLogin(dir)
	if loaded == nil || loaded.AccessToken != "access" {
		t.Fatalf("loaded = %+v", loaded)
	}
	info, err := os.Stat(filepath.Join(dir, "opencode-login.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("mode = %o, want 600", mode)
		}
	}
	ClearOpenCodeLogin(dir)
	if LoadOpenCodeLogin(dir) != nil {
		t.Error("session still present after clear")
	}
}

func TestDeviceCodeErrorPaths(t *testing.T) {
	fetcher := func(req *http.Request) (*http.Response, error) {
		return mockResponse(500, map[string]any{}), nil
	}
	if _, err := RequestOpenCodeDeviceCode(context.Background(), "https://opencode.ai/console", fetcher); err == nil {
		t.Fatal("expected error for non-ok response")
	}
	expired := func(req *http.Request) (*http.Response, error) {
		return mockResponse(400, map[string]any{"error": "expired_token"}), nil
	}
	_, err := CompleteOpenCodeDeviceSignIn(context.Background(), OpenCodeDeviceCode{
		DeviceCodeInfo: DeviceCodeInfo{ExpiresAt: nowMs() + 60_000},
		DeviceCode:     "dev",
		IntervalMs:     1,
		Server:         "https://opencode.ai/console",
	}, SignInOptions{Fetcher: expired, Sleep: func(context.Context, int64) error { return nil }})
	if err == nil {
		t.Fatal("expected error for expired_token")
	}
}
