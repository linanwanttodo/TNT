// 文件说明：提供 Web 前端静态资源托管及单页应用回退处理。
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var configServerURL = "http://127.0.0.1:8787"

type userRecord struct {
	Email           string   `json:"email"`
	Name            string   `json:"name"`
	Password        string   `json:"-"`
	PasswordHash    string   `json:"passwordHash,omitempty"`
	Plan            string   `json:"plan"`
	Disabled        bool     `json:"disabled"`
	Verified        bool     `json:"verified"`
	InstallationIDs []string `json:"installationIds,omitempty"`
	CreatedAt       int64    `json:"createdAt"`
}

func publicUser(u *userRecord) map[string]any {
	return map[string]any{
		"email":     u.Email,
		"name":      u.Name,
		"plan":      u.Plan,
		"disabled":  u.Disabled,
		"verified":  u.Verified,
		"createdAt": u.CreatedAt,
	}
}

type usageResp struct {
	Tokens struct {
		Total     int `json:"total"`
		Input     int `json:"input"`
		Output    int `json:"output"`
		CacheRead int `json:"cacheRead"`
	} `json:"tokens"`
	Cost float64 `json:"cost"`
	Days []struct {
		Label  string  `json:"label"`
		Tokens int     `json:"tokens"`
		Cost   float64 `json:"cost"`
	} `json:"days"`
	Models []struct {
		Name   string  `json:"name"`
		Tokens int     `json:"tokens"`
		Cost   float64 `json:"cost"`
	} `json:"models"`
}

var (
	usersMu sync.Mutex
	users   = map[string]*userRecord{}
	tokens  = map[string]string{} // token -> email
)

func newToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": msg})
}

func bearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// tokenEmail 根据账号存储解析有效令牌对应的邮箱。
func tokenEmail(tok string) (string, bool) {
	if tok == "" {
		return "", false
	}
	usersMu.Lock()
	defer usersMu.Unlock()
	email, ok := tokens[tok]
	if !ok || users[email] == nil {
		return "", false
	}
	return email, true
}

func requireAuthEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("BAREZEN_REQUIRE_AUTH"))) {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}

func currentUser(r *http.Request) *userRecord {
	email, ok := tokenEmail(bearerToken(r))
	if !ok {
		return nil
	}
	usersMu.Lock()
	defer usersMu.Unlock()
	return users[email]
}

func requestToken(r *http.Request) string {
	if tok := bearerToken(r); tok != "" {
		return tok
	}
	var body struct{ Token string }
	if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
		return strings.TrimSpace(body.Token)
	}
	return ""
}

// authorizeWS 校验 /ws 连接凭据：若提供令牌（查询参数或 Bearer 请求头）则必须有效，
// 仅在未设置 BAREZEN_REQUIRE_AUTH 时允许缺少令牌。
func authorizeWS(r *http.Request) (string, bool) {
	tok := strings.TrimSpace(r.URL.Query().Get("token"))
	if tok == "" {
		tok = bearerToken(r)
	}
	if tok != "" {
		email, ok := tokenEmail(tok)
		if !ok {
			return "", false
		}
		usersMu.Lock()
		u := users[email]
		usersMu.Unlock()
		if u == nil || u.Disabled {
			return "", false
		}
		return email, true
	}
	if requireAuthEnabled() {
		return "", false
	}
	return "", true
}

