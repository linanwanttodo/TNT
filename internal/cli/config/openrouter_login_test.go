// OpenRouter 浏览器登录测试：PKCE 向量、授权地址、回调解析、state 校验与换取密钥。
//
// 来源：extensions/cli/src/config/openrouterLogin.test.ts
package config

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func httpGetAndDrain(t *testing.T, target string) int {
	t.Helper()
	response, err := http.Get(target)
	if err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode
}

func TestCodeChallengeS256Vector(t *testing.T) {
	got := CodeChallengeS256("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("unexpected vector result: %s", got)
	}
}

func TestGeneratePKCE(t *testing.T) {
	pair := GeneratePKCE()
	if len(pair.Verifier) < 43 {
		t.Fatalf("verifier too short: %d", len(pair.Verifier))
	}
	if !regexp.MustCompile(`^[A-Za-z0-9._~-]+$`).MatchString(pair.Verifier) {
		t.Fatalf("verifier has invalid characters: %q", pair.Verifier)
	}
	if pair.Challenge != CodeChallengeS256(pair.Verifier) {
		t.Fatalf("challenge mismatch")
	}
	if regexp.MustCompile(`[=+/]`).MatchString(pair.Challenge) {
		t.Fatalf("challenge must be base64url without padding: %q", pair.Challenge)
	}
}

func TestBuildAuthURL(t *testing.T) {
	raw := BuildAuthURL("http://localhost:51234/callback", "CHAL", "STATE")
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	if parsed.Scheme+"://"+parsed.Host != "https://openrouter.ai" || parsed.Path != "/auth" {
		t.Fatalf("unexpected origin/path: %s", raw)
	}
	if query.Get("code_challenge") != "CHAL" || query.Get("code_challenge_method") != "S256" ||
		query.Get("state") != "STATE" || query.Get("callback_url") != "http://localhost:51234/callback" {
		t.Fatalf("unexpected query: %s", raw)
	}
}

func TestParseCodeFromRequestLine(t *testing.T) {
	code, ok := ParseCodeFromRequestLine("GET /callback?code=abc%2Bxyz HTTP/1.1")
	if !ok || code != "abc+xyz" {
		t.Fatalf("want abc+xyz, got %q (%v)", code, ok)
	}
	if _, ok := ParseCodeFromRequestLine("GET /callback HTTP/1.1"); ok {
		t.Fatalf("expected no code")
	}
}

func TestCallbackServerRejectsMismatchedStateAndIgnoresFavicon(t *testing.T) {
	callback, err := StartCallbackServer("expected-state")
	if err != nil {
		t.Fatal(err)
	}
	defer callback.Close()

	if status := httpGetAndDrain(t, strings.Replace(callback.URL, "/callback", "/favicon.ico", 1)); status != 200 {
		t.Fatalf("favicon should return 200, got %d", status)
	}
	parsed, _ := url.Parse(callback.URL)
	origin := parsed.Scheme + "://" + parsed.Host
	if status := httpGetAndDrain(t, origin+"/callback?code=wrong&state=other"); status != 400 {
		t.Fatalf("mismatched state should return 400, got %d", status)
	}
	code := callback.WaitForCode(30*time.Millisecond, context.Background())
	if code != nil {
		t.Fatalf("expected no code, got %q", *code)
	}
}

func TestStartBrowserLoginCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	opened := make(chan struct{}, 1)
	pending := make(chan BrowserLoginResult, 1)
	go func() {
		result, _ := StartBrowserLogin(func(string) error {
			opened <- struct{}{}
			return nil
		}, BrowserLoginOptions{Ctx: ctx, TimeoutMs: 5000})
		pending <- result
	}()
	select {
	case <-opened:
	case <-time.After(2 * time.Second):
		t.Fatal("browser was not opened")
	}
	cancel()
	select {
	case result := <-pending:
		if result.Error != i18n.T("setup.browserLoginCancelled", nil) {
			t.Fatalf("unexpected result: %+v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("login did not finish after cancel")
	}
}

func TestStartBrowserLoginTimeout(t *testing.T) {
	started := time.Now()
	result, err := StartBrowserLogin(func(string) error { return nil }, BrowserLoginOptions{TimeoutMs: 20})
	if err != nil {
		t.Fatal(err)
	}
	if result.Error != i18n.T("setup.browserLoginTimedOut", nil) {
		t.Fatalf("unexpected result: %+v", result)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
}

func TestStartBrowserLoginSuccess(t *testing.T) {
	keysServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"code":"test-code"`) {
			t.Errorf("request body missing code: %s", string(body))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"key":"sk-or-v1-live"}`))
	}))
	defer keysServer.Close()
	previousKeysURL := openRouterKeysURLVar
	openRouterKeysURLVar = keysServer.URL
	defer func() { openRouterKeysURLVar = previousKeysURL }()

	authURLs := make(chan string, 1)
	resultCh := make(chan BrowserLoginResult, 1)
	errCh := make(chan error, 1)
	go func() {
		result, err := StartBrowserLogin(func(target string) error {
			authURLs <- target
			return nil
		}, BrowserLoginOptions{TimeoutMs: 5000})
		if err != nil {
			errCh <- err
			return
		}
		resultCh <- result
	}()

	var authURL string
	select {
	case authURL = <-authURLs:
	case <-time.After(2 * time.Second):
		t.Fatal("browser was not opened")
	}
	parsedAuth, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	callbackURL := parsedAuth.Query().Get("callback_url")
	if callbackURL == "" {
		t.Fatal("missing callback_url")
	}
	parsedCallback, err := url.Parse(callbackURL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsedCallback.Query()
	query.Set("code", "test-code")
	parsedCallback.RawQuery = query.Encode()
	if status := httpGetAndDrain(t, parsedCallback.String()); status != 200 {
		t.Fatalf("callback should return 200, got %d", status)
	}

	select {
	case result := <-resultCh:
		if result.Key != "sk-or-v1-live" {
			t.Fatalf("unexpected key: %+v", result)
		}
	case err := <-errCh:
		t.Fatal(err)
	case <-time.After(2 * time.Second):
		t.Fatal("login did not finish")
	}
}

func TestExchangeCodeForKeyFailure(t *testing.T) {
	keysServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{}"))
	}))
	defer keysServer.Close()
	previousKeysURL := openRouterKeysURLVar
	openRouterKeysURLVar = keysServer.URL
	defer func() { openRouterKeysURLVar = previousKeysURL }()

	if _, err := ExchangeCodeForKey("code", "verifier", context.Background()); err == nil {
		t.Fatal("expected an error for a response without key")
	}
}
