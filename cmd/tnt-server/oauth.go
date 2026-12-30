// 文件说明：实现 CLI/桌面端登录用的 OAuth2 设备授权流程（申请授权码、轮询换令牌、网页确认授权）。
package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	tntstore "github.com/linanwanttodo/TNT/internal/server/store"
)

const (
	// 授权码有效期：10 分钟内需完成确认与令牌兑换。
	oauthDeviceCodeTTL = 10 * time.Minute
	// 用户码字符集，去除容易混淆的 0/O/1/I。
	oauthUserCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	// 用户码长度（不含分隔符）。
	oauthUserCodeLen = 8
)

// oauthDevicePollInterval 是设备轮询令牌的最小间隔，测试可临时调整为 0。
var oauthDevicePollInterval = 5 * time.Second

// registerOAuthRoutes 注册 OAuth2 设备授权相关的公开端点。
func registerOAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/oauth/device/code", protectPublic(handleOAuthDeviceCode))
	mux.HandleFunc("/api/oauth/device/token", protectPublic(handleOAuthDeviceToken))
	mux.HandleFunc("/api/oauth/device/approve", protectPublic(handleOAuthDeviceApprove))
}

// randomOAuthDeviceCode 生成 64 位十六进制的设备码，仅由客户端持有。
func randomOAuthDeviceCode() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("oauth: crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// randomOAuthUserCode 生成形如 ABCD-EFGH 的用户输入码。
func randomOAuthUserCode() string {
	b := make([]byte, oauthUserCodeLen)
	if _, err := rand.Read(b); err != nil {
		panic("oauth: crypto/rand unavailable: " + err.Error())
	}
	raw := make([]byte, oauthUserCodeLen)
	for i := range raw {
		raw[i] = oauthUserCodeAlphabet[int(b[i])%len(oauthUserCodeAlphabet)]
	}
	return string(raw[:4]) + "-" + string(raw[4:])
}

// normalizeOAuthUserCode 将用户输入的用户码统一为大写且去除分隔符的紧凑形式。
func normalizeOAuthUserCode(raw string) string {
	raw = strings.ToUpper(strings.TrimSpace(raw))
	raw = strings.ReplaceAll(raw, "-", "")
	raw = strings.ReplaceAll(raw, " ", "")
	return raw
}

// oauthBaseURL 根据请求推导服务端外部访问地址，用于返回确认授权页面地址。
func oauthBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = strings.TrimPrefix(strings.TrimPrefix(configServerURL, "http://"), "https://")
	}
	return scheme + "://" + host
}

// handleOAuthDeviceCode 处理设备授权申请：创建待确认的授权码并返回用户码与确认地址。
func handleOAuthDeviceCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ClientID   string `json:"client_id"`
		ClientName string `json:"client_name"`
		Scope      string `json:"scope"`
	}
	// 请求体可为空，仅在客户端提供内容时解析。
	if r.ContentLength != 0 {
		if !readJSONBody(w, r, &body, maxJSONBodyBytes, true) {
			return
		}
	}
	db := appDB()
	if db == nil {
		writeErr(w, http.StatusInternalServerError, "store unavailable")
		return
	}
	now := time.Now()
	// 顺手清理已过期的历史授权码。
	_ = db.DeleteExpiredDeviceCodes(now.Unix())
	deviceCode := randomOAuthDeviceCode()
	userCode := randomOAuthUserCode()
	compact := normalizeOAuthUserCode(userCode)
	// 确保用户码在库中唯一，冲突时重新生成。
	for i := 0; i < 5; i++ {
		existing, err := db.GetDeviceCodeByUserCode(compact)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "store error")
			return
		}
		if existing == nil {
			break
		}
		userCode = randomOAuthUserCode()
		compact = normalizeOAuthUserCode(userCode)
	}
	rec := tntstore.DeviceCode{
		DeviceCode: deviceCode,
		UserCode:   compact,
		Status:     "pending",
		ClientID:   strings.TrimSpace(body.ClientID),
		CreatedAt:  now.Unix(),
		ExpiresAt:  now.Add(oauthDeviceCodeTTL).Unix(),
	}
	if err := db.SaveDeviceCode(rec); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to save device code")
		return
	}
	base := oauthBaseURL(r)
	verifyURL := base + "/oauth/device"
	writeJSON(w, map[string]any{
		"device_code":               deviceCode,
		"user_code":                 userCode,
		"verification_uri":          verifyURL,
		"verification_uri_complete": verifyURL + "?user_code=" + userCode,
		"expires_in":                int(oauthDeviceCodeTTL.Seconds()),
		"interval":                  int(oauthDevicePollInterval.Seconds()),
	})
}

