// 文件说明：测试令牌桶限流、公共端点保护、鉴权请求校验与请求体大小限制等安全加固行为。
package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/hub"
)

// useHighLimit 在测试期间把公共限流器调到很高，避免干扰非限流用例。
func useHighLimit(t *testing.T) {
	t.Helper()
	restore := resetPublicLimiter(newRateLimiter(100000, 100000))
	t.Cleanup(restore)
	// 账号严格限流器同样放宽，避免测试之间相互影响。
	t.Cleanup(resetAuthLimiter(newRateLimiter(100000, 100000)))
}

// TestTokenBucketLimiter 验证令牌桶的容量消耗、等待时间计算、IP 隔离与令牌补充。
func TestTokenBucketLimiter(t *testing.T) {
	base := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	now := base
	l := newRateLimiter(60, 2) // 每秒补充 1 个令牌，桶容量 2
	l.now = func() time.Time { return now }

	if ok, _ := l.allow("10.0.0.1"); !ok {
		t.Fatalf("首次请求应被允许")
	}
	if ok, _ := l.allow("10.0.0.1"); !ok {
		t.Fatalf("第二次请求应被允许")
	}
	ok, wait := l.allow("10.0.0.1")
	if ok {
		t.Fatalf("令牌耗尽后请求应被拒绝")
	}
	if wait < time.Second || wait > time.Second+time.Millisecond {
		t.Fatalf("等待时间 = %v, 期望约 1s", wait)
	}
	if ok, _ := l.allow("10.0.0.2"); !ok {
		t.Fatalf("不同 IP 应拥有独立令牌桶")
	}
	now = now.Add(time.Second)
	if ok, _ := l.allow("10.0.0.1"); !ok {
		t.Fatalf("补充一个令牌后请求应被允许")
	}
}

// TestRateLimitMiddleware429 验证超限请求返回 429 与 Retry-After，且不影响其他 IP。
func TestRateLimitMiddleware429(t *testing.T) {
	l := newRateLimiter(60, 1)
	calls := 0
	h := rateLimitMiddleware(l, func(w http.ResponseWriter, r *http.Request) {
		calls++
		writeJSON(w, map[string]any{"ok": true})
	})
	req := func(ip string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/protected", nil)
		r.RemoteAddr = ip + ":4321"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	if rec := req("192.0.2.10"); rec.Code != http.StatusOK {
		t.Fatalf("首次请求状态 = %d", rec.Code)
	}
	rec := req("192.0.2.10")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("超限状态 = %d, 期望 429", rec.Code)
	}
	retry := rec.Header().Get("Retry-After")
	if n, err := strconv.Atoi(retry); err != nil || n < 1 {
		t.Fatalf("Retry-After = %q, 期望正整数", retry)
	}
	if rec := req("192.0.2.11"); rec.Code != http.StatusOK {
		t.Fatalf("其他 IP 状态 = %d, 期望 200", rec.Code)
	}
	if calls != 2 {
		t.Fatalf("处理函数调用次数 = %d, 期望 2", calls)
	}
}

// TestRateLimitFromEnv 验证环境变量配置限流参数以及非法值回退默认配置。
func TestRateLimitFromEnv(t *testing.T) {
	t.Setenv("BAREZEN_RATE_LIMIT", "30")
	l := newRateLimiterFromEnv()
	if l.rate != 0.5 {
		t.Fatalf("rate = %v, 期望 0.5/秒", l.rate)
	}
	if l.burst != 5 {
		t.Fatalf("burst = %v, 期望 5", l.burst)
	}

	for _, bad := range []string{"abc", "0", "-5", "NaN"} {
		t.Setenv("BAREZEN_RATE_LIMIT", bad)
		l = newRateLimiterFromEnv()
		if l.rate != defaultRateLimitPerMinute/60.0 {
			t.Fatalf("非法配置 %q 应回退默认值，rate = %v", bad, l.rate)
		}
	}
}

