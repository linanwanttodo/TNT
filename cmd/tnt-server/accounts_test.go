// 文件说明：测试账号密码哈希、重置令牌过期、邮箱验证、用量统计与管理接口集成流程。
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// seedTestUser 创建并登记一个测试用户，返回其账号记录。
func seedTestUser(email, password string) *userRecord {
	usersMu.Lock()
	defer usersMu.Unlock()
	u := &userRecord{
		Email:        email,
		Name:         strings.Split(email, "@")[0],
		PasswordHash: hashPassword(password),
		Plan:         "Free",
		CreatedAt:    time.Now().Unix(),
	}
	users[email] = u
	return u
}

// dropTestUser 移除测试用户及其关联的全部会话令牌。
func dropTestUser(email string) {
	usersMu.Lock()
	defer usersMu.Unlock()
	delete(users, email)
	for tok, addr := range tokens {
		if addr == email {
			delete(tokens, tok)
		}
	}
}

// TestPasswordHashing 验证 bcrypt 哈希带随机盐、非明文且能正确校验；旧 SHA-256 哈希仍可登录。
func TestPasswordHashing(t *testing.T) {
	const password = "s3cret-pass"
	h := hashPassword(password)
	if h == password {
		t.Fatalf("password hash must not equal plaintext")
	}
	if !strings.HasPrefix(h, "$2") {
		t.Fatalf("expected bcrypt hash, got %q", h)
	}
	// bcrypt 每次生成不同盐值，因此同一密码的两次哈希应不同。
	if h == hashPassword(password) {
		t.Fatalf("bcrypt hash should be salted and differ each time")
	}
	u := &userRecord{PasswordHash: h}
	if !u.passwordMatches(password) {
		t.Fatalf("passwordMatches rejected the correct password")
	}
	if u.passwordMatches("wrong-password") {
		t.Fatalf("passwordMatches accepted a wrong password")
	}
	// 旧 SHA-256 哈希仍应通过校验，并标记为需要升级。
	legacy := &userRecord{PasswordHash: legacyPasswordHash(password)}
	if !legacy.passwordMatches(password) {
		t.Fatalf("legacy password hash rejected the correct password")
	}
	if !legacy.needsPasswordRehash() {
		t.Fatalf("legacy hash should be flagged for rehash")
	}
	if u.needsPasswordRehash() {
		t.Fatalf("bcrypt hash should not need rehash")
	}
}

// TestResetTokenExpiry 验证过期重置令牌被拒绝、有效令牌可修改密码且一次性失效。
func TestResetTokenExpiry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	email := "reset-expiry@example.com"
	seedTestUser(email, "oldpass123")
	defer dropTestUser(email)

	expired, err := issueAccountToken(resetTokenFile, email, -time.Minute)
	if err != nil {
		t.Fatalf("issue expired token: %v", err)
	}
	body := fmt.Sprintf(`{"token":%q,"password":"newpass123"}`, expired)
	if rec := testRequest(t, http.HandlerFunc(handleResetPassword), http.MethodPost, "/api/auth/reset", body, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expired reset token status = %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
	usersMu.Lock()
	stillOld := users[email].passwordMatches("oldpass123")
	usersMu.Unlock()
	if !stillOld {
		t.Fatalf("expired reset token changed the password")
	}

	// 磁盘上已过期的令牌同样必须被拒绝。
	past := accountToken{Token: "expired-token", Email: email, ExpiresAt: time.Now().Add(-time.Hour).Unix()}
	if err := saveAccountTokens(resetTokenFile, map[string]accountToken{past.Token: past}); err != nil {
		t.Fatalf("save past token: %v", err)
	}
	body = `{"token":"expired-token","password":"newpass123"}`
	if rec := testRequest(t, http.HandlerFunc(handleResetPassword), http.MethodPost, "/api/auth/reset", body, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("stored expired token status = %d, want 400", rec.Code)
	}

	// 通过忘记密码流程签发的有效令牌应能成功修改密码一次。
	if rec := testRequest(t, http.HandlerFunc(handleForgotPassword), http.MethodPost, "/api/auth/forgot", fmt.Sprintf(`{"email":%q}`, email), ""); rec.Code != http.StatusOK {
		t.Fatalf("forgot status = %d (%s)", rec.Code, rec.Body.String())
	}
	raw, err := os.ReadFile(filepath.Join(dir, resetTokenFile))
	if err != nil {
		t.Fatalf("read resets.json: %v", err)
	}
	var list []accountToken
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("decode resets.json: %v", err)
	}
	var valid accountToken
	for _, tok := range list {
		if tok.Email == email && tokenValid(tok, time.Now()) {
			valid = tok
			break
		}
	}
	if valid.Token == "" {
		t.Fatalf("forgot did not record a reset token: %s", raw)
	}
	body = fmt.Sprintf(`{"token":%q,"password":"newpass123"}`, valid.Token)
	if rec := testRequest(t, http.HandlerFunc(handleResetPassword), http.MethodPost, "/api/auth/reset", body, ""); rec.Code != http.StatusOK {
		t.Fatalf("valid reset status = %d (%s)", rec.Code, rec.Body.String())
	}
	usersMu.Lock()
	u := users[email]
	okNew := u.passwordMatches("newpass123")
	okOld := u.passwordMatches("oldpass123")
	usersMu.Unlock()
	if !okNew || okOld {
		t.Fatalf("password was not updated: new=%v old=%v", okNew, okOld)
	}
	if rec := testRequest(t, http.HandlerFunc(handleResetPassword), http.MethodPost, "/api/auth/reset", body, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("reused reset token status = %d, want 400", rec.Code)
	}
}

