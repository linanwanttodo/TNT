package commands

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/auth"
)

// fakeLoginServer 模拟设备码端点：首次轮询返回待确认，之后签发令牌。
type fakeLoginServer struct {
	mu    sync.Mutex
	polls int
}

func (f *fakeLoginServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/oauth/device/code", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code":               "device-1",
			"user_code":                 "ABCD-EFGH",
			"verification_uri_complete": "http://127.0.0.1/oauth/device?user_code=ABCD-EFGH",
			"expires_in":                60,
			"interval":                  0,
		})
	})
	mux.HandleFunc("/api/oauth/device/token", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.polls++
		polls := f.polls
		f.mu.Unlock()
		if polls == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "authorization_pending"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "access-1",
			"refresh_token": "refresh-1",
			"expires_in":    3600,
			"user":          map[string]any{"email": "lin@example.test"},
		})
	})
	return mux
}

// TestRunLoginCLI 验证设备码登录：打印授权链接、轮询到令牌并把凭证写进本机登录会话。
func TestRunLoginCLI(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	old := loginPollInterval
	loginPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { loginPollInterval = old })

	server := httptest.NewServer((&fakeLoginServer{}).handler())
	defer server.Close()

	var out, errOut bytes.Buffer
	if code := RunLoginCLI([]string{"--server", server.URL, "--no-browser"}, &out, &errOut); code != 0 {
		t.Fatalf("RunLoginCLI = %d, stderr = %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "/oauth/device?user_code=ABCD-EFGH") || !strings.Contains(out.String(), "ABCD-EFGH") {
		t.Fatalf("输出缺少授权链接或设备码: %s", out.String())
	}
	session := auth.LoadOpenCodeLogin("")
	if session == nil || session.AccessToken != "access-1" || session.RefreshToken != "refresh-1" || session.Email != "lin@example.test" {
		t.Fatalf("保存的登录会话异常: %#v", session)
	}
	if session.Server != server.URL || session.ExpiresAt <= time.Now().UnixMilli() {
		t.Fatalf("会话服务端或过期时间异常: %#v", session)
	}
}

// TestRefreshLoginSessionFailure 验证续期失败时返回提示重新登录的错误。
func TestRefreshLoginSessionFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
	}))
	defer server.Close()
	if _, err := refreshLoginSession(t.Context(), auth.OpenCodeLoginSession{Server: server.URL, RefreshToken: "gone"}); err == nil || !strings.Contains(err.Error(), "tnt login") {
		t.Fatalf("续期失败错误 = %v, 期望提示重新登录", err)
	}
}
