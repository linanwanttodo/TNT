// Package auth 实现 OpenCode Console 的设备码登录（Zen 与 Go 共用）。
// 浏览器里展示短用户码，终端轮询令牌，会话保存在配置旁供下次运行读取。
// 来源：core/auth/opencodeLogin.ts
package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const (
	// OpenCodeConsoleServer 是 OpenCode Console 的默认服务地址。
	OpenCodeConsoleServer = "https://opencode.ai/console"
	// OpenCodeClientID 是设备码流程使用的 CLI 客户端 id。
	OpenCodeClientID = "opencode-cli"

	defaultLoginTimeoutMs = 10 * 60 * 1000
)

// DeviceCodeInfo 是展示给用户的设备码信息。
type DeviceCodeInfo struct {
	UserCode        string
	VerificationURL string
	ExpiresAt       int64
}

// OpenCodeLoginSession 是持久化到 opencode-login.json 的登录会话。
type OpenCodeLoginSession struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	// ExpiresAt 是 access token 失效的 epoch 毫秒。
	ExpiresAt int64  `json:"expiresAt"`
	AccountID string `json:"accountId,omitempty"`
	Email     string `json:"email,omitempty"`
	OrgID     string `json:"orgId,omitempty"`
	Server    string `json:"server"`
}

// OpenCodeDeviceCode 是设备授权接口返回的完整设备码。
type OpenCodeDeviceCode struct {
	DeviceCodeInfo
	DeviceCode string
	IntervalMs int64
	Server     string
}

// Fetcher 是可注入的 HTTP 客户端（对应 TS 的 typeof fetch）。
type Fetcher func(req *http.Request) (*http.Response, error)

// DefaultFetcher 使用标准库 HTTP 客户端。
func DefaultFetcher(req *http.Request) (*http.Response, error) {
	return http.DefaultClient.Do(req)
}

// LoginOptions 是登录流程的可选参数。TS 的 AbortSignal 在 Go 中用 ctx 表示。
type LoginOptions struct {
	OnDeviceCode func(info DeviceCodeInfo)
	TimeoutMs    int64
	Fetcher      Fetcher
	// Sleep 等待指定毫秒；测试注入立即返回的实现。ctx 取消时返回错误。
	Sleep  func(ctx context.Context, ms int64) error
	Server string
}

// SignInOptions 是完成设备码登录时的可选参数子集。
type SignInOptions struct {
	TimeoutMs int64
	Fetcher   Fetcher
	Sleep     func(ctx context.Context, ms int64) error
}

type jsonObject map[string]any

func stringField(value jsonObject, key string) (string, bool) {
	field, ok := value[key].(string)
	if !ok || field == "" {
		return "", false
	}
	return field, true
}

func numberField(value jsonObject, key string, fallback float64) float64 {
	field, ok := value[key].(float64)
	if !ok || field <= 0 {
		return fallback
	}
	return field
}

func defaultSleep(ctx context.Context, ms int64) error {
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return errors.New(i18n.T("setup.opencodeLoginCancelled", nil))
	}
}

func nowMs() int64 { return time.Now().UnixMilli() }

// ResolveVerificationURL 把接口返回的 origin 绝对路径解析到 server 的 origin 上，
// 这样自托管 console 的调用方也会拿到同一个校验 URL。
func ResolveVerificationURL(server, verification string) (string, error) {
	normalized := strings.TrimRight(server, "/")
	base, err := url.Parse(normalized + "/")
	if err != nil {
		return "", err
	}
	origin := &url.URL{Scheme: base.Scheme, Host: base.Host}
	ref, err := url.Parse(verification)
	if err != nil {
		return "", err
	}
	return origin.ResolveReference(ref).String(), nil
}

