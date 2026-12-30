// 文件说明：实现账号注册、登录、密码重置、邮箱验证、个人信息与用量统计等接口。
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	resetTokenFile  = "resets.json"
	verifyTokenFile = "verify.json"
	resetTokenTTL   = 30 * time.Minute
	verifyTokenTTL  = 24 * time.Hour
	usagePricePerM  = 3.8
)

var errAccountToken = errors.New("invalid or expired token")

type accountToken struct {
	Token     string `json:"token"`
	Email     string `json:"email"`
	ExpiresAt int64  `json:"expiresAt"`
}

var accountTokensMu sync.Mutex

func tokenValid(t accountToken, now time.Time) bool {
	return t.Token != "" && t.Email != "" && t.ExpiresAt > now.Unix()
}

func loadAccountTokens(file string) map[string]accountToken {
	out := map[string]accountToken{}
	b, err := os.ReadFile(dataPath(file))
	if err != nil {
		return out
	}
	var list []accountToken
	if err := json.Unmarshal(b, &list); err != nil {
		var m map[string]accountToken
		if err2 := json.Unmarshal(b, &m); err2 != nil {
			return out
		}
		for tok, rec := range m {
			if rec.Token == "" {
				rec.Token = tok
			}
			if rec.Token != "" {
				out[rec.Token] = rec
			}
		}
		return out
	}
	for _, t := range list {
		if t.Token != "" {
			out[t.Token] = t
		}
	}
	return out
}

func saveAccountTokens(file string, m map[string]accountToken) error {
	list := make([]accountToken, 0, len(m))
	for _, t := range m {
		list = append(list, t)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Email != list[j].Email {
			return list[i].Email < list[j].Email
		}
		return list[i].Token < list[j].Token
	})
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(dataPath(file), append(b, '\n'))
}

func issueAccountToken(file, email string, ttl time.Duration) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return "", errors.New("email required")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(raw)
	now := time.Now()
	accountTokensMu.Lock()
	defer accountTokensMu.Unlock()
	m := loadAccountTokens(file)
	for k, v := range m {
		if !tokenValid(v, now) {
			delete(m, k)
		}
	}
	m[tok] = accountToken{Token: tok, Email: email, ExpiresAt: now.Add(ttl).Unix()}
	if err := saveAccountTokens(file, m); err != nil {
		return "", err
	}
	return tok, nil
}

func consumeAccountToken(file, token string) (accountToken, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return accountToken{}, errAccountToken
	}
	accountTokensMu.Lock()
	defer accountTokensMu.Unlock()
	m := loadAccountTokens(file)
	rec, ok := m[token]
	if !ok {
		return accountToken{}, errAccountToken
	}
	delete(m, token)
	_ = saveAccountTokens(file, m)
	if !tokenValid(rec, time.Now()) {
		return accountToken{}, errAccountToken
	}
	return rec, nil
}

// createResetToken 为指定邮箱签发一个一次性的密码重置令牌。
func createResetToken(email string) (string, error) {
	return issueAccountToken(resetTokenFile, email, resetTokenTTL)
}

// createVerifyToken 为指定邮箱签发一个一次性的邮箱验证令牌。
func createVerifyToken(email string) (string, error) {
	return issueAccountToken(verifyTokenFile, email, verifyTokenTTL)
}

func registerAccountRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/auth/forgot", protectAuth(handleForgotPassword))
	mux.HandleFunc("/api/auth/reset", protectAuth(handleResetPassword))
	mux.HandleFunc("/api/auth/verify-email", protectPublic(handleVerifyEmail))
	mux.HandleFunc("/api/me", handleAccountMe)
	mux.HandleFunc("/api/usage", handleAccountUsage)
	mux.HandleFunc("/api/quota", handleAccountQuota)
}

func handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if !readJSONBody(w, r, &body, maxJSONBodyBytes, true) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if !validEmail(email) {
		writeErr(w, http.StatusBadRequest, "邮箱格式不正确")
		return
	}
	usersMu.Lock()
	_, exists := users[email]
	usersMu.Unlock()
	if exists {
		tok, err := createResetToken(email)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "failed to record reset token")
			return
		}
		sendResetEmail(r, email, tok)
	}
	writeJSON(w, map[string]any{"ok": true})
}

func handleResetPassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Email       string `json:"email"`
		Token       string `json:"token"`
		Password    string `json:"password"`
		NewPassword string `json:"newPassword"`
	}
	if !readJSONBody(w, r, &body, maxJSONBodyBytes, true) {
		return
	}
	if email := strings.TrimSpace(body.Email); email != "" && !validEmail(strings.ToLower(email)) {
		writeErr(w, http.StatusBadRequest, "邮箱格式不正确")
		return
	}
	password := body.Password
	if password == "" {
		password = body.NewPassword
	}
	if !validPassword(password) {
		writeErr(w, http.StatusBadRequest, "密码至少 8 位")
		return
	}
	rec, err := consumeAccountToken(resetTokenFile, body.Token)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid or expired token")
		return
	}
	usersMu.Lock()
	u, ok := users[rec.Email]
	if !ok {
		usersMu.Unlock()
		writeErr(w, http.StatusBadRequest, "invalid or expired token")
		return
	}
	u.PasswordHash = hashPassword(password)
	u.Password = ""
	for tok, addr := range tokens {
		if addr == u.Email {
			delete(tokens, tok)
		}
	}
	err = saveUsersLocked()
	usersMu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to persist users")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func handleVerifyEmail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if !readJSONBody(w, r, &body, maxJSONBodyBytes, true) {
		return
	}
	rec, err := consumeAccountToken(verifyTokenFile, body.Token)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid or expired token")
		return
	}
	usersMu.Lock()
	u, ok := users[rec.Email]
	if !ok {
		usersMu.Unlock()
		writeErr(w, http.StatusBadRequest, "invalid or expired token")
		return
	}
	u.Verified = true
	err = saveUsersLocked()
	var pub map[string]any
	if err == nil {
		pub = publicUser(u)
	}
	usersMu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to persist users")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "verified": true, "user": pub})
}

// handleAccountMe 返回当前用户的基本信息（邮箱、名称、套餐与验证状态）。
func handleAccountMe(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if u.Disabled {
		writeErr(w, http.StatusForbidden, "该账号已被禁用")
		return
	}
	usersMu.Lock()
	pub := publicUser(u)
	usersMu.Unlock()
	out := map[string]any{"user": pub}
	for _, k := range []string{"email", "name", "plan", "verified"} {
		out[k] = pub[k]
	}
	writeJSON(w, out)
}

func handleAccountUsage(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if u.Disabled {
		writeErr(w, http.StatusForbidden, "该账号已被禁用")
		return
	}
	usersMu.Lock()
	ids := append([]string(nil), u.InstallationIDs...)
	usersMu.Unlock()
	writeJSON(w, buildUsageFromTelemetry(ids))
}

func usageCost(tokens int) float64 {
	return math.Round(float64(tokens)/1_000_000*usagePricePerM*100) / 100
}

func buildUsageFromTelemetry(installIDs []string) usageResp {
	var out usageResp
	out.Days = []struct {
		Label  string  `json:"label"`
		Tokens int     `json:"tokens"`
		Cost   float64 `json:"cost"`
	}{}
	out.Models = []struct {
		Name   string  `json:"name"`
		Tokens int     `json:"tokens"`
		Cost   float64 `json:"cost"`
	}{}
	owned := map[string]bool{}
	for _, id := range installIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			owned[id] = true
		}
	}
	if len(owned) == 0 {
		return out
	}

	dayTokens := map[string]int{}
	modelTokens := map[string]int{}

	// 从 SQLite 读取遥测负载；首次打开会自动导入旧 telemetry.jsonl。
	db := appDB()
	if db == nil {
		return out
	}
	payloads, err := db.ListTelemetryPayloads()
	if err != nil {
		return out
	}
	for _, line := range payloads {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// 解析单条遥测批次并过滤归属安装标识。
		var tl telemetryLine
		if err := json.Unmarshal([]byte(line), &tl); err != nil {
			continue
		}
		if !owned[strings.TrimSpace(tl.InstallationID)] {
			continue
		}
		items := tl.Entries
		if len(items) == 0 && (tl.AgentID != "" || tl.ModelID != "" || tl.TokensIn != 0 || tl.TokensOut != 0) {
			items = []telemetryEntry{{
				AgentID: tl.AgentID, ModelID: tl.ModelID,
				Requests: tl.Requests, TokensIn: tl.TokensIn, TokensOut: tl.TokensOut,
			}}
		}
		for _, e := range items {
			// 汇总每日与每模型的令牌数量。
			tokens := int(math.Round(e.TokensIn + e.TokensOut))
			if tokens <= 0 {
				continue
			}
			day := e.Day
			if day == "" {
				day = tl.Day
			}
			day = normKey(day)
			model := normKey(e.ModelID)
			dayTokens[day] += tokens
			modelTokens[model] += tokens
			out.Tokens.Input += int(math.Round(e.TokensIn))
			out.Tokens.Output += int(math.Round(e.TokensOut))
			out.Tokens.Total += tokens
		}
	}

	for day, tok := range dayTokens {
		out.Days = append(out.Days, struct {
			Label  string  `json:"label"`
			Tokens int     `json:"tokens"`
			Cost   float64 `json:"cost"`
		}{day, tok, usageCost(tok)})
	}
	sort.Slice(out.Days, func(i, j int) bool { return out.Days[i].Label < out.Days[j].Label })

	names := make([]string, 0, len(modelTokens))
	for name := range modelTokens {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if modelTokens[names[i]] != modelTokens[names[j]] {
			return modelTokens[names[i]] > modelTokens[names[j]]
		}
		return names[i] < names[j]
	})
	for _, name := range names {
		tok := modelTokens[name]
		out.Models = append(out.Models, struct {
			Name   string  `json:"name"`
			Tokens int     `json:"tokens"`
			Cost   float64 `json:"cost"`
		}{name, tok, usageCost(tok)})
	}
	out.Cost = usageCost(out.Tokens.Total)
	return out
}
