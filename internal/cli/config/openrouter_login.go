// OpenRouter 浏览器登录：本地回环回调服务器 + PKCE (S256) + 用授权码换取 API key。
//
// 来源：extensions/cli/src/config/openrouterLogin.ts
package config

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const (
	openRouterAuthURL     = "https://openrouter.ai/auth"
	openRouterKeysURL     = "https://openrouter.ai/api/v1/auth/keys"
	openRouterAuthTimeout = 5 * time.Minute
)

// openRouterKeysURLVar 是换取密钥的端点；测试通过它指向本地 httptest 服务。
var openRouterKeysURLVar = openRouterKeysURL

// PKCEPair 是一对 PKCE verifier/challenge。
type PKCEPair struct {
	Verifier  string
	Challenge string
}

// CodeChallengeS256 计算 RFC 7636 的 S256 challenge。
func CodeChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// GeneratePKCE 生成随机 verifier 及对应 challenge。
func GeneratePKCE() PKCEPair {
	verifier := randomBase64URL(32)
	return PKCEPair{Verifier: verifier, Challenge: CodeChallengeS256(verifier)}
}

func randomBase64URL(size int) string {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand 失败几乎不可恢复；返回空串让上层显式失败。
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

// BuildAuthURL 构造带 challenge、回调地址与 state 的授权地址。
func BuildAuthURL(callbackURL, challenge, state string) string {
	parsed, _ := url.Parse(openRouterAuthURL)
	query := parsed.Query()
	query.Set("code_challenge", challenge)
	query.Set("code_challenge_method", "S256")
	if callbackURL != "" {
		query.Set("callback_url", callbackURL)
	}
	if state != "" {
		query.Set("state", state)
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// ParseCodeFromRequestLine 从回调请求行中取出 code；没有返回 ("", false)。
func ParseCodeFromRequestLine(line string) (string, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return "", false
	}
	parsed, err := url.Parse(fields[1])
	if err != nil {
		return "", false
	}
	code := strings.TrimSpace(parsed.Query().Get("code"))
	if code == "" {
		return "", false
	}
	return code, true
}

// CallbackServer 是等待 OAuth 回调的本地服务器。
type CallbackServer struct {
	URL             string
	waitForCodeFunc func(timeout time.Duration, ctx context.Context) *string
	closeFunc       func() error
}

// WaitForCode 等待回调 code；超时、取消或关闭返回 nil。
func (c *CallbackServer) WaitForCode(timeout time.Duration, ctx context.Context) *string {
	return c.waitForCodeFunc(timeout, ctx)
}

// Close 关闭本地监听并唤醒仍等待的调用方。
func (c *CallbackServer) Close() error {
	return c.closeFunc()
}

func equalState(actual string, present bool, expected string) bool {
	if !present {
		return false
	}
	left := []byte(actual)
	right := []byte(expected)
	return len(left) == len(right) && subtle.ConstantTimeCompare(left, right) == 1
}

// StartCallbackServer 在 127.0.0.1 随机端口启动回调服务器。
// state 为空表示不校验 state。
func StartCallbackServer(state string) (*CallbackServer, error) {
	var mu sync.Mutex
	var pendingCode *string
	closed := false
	waiters := map[chan string]struct{}{}

	notify := func(code string) {
		for waiter := range waiters {
			select {
			case waiter <- code:
			default:
			}
		}
		waiters = map[chan string]struct{}{}
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		code := strings.TrimSpace(query.Get("code"))
		stateValues, statePresent := query["state"]
		stateValue := ""
		if len(stateValues) > 0 {
			stateValue = stateValues[0]
		}
		stateOK := state == "" || equalState(stateValue, statePresent, state)

		mu.Lock()
		accepted := !closed && pendingCode == nil && r.Method == http.MethodGet &&
			r.URL.Path == "/callback" && code != "" && stateOK
		if accepted {
			copied := code
			pendingCode = &copied
		}
		mu.Unlock()

		body := "Waiting for a valid sign-in callback."
		status := http.StatusBadRequest
		if accepted {
			body = "Signed in. You can close this page and return to the terminal."
			status = http.StatusOK
		} else if r.URL.Path == "/favicon.ico" {
			status = http.StatusOK
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		w.Header().Set("Connection", "close")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))

		if accepted {
			mu.Lock()
			notify(code)
			mu.Unlock()
		}
	})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: handler}
	go func() {
		_ = server.Serve(listener)
	}()

	address := listener.Addr().(*net.TCPAddr)
	callback, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d/callback", address.Port))
	if state != "" {
		query := callback.Query()
		query.Set("state", state)
		callback.RawQuery = query.Encode()
	}

	return &CallbackServer{
		URL: callback.String(),
		waitForCodeFunc: func(timeout time.Duration, ctx context.Context) *string {
			if ctx == nil {
				ctx = context.Background()
			}
			mu.Lock()
			if pendingCode != nil {
				copied := *pendingCode
				mu.Unlock()
				return &copied
			}
			if closed || ctx.Err() != nil {
				mu.Unlock()
				return nil
			}
			waiter := make(chan string, 1)
			waiters[waiter] = struct{}{}
			mu.Unlock()

			timer := time.NewTimer(timeout)
			defer timer.Stop()
			select {
			case code := <-waiter:
				if code == "" {
					return nil
				}
				return &code
			case <-timer.C:
				mu.Lock()
				delete(waiters, waiter)
				mu.Unlock()
				return nil
			case <-ctx.Done():
				mu.Lock()
				delete(waiters, waiter)
				mu.Unlock()
				return nil
			}
		},
		closeFunc: func() error {
			mu.Lock()
			if closed {
				mu.Unlock()
				return nil
			}
			closed = true
			notify("")
			mu.Unlock()
			return server.Close()
		},
	}, nil
}