// RequestOpenCodeDeviceCode 向服务端申请设备码与用户码。
func RequestOpenCodeDeviceCode(ctx context.Context, server string, fetcher Fetcher) (OpenCodeDeviceCode, error) {
	if server == "" {
		server = OpenCodeConsoleServer
	}
	if fetcher == nil {
		fetcher = DefaultFetcher
	}
	normalized := strings.TrimRight(server, "/")
	body, err := doJSON(ctx, fetcher, http.MethodPost, normalized+"/auth/device/code", map[string]any{
		"client_id":          OpenCodeClientID,
		"supports_org_scope": true,
	}, "")
	if err != nil {
		return OpenCodeDeviceCode{}, err
	}
	if body.status < 200 || body.status >= 300 {
		return OpenCodeDeviceCode{}, errors.New(i18n.T("setup.opencodeLoginFailed", map[string]any{"status": body.status}))
	}
	parsed := body.data
	deviceCode, okDevice := stringField(parsed, "device_code")
	userCode, okUser := stringField(parsed, "user_code")
	verification, okVerification := stringField(parsed, "verification_uri_complete")
	if !okVerification {
		verification, okVerification = stringField(parsed, "verification_uri")
	}
	if !okDevice || !okUser || !okVerification {
		return OpenCodeDeviceCode{}, errors.New(i18n.T("setup.opencodeLoginIncomplete", nil))
	}
	verificationURL, err := ResolveVerificationURL(normalized, verification)
	if err != nil {
		return OpenCodeDeviceCode{}, err
	}
	expiresIn := numberField(parsed, "expires_in", 600)
	interval := numberField(parsed, "interval", 5)
	if interval < 1 {
		interval = 1
	}
	return OpenCodeDeviceCode{
		DeviceCodeInfo: DeviceCodeInfo{
			UserCode:        userCode,
			VerificationURL: verificationURL,
			ExpiresAt:       nowMs() + int64(expiresIn)*1000,
		},
		DeviceCode: deviceCode,
		IntervalMs: int64(interval) * 1000,
		Server:     normalized,
	}, nil
}

type jsonResponse struct {
	status int
	data   jsonObject
}

func doJSON(ctx context.Context, fetcher Fetcher, method, endpoint string, payload any, bearer string) (jsonResponse, error) {
	var reader io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return jsonResponse{}, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return jsonResponse{}, err
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := fetcher(req)
	if err != nil {
		return jsonResponse{}, err
	}
	defer resp.Body.Close()
	parsed := jsonObject{}
	if raw, err := io.ReadAll(resp.Body); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &parsed)
	}
	return jsonResponse{status: resp.StatusCode, data: parsed}, nil
}

func readAccount(ctx context.Context, server, accessToken string, fetcher Fetcher) (accountID, email, orgID string) {
	body, err := doJSON(ctx, fetcher, http.MethodGet, server+"/api/user", nil, accessToken)
	if err != nil || body.status < 200 || body.status >= 300 {
		return "", "", ""
	}
	accountID, _ = stringField(body.data, "id")
	email, _ = stringField(body.data, "email")
	return accountID, email, ""
}