// handleOAuthDeviceApprove 处理已登录用户的授权确认：校验邮箱密码后将授权码标记为已批准。
func handleOAuthDeviceApprove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		UserCode string `json:"user_code"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !readJSONBody(w, r, &body, maxJSONBodyBytes, true) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if !validEmail(email) {
		writeErr(w, http.StatusBadRequest, "邮箱格式不正确")
		return
	}
	if !validPassword(body.Password) {
		writeErr(w, http.StatusBadRequest, "密码至少 8 位")
		return
	}
	userCode := normalizeOAuthUserCode(body.UserCode)
	if userCode == "" {
		writeErr(w, http.StatusBadRequest, "缺少用户码")
		return
	}
	db := appDB()
	if db == nil {
		writeErr(w, http.StatusInternalServerError, "store unavailable")
		return
	}
	rec, err := db.GetDeviceCodeByUserCode(userCode)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	now := time.Now()
	if rec == nil {
		writeErr(w, http.StatusBadRequest, "授权码不存在或已过期")
		return
	}
	if rec.ExpiresAt <= now.Unix() {
		// 过期记录直接删除并拒绝确认。
		_ = db.DeleteDeviceCode(rec.DeviceCode)
		writeErr(w, http.StatusBadRequest, "授权码不存在或已过期")
		return
	}
	if rec.Status != "pending" {
		writeErr(w, http.StatusConflict, "该授权码已被使用")
		return
	}
	// 与 /api/auth/login 一致的账号密码校验。
	usersMu.Lock()
	u, ok := users[email]
	if !ok || !u.passwordMatches(body.Password) {
		usersMu.Unlock()
		writeErr(w, http.StatusUnauthorized, "邮箱或密码不正确")
		return
	}
	if u.Disabled {
		usersMu.Unlock()
		writeErr(w, http.StatusForbidden, "该账号已被禁用")
		return
	}
	// 旧哈希登录成功后自动升级为 bcrypt。
	if u.needsPasswordRehash() {
		u.PasswordHash = hashPassword(body.Password)
		u.Password = ""
		_ = saveUsersLocked()
	}
	pub := publicUser(u)
	usersMu.Unlock()
	approved, err := db.ApproveDeviceCode(rec.UserCode, email, now.Unix())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	if !approved {
		writeErr(w, http.StatusConflict, "该授权码已被使用")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "user": pub})
}

// handleOAuthDeviceToken 是 CLI/桌面端的轮询端点，授权通过后签发与登录一致的 Bearer 令牌。
func handleOAuthDeviceToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		DeviceCode string `json:"device_code"`
		GrantType  string `json:"grant_type"`
		ClientID   string `json:"client_id"`
	}
	if !readJSONBody(w, r, &body, maxJSONBodyBytes, true) {
		return
	}
	deviceCode := strings.TrimSpace(body.DeviceCode)
	if deviceCode == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}
	db := appDB()
	if db == nil {
		writeErr(w, http.StatusInternalServerError, "store unavailable")
		return
	}
	rec, err := db.GetDeviceCode(deviceCode)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	now := time.Now()
	// 未找到、已过期或已兑换的授权码统一提示重新发起流程。
	if rec == nil {
		writeErr(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	if rec.ExpiresAt <= now.Unix() {
		_ = db.DeleteDeviceCode(deviceCode)
		writeErr(w, http.StatusBadRequest, "expired_token")
		return
	}
	switch rec.Status {
	case "pending":
		// RFC 8628 slow_down：轮询过快时要求客户端放慢频率。
		if oauthDevicePollInterval > 0 && rec.LastPolledAt > 0 &&
			now.Sub(time.Unix(rec.LastPolledAt, 0)) < oauthDevicePollInterval {
			writeErr(w, http.StatusBadRequest, "slow_down")
			return
		}
		_ = db.TouchDeviceCodePoll(deviceCode, now.Unix())
		writeErr(w, http.StatusBadRequest, "authorization_pending")
		return
	case "denied":
		writeErr(w, http.StatusBadRequest, "access_denied")
		return
	case "approved", "consumed":
		// 只有 approved 状态可以兑换，重复兑换返回已被使用。
	default:
		writeErr(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	usersMu.Lock()
	u, ok := users[rec.Email]
	if !ok || u.Disabled {
		usersMu.Unlock()
		writeErr(w, http.StatusBadRequest, "access_denied")
		return
	}
	pub := publicUser(u)
	usersMu.Unlock()
	consumed, err := db.ConsumeDeviceCode(deviceCode, now.Unix())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	if !consumed {
		writeErr(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	// 签发与 /api/auth/login 相同的内存 Bearer 令牌。
	tok := newToken()
	usersMu.Lock()
	tokens[tok] = rec.Email
	usersMu.Unlock()
	writeJSON(w, map[string]any{
		"access_token": tok,
		"token":        tok,
		"token_type":   "Bearer",
		"user":         pub,
	})
}