// TestProtectedEndpointsRateLimited 验证注册、忘记密码、遥测、配对与 WebSocket 端点均受限流保护。
func TestProtectedEndpointsRateLimited(t *testing.T) {
	cases := []struct {
		name  string
		path  string
		mux   func(t *testing.T) *http.ServeMux
		setup func(t *testing.T)
	}{
		{
			name: "auth register",
			path: "/api/auth/register",
			mux: func(t *testing.T) *http.ServeMux {
				mux := http.NewServeMux()
				registerAPIRoutes(mux)
				return mux
			},
		},
		{
			name: "auth forgot",
			path: "/api/auth/forgot",
			mux: func(t *testing.T) *http.ServeMux {
				mux := http.NewServeMux()
				registerAccountRoutes(mux)
				return mux
			},
		},
		{
			name: "telemetry",
			path: "/api/telemetry/batch",
			mux: func(t *testing.T) *http.ServeMux {
				mux := http.NewServeMux()
				h := hub.New()
				t.Cleanup(h.Close)
				registerPublicRateLimitedRoutes(mux, h)
				return mux
			},
		},
		{
			name: "pairing",
			path: "/link-pair/v0/pairing",
			mux: func(t *testing.T) *http.ServeMux {
				mux := http.NewServeMux()
				registerPairingRoutes(mux)
				return mux
			},
		},
		{
			name: "ws upgrade",
			path: "/ws",
			setup: func(t *testing.T) {
				t.Setenv("BAREZEN_REQUIRE_AUTH", "1")
			},
			mux: func(t *testing.T) *http.ServeMux {
				mux := http.NewServeMux()
				h := hub.New()
				t.Cleanup(h.Close)
				registerPublicRateLimitedRoutes(mux, h)
				return mux
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setTestDataDir(t, t.TempDir())
			if tc.setup != nil {
				tc.setup(t)
			}
			restore := resetPublicLimiter(newRateLimiter(1, 1))
			t.Cleanup(restore)
			// 账号限流器的令牌同样按用例重置，否则前面的调用耗完后首个请求就会 429。
			t.Cleanup(resetAuthLimiter(newRateLimiter(1, 1)))

			mux := tc.mux(t)
			body := "{}"
			if tc.path == "/ws" {
				body = ""
			}
			first := testRequest(t, mux, http.MethodPost, tc.path, body, "")
			if first.Code == http.StatusTooManyRequests {
				t.Fatalf("首次请求不应被限流: %s", first.Body.String())
			}
			second := testRequest(t, mux, http.MethodPost, tc.path, body, "")
			if second.Code != http.StatusTooManyRequests {
				t.Fatalf("第二次请求状态 = %d, 期望 429 (%s)", second.Code, second.Body.String())
			}
			if second.Header().Get("Retry-After") == "" {
				t.Fatalf("429 响应缺少 Retry-After")
			}
		})
	}
}

// TestAuthRejectsUnknownFields 验证鉴权接口拒绝包含未知字段的请求且不创建用户。
func TestAuthRejectsUnknownFields(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	useHighLimit(t)
	mux := http.NewServeMux()
	registerAPIRoutes(mux)
	registerAccountRoutes(mux)

	email := "unknown-fields@example.com"
	defer dropTestUser(email)

	cases := []struct {
		path string
		body string
	}{
		{"/api/auth/register", fmt.Sprintf(`{"email":%q,"password":"password123","extra":true}`, email)},
		{"/api/auth/login", fmt.Sprintf(`{"email":%q,"password":"password123","extra":true}`, email)},
		{"/api/auth/forgot", fmt.Sprintf(`{"email":%q,"extra":true}`, email)},
		{"/api/auth/reset", `{"token":"t","password":"password123","extra":true}`},
		{"/api/auth/verify-email", `{"token":"t","extra":true}`},
	}
	for _, tc := range cases {
		rec := testRequest(t, mux, http.MethodPost, tc.path, tc.body, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s 未知字段状态 = %d, 期望 400 (%s)", tc.path, rec.Code, rec.Body.String())
		}
	}
	usersMu.Lock()
	_, exists := users[email]
	usersMu.Unlock()
	if exists {
		t.Fatalf("包含未知字段的注册请求不应创建用户")
	}
}