// CompleteOpenCodeDeviceSignIn 轮询令牌接口直到浏览器完成授权，返回登录会话。
func CompleteOpenCodeDeviceSignIn(ctx context.Context, device OpenCodeDeviceCode, options SignInOptions) (OpenCodeLoginSession, error) {
	fetcher := options.Fetcher
	if fetcher == nil {
		fetcher = DefaultFetcher
	}
	sleep := options.Sleep
	if sleep == nil {
		sleep = defaultSleep
	}
	timeoutMs := options.TimeoutMs
	if timeoutMs == 0 {
		timeoutMs = defaultLoginTimeoutMs
	}
	deadline := device.ExpiresAt
	if abs := nowMs() + timeoutMs; abs < deadline {
		deadline = abs
	}
	intervalMs := device.IntervalMs
	for nowMs() < deadline {
		if ctx.Err() != nil {
			return OpenCodeLoginSession{}, errors.New(i18n.T("setup.opencodeLoginCancelled", nil))
		}
		if err := sleep(ctx, intervalMs); err != nil {
			return OpenCodeLoginSession{}, err
		}
		body, err := doJSON(ctx, fetcher, http.MethodPost, device.Server+"/auth/device/token", map[string]any{
			"grant_type":  "urn:ietf:params:oauth:grant-type:device_code",
			"device_code": device.DeviceCode,
			"client_id":   OpenCodeClientID,
		}, "")
		if err != nil {
			return OpenCodeLoginSession{}, err
		}
		errorCode, _ := stringField(body.data, "error")
		switch errorCode {
		case "authorization_pending":
			continue
		case "slow_down":
			intervalMs += 5000
			continue
		case "expired_token":
			return OpenCodeLoginSession{}, errors.New(i18n.T("setup.opencodeLoginExpired", nil))
		case "access_denied":
			return OpenCodeLoginSession{}, errors.New(i18n.T("setup.opencodeLoginDenied", nil))
		default:
			if errorCode != "" {
				return OpenCodeLoginSession{}, errors.New(i18n.T("setup.opencodeLoginError", map[string]any{"error": errorCode}))
			}
		}
		accessToken, hasAccess := stringField(body.data, "access_token")
		refreshToken, hasRefresh := stringField(body.data, "refresh_token")
		if body.status < 200 || body.status >= 300 || !hasAccess || !hasRefresh {
			return OpenCodeLoginSession{}, errors.New(i18n.T("setup.opencodeLoginFailed", map[string]any{"status": body.status}))
		}
		accountID, email, _ := readAccount(ctx, device.Server, accessToken, fetcher)
		expiresIn := numberField(body.data, "expires_in", 3600)
		session := OpenCodeLoginSession{
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
			ExpiresAt:    nowMs() + int64(expiresIn)*1000,
			AccountID:    accountID,
			Email:        email,
			Server:       device.Server,
		}
		if orgID, ok := stringField(body.data, "org_id"); ok {
			session.OrgID = orgID
		}
		return session, nil
	}
	return OpenCodeLoginSession{}, errors.New(i18n.T("setup.opencodeLoginExpired", nil))
}

// continueHome 等价于 env.continueHome；传空串时解析为 TNT_GLOBAL_DIR 或 ~/.tnt。
// shortcut: 内联 globalDir 规则，待 internal/core/util/env 落盘后替换。
func continueHome(override string) string {
	if override != "" {
		return override
	}
	if dir := os.Getenv("TNT_GLOBAL_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".tnt"
	}
	return filepath.Join(home, ".tnt")
}

// OpenCodeLoginPath 返回登录会话文件路径。
func OpenCodeLoginPath(home string) string {
	path, err := filepath.Abs(filepath.Join(continueHome(home), "opencode-login.json"))
	if err != nil {
		return filepath.Join(continueHome(home), "opencode-login.json")
	}
	return path
}