// TestVerifyEmailFlow 验证邮箱验证令牌的签发、使用、防重放以及 /api/me 返回已认证状态。
func TestVerifyEmailFlow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	email := "verify@example.com"
	seedTestUser(email, "pass1234")
	defer dropTestUser(email)

	tok, err := createVerifyToken(email)
	if err != nil {
		t.Fatalf("create verify token: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, verifyTokenFile))
	if err != nil {
		t.Fatalf("read verify.json: %v", err)
	}
	if !strings.Contains(string(raw), tok) {
		t.Fatalf("verify.json does not contain issued token: %s", raw)
	}
	rec := testRequest(t, http.HandlerFunc(handleVerifyEmail), http.MethodPost, "/api/auth/verify-email", fmt.Sprintf(`{"token":%q}`, tok), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("verify status = %d (%s)", rec.Code, rec.Body.String())
	}
	usersMu.Lock()
	verified := users[email].Verified
	usersMu.Unlock()
	if !verified {
		t.Fatalf("user was not marked verified")
	}
	if rec := testRequest(t, http.HandlerFunc(handleVerifyEmail), http.MethodPost, "/api/auth/verify-email", fmt.Sprintf(`{"token":%q}`, tok), ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("reused verify token status = %d, want 400", rec.Code)
	}

	usersMu.Lock()
	sess := "sess-" + email
	tokens[sess] = email
	usersMu.Unlock()
	me := testRequest(t, http.HandlerFunc(handleAccountMe), http.MethodGet, "/api/me", "", sess)
	if me.Code != http.StatusOK {
		t.Fatalf("/api/me status = %d (%s)", me.Code, me.Body.String())
	}
	var meBody map[string]any
	if err := json.Unmarshal(me.Body.Bytes(), &meBody); err != nil {
		t.Fatalf("decode /api/me: %v", err)
	}
	if meBody["email"] != email || meBody["verified"] != true || meBody["plan"] != "Free" {
		t.Fatalf("unexpected /api/me response: %#v", meBody)
	}
	if _, ok := meBody["name"].(string); !ok {
		t.Fatalf("/api/me missing name: %#v", meBody)
	}
}

// TestUsageFromTelemetry 验证从遥测记录聚合 token 用量、按日统计、模型排行与费用计算。
func TestUsageFromTelemetry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	// 写入两条遥测记录：仅统计指定安装标识的条目。
	lines := strings.Join([]string{
		`{"installationId":"inst-a","entries":[{"modelId":"m1","tokensIn":600000,"tokensOut":400000,"day":"2026-12-25"},{"modelId":"m2","tokensIn":100000,"tokensOut":50000,"day":"2026-12-26"}]}`,
		`{"installationId":"inst-b","entries":[{"modelId":"m1","tokensIn":1000000,"tokensOut":1000000,"day":"2026-12-25"}]}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "telemetry.jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatalf("write telemetry: %v", err)
	}

	got := buildUsageFromTelemetry([]string{"inst-a"})
	if got.Tokens.Total != 1150000 || got.Tokens.Input != 700000 || got.Tokens.Output != 450000 {
		t.Fatalf("tokens = %+v, want total=1150000 input=700000 output=450000", got.Tokens)
	}
	if len(got.Days) != 2 || got.Days[0].Label != "2026-12-25" || got.Days[0].Tokens != 1000000 || got.Days[1].Label != "2026-12-26" || got.Days[1].Tokens != 150000 {
		t.Fatalf("days = %+v", got.Days)
	}
	if len(got.Models) != 2 || got.Models[0].Name != "m1" || got.Models[0].Tokens != 1000000 {
		t.Fatalf("models = %+v", got.Models)
	}
	if got.Cost != 4.37 {
		t.Fatalf("cost = %v, want 4.37", got.Cost)
	}

	empty := buildUsageFromTelemetry(nil)
	if empty.Days == nil || len(empty.Days) != 0 || empty.Models == nil || len(empty.Models) != 0 || empty.Tokens.Total != 0 || empty.Cost != 0 {
		t.Fatalf("empty usage = %+v", empty)
	}
}

// TestAccountRoutesIntegration 串联测试注册、忘记密码、重置、登录以及旧会话失效的完整账号流程。
func TestAccountRoutesIntegration(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	email := "integration@example.com"
	defer dropTestUser(email)

	// 注册 API 与账号路由并构造测试处理器。
	mux := http.NewServeMux()
	registerAPIRoutes(mux)
	registerAccountRoutes(mux)
	h := http.HandlerFunc(mux.ServeHTTP)

	// 注册账号并确认返回令牌且生成邮箱验证记录。
	reg := testRequest(t, h, http.MethodPost, "/api/auth/register", fmt.Sprintf(`{"email":%q,"password":"oldpass123"}`, email), "")
	if reg.Code != http.StatusOK {
		t.Fatalf("register status = %d (%s)", reg.Code, reg.Body.String())
	}
	var regBody map[string]any
	if err := json.Unmarshal(reg.Body.Bytes(), &regBody); err != nil {
		t.Fatalf("decode register: %v", err)
	}
	authTok, _ := regBody["token"].(string)
	if authTok == "" {
		t.Fatalf("register did not return a token")
	}
	if _, err := os.Stat(filepath.Join(dir, verifyTokenFile)); err != nil {
		t.Fatalf("register did not create verify.json: %v", err)
	}
	// 申请重置令牌并用新密码完成重置，随后用新密码登录。
	if rec := testRequest(t, h, http.MethodPost, "/api/auth/forgot", fmt.Sprintf(`{"email":%q}`, email), ""); rec.Code != http.StatusOK {
		t.Fatalf("forgot status = %d (%s)", rec.Code, rec.Body.String())
	}
	raw, err := os.ReadFile(filepath.Join(dir, resetTokenFile))
	if err != nil {
		t.Fatalf("read resets.json: %v", err)
	}
	var resets []accountToken
	if err := json.Unmarshal(raw, &resets); err != nil || len(resets) == 0 {
		t.Fatalf("resets.json = %s (err %v)", raw, err)
	}
	if rec := testRequest(t, h, http.MethodPost, "/api/auth/reset", fmt.Sprintf(`{"token":%q,"password":"newpass123"}`, resets[0].Token), ""); rec.Code != http.StatusOK {
		t.Fatalf("reset status = %d (%s)", rec.Code, rec.Body.String())
	}
	login := testRequest(t, h, http.MethodPost, "/api/auth/login", fmt.Sprintf(`{"email":%q,"password":"newpass123"}`, email), "")
	if login.Code != http.StatusOK {
		t.Fatalf("login with new password status = %d (%s)", login.Code, login.Body.String())
	}
	// 重置密码后旧会话令牌应失效。
	if rec := testRequest(t, h, http.MethodGet, "/api/me", "", authTok); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old session status after reset = %d, want 401", rec.Code)
	}
	var loginBody map[string]any
	if err := json.Unmarshal(login.Body.Bytes(), &loginBody); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	newTok, _ := loginBody["token"].(string)
	me := testRequest(t, h, http.MethodGet, "/api/me", "", newTok)
	if me.Code != http.StatusOK {
		t.Fatalf("/api/me status = %d (%s)", me.Code, me.Body.String())
	}
	// 新令牌可访问个人信息与用量接口，且用量列表为空的非 nil 列表。
	usage := testRequest(t, h, http.MethodGet, "/api/usage", "", newTok)
	if usage.Code != http.StatusOK {
		t.Fatalf("/api/usage status = %d (%s)", usage.Code, usage.Body.String())
	}
	var usageBody usageResp
	if err := json.Unmarshal(usage.Body.Bytes(), &usageBody); err != nil {
		t.Fatalf("decode usage: %v", err)
	}
	if usageBody.Days == nil || len(usageBody.Days) != 0 {
		t.Fatalf("usage days = %#v, want empty list", usageBody.Days)
	}
}