func registerAPIRoutes(mux *http.ServeMux) {
	loadUsersFromDisk()
	mux.HandleFunc("/api/devices/register", handleDeviceRegister)
	// 注册会话搜索接口 GET /api/search。
	registerSearchRoutes(mux)
	// 注册会话导出与导入接口。
	registerSessionExportRoutes(mux)
	mux.HandleFunc("/api/auth/register", protectAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "method not allowed")
			return
		}
		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			Name     string `json:"name"`
		}
		if !readJSONBody(w, r, &body, maxJSONBodyBytes, true) {
			return
		}
		body.Email = strings.ToLower(strings.TrimSpace(body.Email))
		if !validEmail(body.Email) {
			writeErr(w, 400, "邮箱格式不正确")
			return
		}
		if !validPassword(body.Password) {
			writeErr(w, 400, "密码至少 8 位")
			return
		}
		usersMu.Lock()
		if _, exists := users[body.Email]; exists {
			usersMu.Unlock()
			writeErr(w, 409, "该邮箱已注册")
			return
		}
		name := strings.TrimSpace(body.Name)
		if name == "" {
			name = strings.Split(body.Email, "@")[0]
		}
		u := &userRecord{
			Email:        body.Email,
			Name:         name,
			PasswordHash: hashPassword(body.Password),
			Plan:         "Free",
			CreatedAt:    time.Now().Unix(),
		}
		users[body.Email] = u
		if err := saveUsersLocked(); err != nil {
			log.Println("persist users:", err)
		}
		tok := newToken()
		tokens[tok] = body.Email
		usersMu.Unlock()
		if verifyTok, err := createVerifyToken(body.Email); err != nil {
			log.Println("persist verify token:", err)
		} else {
			sendVerificationEmail(r, body.Email, verifyTok)
		}
		writeJSON(w, map[string]any{"token": tok, "user": publicUser(u)})
	}))
	mux.HandleFunc("/api/auth/login", protectAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "method not allowed")
			return
		}
		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if !readJSONBody(w, r, &body, maxJSONBodyBytes, true) {
			return
		}
		email := strings.ToLower(strings.TrimSpace(body.Email))
		if !validEmail(email) {
			writeErr(w, 400, "邮箱格式不正确")
			return
		}
		if !validPassword(body.Password) {
			writeErr(w, 400, "密码至少 8 位")
			return
		}
		usersMu.Lock()
		u, ok := users[email]
		if !ok || !u.passwordMatches(body.Password) {
			usersMu.Unlock()
			writeErr(w, 401, "邮箱或密码不正确")
			return
		}
		if u.Disabled {
			usersMu.Unlock()
			writeErr(w, 403, "该账号已被禁用")
			return
		}
		// 旧 SHA-256 哈希在成功登录后自动升级为 bcrypt。
		if u.needsPasswordRehash() {
			u.PasswordHash = hashPassword(body.Password)
			u.Password = ""
			_ = saveUsersLocked()
		}
		tok := newToken()
		tokens[tok] = email
		usersMu.Unlock()
		writeJSON(w, map[string]any{"token": tok, "user": publicUser(u)})
	}))
	mux.HandleFunc("/api/auth/logout", protectPublic(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "method not allowed")
			return
		}
		tok := requestToken(r)
		if tok == "" {
			writeErr(w, 401, "unauthorized")
			return
		}
		usersMu.Lock()
		_, ok := tokens[tok]
		delete(tokens, tok)
		usersMu.Unlock()
		if !ok {
			writeErr(w, 401, "unauthorized")
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/auth/refresh", protectPublic(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "method not allowed")
			return
		}
		tok := requestToken(r)
		if tok == "" {
			writeErr(w, 401, "unauthorized")
			return
		}
		usersMu.Lock()
		email, ok := tokens[tok]
		u := users[email]
		if !ok || u == nil || u.Disabled {
			usersMu.Unlock()
			writeErr(w, 401, "unauthorized")
			return
		}
		next := newToken()
		delete(tokens, tok)
		tokens[next] = email
		usersMu.Unlock()
		writeJSON(w, map[string]any{"token": next, "user": publicUser(u)})
	}))
}

// serveWebApp 在 / 提供落地页并托管 React 应用
// (login / register / dashboard) under /app/.
func serveWebApp(mux *http.ServeMux) {
	var dir string
	for _, c := range []string{
		filepath.Join("go", "webapp", "dist"),
		filepath.Join("webapp", "dist"),
		filepath.Join("..", "webapp", "dist"),
	} {
		if _, err := os.Stat(filepath.Join(c, "site", "index.html")); err == nil {
			dir = c
			break
		}
	}
	if dir == "" {
		return
	}
	siteDir := filepath.Join(dir, "site")

	mux.HandleFunc("/app/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login.html", http.StatusFound)
	})

	// 设备授权确认页：设备码接口返回的 verification_uri 指向这里。
	mux.HandleFunc("/oauth/device", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		http.ServeFile(w, r, filepath.Join(siteDir, "device.html"))
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/ws") ||
			strings.HasPrefix(r.URL.Path, "/link-pair") || r.URL.Path == "/health" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		rel := strings.TrimPrefix(r.URL.Path, "/")
		if rel == "" {
			http.ServeFile(w, r, filepath.Join(siteDir, "index.html"))
			return
		}
		p := filepath.Join(siteDir, filepath.Clean("/"+rel))
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			http.ServeFile(w, r, p)
			return
		}
		http.ServeFile(w, r, filepath.Join(siteDir, "index.html"))
	})
}