// LoadOpenCodeLogin 读取持久化的登录会话；文件缺失或内容无效时返回 nil。
func LoadOpenCodeLogin(home string) *OpenCodeLoginSession {
	raw, err := os.ReadFile(OpenCodeLoginPath(home))
	if err != nil {
		return nil
	}
	var parsed struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
		ExpiresAt    any    `json:"expiresAt"`
		AccountID    string `json:"accountId"`
		Email        string `json:"email"`
		OrgID        string `json:"orgId"`
		Server       string `json:"server"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	if parsed.AccessToken == "" {
		return nil
	}
	// refreshToken 必须是字符串（TS 检查 typeof === "string"，空串也算合法）。
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil
	}
	if _, ok := fields["refreshToken"].(string); !ok {
		return nil
	}
	expiresAt := int64(0)
	if value, ok := fields["expiresAt"].(float64); ok {
		expiresAt = int64(value)
	}
	server := parsed.Server
	if server == "" {
		server = OpenCodeConsoleServer
	}
	return &OpenCodeLoginSession{
		AccessToken:  parsed.AccessToken,
		RefreshToken: parsed.RefreshToken,
		ExpiresAt:    expiresAt,
		AccountID:    parsed.AccountID,
		Email:        parsed.Email,
		OrgID:        parsed.OrgID,
		Server:       server,
	}
}

// SaveOpenCodeLogin 原子写入登录会话，并把权限收紧到仅属主可读。
func SaveOpenCodeLogin(session OpenCodeLoginSession, home string) error {
	file := OpenCodeLoginPath(home)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomically(file, string(data)); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		// 文件系统拒绝 chmod 时保留 umask 允许的最接近权限。
		_ = os.Chmod(file, 0o600)
	}
	return nil
}

// ClearOpenCodeLogin 删除登录会话文件。
func ClearOpenCodeLogin(home string) {
	_ = os.Remove(OpenCodeLoginPath(home))
}

// RefreshOpenCodeLogin 用 refresh_token 换新令牌；与设备码轮询分开，无需打开浏览器。
func RefreshOpenCodeLogin(ctx context.Context, session OpenCodeLoginSession, fetcher Fetcher) (OpenCodeLoginSession, error) {
	if fetcher == nil {
		fetcher = DefaultFetcher
	}
	body, err := doJSON(ctx, fetcher, http.MethodPost, session.Server+"/auth/device/token", map[string]any{
		"grant_type":    "refresh_token",
		"refresh_token": session.RefreshToken,
		"client_id":     OpenCodeClientID,
	}, "")
	if err != nil {
		return OpenCodeLoginSession{}, err
	}
	if body.status < 200 || body.status >= 300 {
		return OpenCodeLoginSession{}, errors.New(i18n.T("setup.opencodeLoginFailed", map[string]any{"status": body.status}))
	}
	accessToken, ok := stringField(body.data, "access_token")
	if !ok {
		return OpenCodeLoginSession{}, errors.New(i18n.T("setup.opencodeLoginIncomplete", nil))
	}
	refreshed := session
	refreshed.AccessToken = accessToken
	if refreshToken, ok := stringField(body.data, "refresh_token"); ok {
		refreshed.RefreshToken = refreshToken
	}
	expiresIn := numberField(body.data, "expires_in", 3600)
	refreshed.ExpiresAt = nowMs() + int64(expiresIn)*1000
	if orgID, ok := stringField(body.data, "org_id"); ok {
		refreshed.OrgID = orgID
	}
	return refreshed, nil
}

// LoginOpenCodeConsole 执行完整设备码登录：申请码、交给 UI、轮询、保存会话。
func LoginOpenCodeConsole(ctx context.Context, options LoginOptions) (OpenCodeLoginSession, error) {
	fetcher := options.Fetcher
	if fetcher == nil {
		fetcher = DefaultFetcher
	}
	device, err := RequestOpenCodeDeviceCode(ctx, options.Server, fetcher)
	if err != nil {
		return OpenCodeLoginSession{}, err
	}
	if options.OnDeviceCode != nil {
		options.OnDeviceCode(device.DeviceCodeInfo)
	}
	session, err := CompleteOpenCodeDeviceSignIn(ctx, device, SignInOptions{
		TimeoutMs: options.TimeoutMs,
		Fetcher:   fetcher,
		Sleep:     options.Sleep,
	})
	if err != nil {
		return OpenCodeLoginSession{}, err
	}
	_ = SaveOpenCodeLogin(session, "")
	return session, nil
}

// writeFileAtomically 先写临时文件再 rename，避免中断时留下半截文件。
// shortcut: 内联 atomicWrite.ts 语义，待 core/util/atomicWrite 落盘后替换。
func writeFileAtomically(filePath, contents string) error {
	abs, err := filepath.Abs(filePath)
	if err != nil {
		abs = filePath
	}
	realPath := abs
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		realPath = resolved
	} else if dir, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		realPath = filepath.Join(dir, filepath.Base(abs))
	}
	var suffix [16]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	tmpPath := realPath + "." + hex.EncodeToString(suffix[:]) + ".tmp"
	var mode os.FileMode
	hasMode := false
	if info, err := os.Stat(realPath); err == nil {
		mode = info.Mode().Perm()
		hasMode = true
	}
	if !hasMode {
		mode = 0o644
	}
	if err := os.WriteFile(tmpPath, []byte(contents), mode); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if hasMode {
		_ = os.Chmod(tmpPath, mode)
	}
	if err := os.Rename(tmpPath, realPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