// ExchangeCodeForKey 用 PKCE 授权码向 OpenRouter 换取 API key。
func ExchangeCodeForKey(code, verifier string, signal context.Context) (string, error) {
	if signal == nil {
		signal = context.Background()
	}
	ctx, cancel := context.WithTimeout(signal, 30*time.Second)
	defer cancel()

	payload, _ := json.Marshal(map[string]string{
		"code":                  code,
		"code_verifier":         verifier,
		"code_challenge_method": "S256",
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, openRouterKeysURLVar, strings.NewReader(string(payload)))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", errors.New(i18n.T("setup.openrouterFailed", map[string]any{"status": response.StatusCode}))
	}
	var body struct {
		Key any `json:"key"`
	}
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	_ = json.Unmarshal(raw, &body)
	key := ""
	if value, ok := body.Key.(string); ok {
		key = strings.TrimSpace(value)
	}
	if key == "" {
		return "", errors.New(i18n.T("setup.openrouterNoKey", nil))
	}
	return key, nil
}

// BrowserLoginResult 是浏览器登录结果；失败时 Key 为空、Error 有原因。
type BrowserLoginResult struct {
	Key   string
	URL   string
	Error string
}

// BrowserLoginOptions 控制浏览器登录。
type BrowserLoginOptions struct {
	Ctx       context.Context
	TimeoutMs int
	OnURL     func(string)
}

// openBrowserURL 用系统默认浏览器打开地址。
func openBrowserURL(target string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", target)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		command = exec.Command("xdg-open", target)
	}
	return command.Start()
}

// StartBrowserLogin 执行完整的浏览器登录流程；openBrowser 为 nil 时使用系统浏览器。
func StartBrowserLogin(openBrowser func(string) error, options BrowserLoginOptions) (BrowserLoginResult, error) {
	if openBrowser == nil {
		openBrowser = openBrowserURL
	}
	ctx := options.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return BrowserLoginResult{Error: i18n.T("setup.browserLoginCancelled", nil)}, nil
	}

	pkce := GeneratePKCE()
	state := randomBase64URL(32)
	callback, err := StartCallbackServer(state)
	if err != nil {
		return BrowserLoginResult{}, err
	}
	authURL := BuildAuthURL(callback.URL, pkce.Challenge, state)
	defer func() { _ = callback.Close() }()

	if options.OnURL != nil {
		options.OnURL(authURL)
	}
	// 打开浏览器失败不影响等待回调（用户可手动打开 URL）。
	go func() { _ = openBrowser(authURL) }()

	timeoutMs := options.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = int(openRouterAuthTimeout / time.Millisecond)
	}
	code := callback.WaitForCode(time.Duration(timeoutMs)*time.Millisecond, ctx)
	if code == nil {
		if ctx.Err() != nil {
			return BrowserLoginResult{URL: authURL, Error: i18n.T("setup.browserLoginCancelled", nil)}, nil
		}
		return BrowserLoginResult{URL: authURL, Error: i18n.T("setup.browserLoginTimedOut", nil)}, nil
	}

	key, err := ExchangeCodeForKey(*code, pkce.Verifier, ctx)
	if err != nil {
		if ctx.Err() != nil {
			return BrowserLoginResult{URL: authURL, Error: i18n.T("setup.browserLoginCancelled", nil)}, nil
		}
		return BrowserLoginResult{URL: authURL}, err
	}
	return BrowserLoginResult{Key: key, URL: authURL}, nil
}