// TestAuthEmailAndPasswordValidation 验证邮箱格式与密码长度在注册、重置和登录中的校验。
func TestAuthEmailAndPasswordValidation(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	useHighLimit(t)
	mux := http.NewServeMux()
	registerAPIRoutes(mux)
	registerAccountRoutes(mux)

	for _, email := range []string{"not-an-email", "a@b", "a b@example.com", "@example.com", "user@example.", ""} {
		body := fmt.Sprintf(`{"email":%q,"password":"password123"}`, email)
		rec := testRequest(t, mux, http.MethodPost, "/api/auth/register", body, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("非法邮箱 %q 状态 = %d, 期望 400", email, rec.Code)
		}
	}

	email := "valid-pass@example.com"
	defer dropTestUser(email)
	short := testRequest(t, mux, http.MethodPost, "/api/auth/register",
		fmt.Sprintf(`{"email":%q,"password":"short7!"}`, email), "")
	if short.Code != http.StatusBadRequest {
		t.Fatalf("短密码注册状态 = %d, 期望 400", short.Code)
	}
	resetShort := testRequest(t, mux, http.MethodPost, "/api/auth/reset",
		`{"token":"whatever","password":"short7!"}`, "")
	if resetShort.Code != http.StatusBadRequest {
		t.Fatalf("短密码重置状态 = %d, 期望 400", resetShort.Code)
	}
	exact := testRequest(t, mux, http.MethodPost, "/api/auth/register",
		fmt.Sprintf(`{"email":%q,"password":"12345678"}`, email), "")
	if exact.Code != http.StatusOK {
		t.Fatalf("8 位密码注册状态 = %d, 期望 200 (%s)", exact.Code, exact.Body.String())
	}
	loginShort := testRequest(t, mux, http.MethodPost, "/api/auth/login",
		fmt.Sprintf(`{"email":%q,"password":"short7!"}`, email), "")
	if loginShort.Code != http.StatusBadRequest {
		t.Fatalf("短密码登录状态 = %d, 期望 400", loginShort.Code)
	}
}

// TestAuthBodySizeLimit 验证普通 JSON 请求体超限时返回 413。
func TestAuthBodySizeLimit(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	useHighLimit(t)
	mux := http.NewServeMux()
	registerAPIRoutes(mux)

	// 超过 1MB 默认上限的注册请求应返回 413。
	big := strings.Repeat("x", maxJSONBodyBytes+64)
	body := fmt.Sprintf(`{"email":"big@example.com","password":"password123","name":%q}`, big)
	rec := testRequest(t, mux, http.MethodPost, "/api/auth/register", body, "")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("超大请求体状态 = %d, 期望 413 (%s)", rec.Code, rec.Body.String())
	}
}

// TestTelemetryBodySizeLimit 验证遥测请求在 8MB 上限内可接受、超限返回 413。
func TestTelemetryBodySizeLimit(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	useHighLimit(t)

	// 2MB 请求体处于遥测 8MB 上限内，应被接受（未知字段仍被丢弃）。
	pad2 := strings.Repeat("a", 2<<20)
	okBody := fmt.Sprintf(`{"installationId":"inst","pad":%q}`, pad2)
	rec := testRequest(t, http.HandlerFunc(handleTelemetryBatch), http.MethodPost, "/api/telemetry/batch", okBody, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("2MB 遥测请求状态 = %d, 期望 200 (%s)", rec.Code, rec.Body.String())
	}

	// 超过 8MB 上限应返回 413。
	pad9 := strings.Repeat("a", maxTelemetryBodyBytes+64)
	bigBody := fmt.Sprintf(`{"installationId":"inst","pad":%q}`, pad9)
	rec = testRequest(t, http.HandlerFunc(handleTelemetryBatch), http.MethodPost, "/api/telemetry/batch", bigBody, "")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("超大遥测请求状态 = %d, 期望 413 (%s)", rec.Code, rec.Body.String())
	}
}

// TestValidEmailHelper 验证邮箱校验辅助函数对合法与非法输入的处理。
func TestValidEmailHelper(t *testing.T) {
	for _, email := range []string{"user@example.com", "a.b+tag@sub.example.co"} {
		if !validEmail(email) {
			t.Fatalf("合法邮箱 %q 被拒绝", email)
		}
	}
	for _, email := range []string{"", "plain", "a@b", "a@.com", "a@b..com", "a b@c.com", "Name <a@b.com>"} {
		if validEmail(email) {
			t.Fatalf("非法邮箱 %q 被接受", email)
		}
	}
}
