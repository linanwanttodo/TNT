// `tnt login`：设备码登录。向服务端申请设备码 → 在浏览器打开确认页 → 轮询换取令牌 →
// 写入本机凭证（与 `tnt --remote` 使用同一份登录会话）。
package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/auth"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const loginCLIUsage = `Usage: tnt login [--server <url>] [--no-browser]

Opens the TNT web page in your browser. Sign in there and confirm the device;
this terminal keeps polling until the token arrives and then saves it locally.

Options:
  --server <url>   Server to log in to (default: $TNT_API_BASE or the public server)
  --no-browser     Print the URL instead of opening a browser
  -h, --help       Show this help`

// loginPollInterval 是轮询令牌的基础间隔，测试可调小。
var loginPollInterval = 5 * time.Second

type loginCodeResponse struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_uri_complete"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

type loginTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Error        string `json:"error"`
	User         struct {
		Email string `json:"email"`
	} `json:"user"`
}

// RunLoginCLI 是 login 子命令入口。
func RunLoginCLI(args []string, stdout, stderr io.Writer) int {
	server := ""
	noBrowser := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, loginCLIUsage)
			return 0
		case arg == "--no-browser":
			noBrowser = true
		case arg == "--server":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "error: option '--server' argument missing")
				return 1
			}
			server = args[i+1]
			i++
		case strings.HasPrefix(arg, "--server="):
			server = strings.TrimPrefix(arg, "--server=")
		default:
			fmt.Fprintf(stderr, "error: unknown option '%s'\n", arg)
			return 1
		}
	}
	base, err := resolvePairingServer(server)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	code, err := requestLoginCode(ctx, base)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Open this link to sign in and confirm the device:\n  %s\nUser code: %s\n", code.VerificationURL, code.UserCode)
	if !noBrowser {
		openBrowser(code.VerificationURL)
	}
	session, err := pollLoginToken(ctx, base, code)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if err := auth.SaveOpenCodeLogin(session, ""); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Signed in as %s on %s\nCredentials saved to %s\n", session.Email, base, auth.OpenCodeLoginPath(""))
	return 0
}

// requestLoginCode 向服务端申请设备码与用户码。
func requestLoginCode(ctx context.Context, base string) (loginCodeResponse, error) {
	var code loginCodeResponse
	status, raw, err := loginPost(ctx, base+"/api/oauth/device/code", map[string]any{"client_id": "tnt-cli", "client_name": "TNT CLI"})
	if err != nil {
		return code, err
	}
	if status != http.StatusOK {
		return code, errors.New(responseError(status, raw).Error())
	}
	if err := json.Unmarshal(raw, &code); err != nil {
		return code, err
	}
	if code.DeviceCode == "" || code.UserCode == "" || code.VerificationURL == "" {
		return code, errors.New(i18n.T("login.incomplete", nil))
	}
	if code.ExpiresIn <= 0 {
		code.ExpiresIn = 600
	}
	if code.Interval <= 0 {
		code.Interval = int(loginPollInterval.Seconds())
	}
	return code, nil
}

// pollLoginToken 轮询令牌端点直到用户在网页确认，成功返回待保存的登录会话。
func pollLoginToken(ctx context.Context, base string, code loginCodeResponse) (auth.OpenCodeLoginSession, error) {
	interval := loginPollInterval
	if code.Interval > 0 {
		interval = time.Duration(code.Interval) * time.Second
	}
	deadline := time.Now().Add(time.Duration(code.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		timer := time.NewTimer(interval)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return auth.OpenCodeLoginSession{}, errors.New(i18n.T("login.cancelled", nil))
		}
		status, raw, err := loginPost(ctx, base+"/api/oauth/device/token", map[string]any{
			"grant_type":  "urn:ietf:params:oauth:grant-type:device_code",
			"device_code": code.DeviceCode,
		})
		if err != nil {
			return auth.OpenCodeLoginSession{}, err
		}
		var token loginTokenResponse
		_ = json.Unmarshal(raw, &token)
		switch token.Error {
		case "authorization_pending":
			continue
		case "slow_down":
			interval += 5 * time.Second
			continue
		case "expired_token":
			return auth.OpenCodeLoginSession{}, errors.New(i18n.T("login.expired", nil))
		case "access_denied":
			return auth.OpenCodeLoginSession{}, errors.New(i18n.T("login.denied", nil))
		case "":
		default:
			return auth.OpenCodeLoginSession{}, fmt.Errorf("%s", i18n.T("login.error", map[string]any{"error": token.Error}))
		}
		if status != http.StatusOK || token.AccessToken == "" || token.RefreshToken == "" {
			return auth.OpenCodeLoginSession{}, fmt.Errorf("%s", i18n.T("login.failed", map[string]any{"status": status}))
		}
		expiresIn := token.ExpiresIn
		if expiresIn <= 0 {
			expiresIn = 30 * 24 * 60 * 60
		}
		return auth.OpenCodeLoginSession{
			AccessToken:  token.AccessToken,
			RefreshToken: token.RefreshToken,
			ExpiresAt:    time.Now().Add(time.Duration(expiresIn) * time.Second).UnixMilli(),
			Email:        token.User.Email,
			Server:       base,
		}, nil
	}
	return auth.OpenCodeLoginSession{}, errors.New(i18n.T("login.expired", nil))
}

// refreshLoginSession 用 refresh_token 续期已过期的会话；失败时调用方提示重新登录。
func refreshLoginSession(ctx context.Context, session auth.OpenCodeLoginSession) (auth.OpenCodeLoginSession, error) {
	status, raw, err := loginPost(ctx, session.Server+"/api/oauth/device/token", map[string]any{
		"grant_type":    "refresh_token",
		"refresh_token": session.RefreshToken,
	})
	if err != nil {
		return auth.OpenCodeLoginSession{}, err
	}
	var token loginTokenResponse
	_ = json.Unmarshal(raw, &token)
	if status != http.StatusOK || token.AccessToken == "" || token.RefreshToken == "" {
		return auth.OpenCodeLoginSession{}, errors.New(i18n.T("login.expired", nil))
	}
	refreshed := session
	refreshed.AccessToken = token.AccessToken
	refreshed.RefreshToken = token.RefreshToken
	refreshed.ExpiresAt = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second).UnixMilli()
	return refreshed, nil
}

// loginPost 向服务端发送 JSON 请求并返回状态码与响应体。
func loginPost(ctx context.Context, url string, payload any) (int, []byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(encoded))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, raw, nil
}

// openBrowser 尽力打开系统浏览器，失败时链接仍已打印在终端。
func openBrowser(url string) {
	var name string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler"}
	default:
		name = "xdg-open"
	}
	_ = exec.Command(name, append(args, url)...).Start()
}
