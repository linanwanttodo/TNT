// 文件说明：实现仓库连接管理接口、访问令牌的 AES-GCM 加密存储，以及评审 PR 与检查运行查询接口。
package main

import (
	"crypto/aes"
	"crypto/cipher"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/server/vcs"
)

// errRepoSecretKey 表示服务端尚未配置用于加密仓库令牌的密钥。
var errRepoSecretKey = errors.New("BAREZEN_SECRET_KEY 未配置")

// repoSecretKey 从环境变量派生 AES-256 密钥，避免直接使用原始口令。
func repoSecretKey() ([]byte, error) {
	secret := strings.TrimSpace(os.Getenv("BAREZEN_SECRET_KEY"))
	if secret == "" {
		return nil, errRepoSecretKey
	}
	sum := sha256.Sum256([]byte("tnt:repo-token:" + secret))
	return sum[:], nil
}

// encryptRepoToken 使用 AES-GCM 加密仓库访问令牌，输出 base64(nonce||ciphertext)。
func encryptRepoToken(token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", nil
	}
	key, err := repoSecretKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := cryptorand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(token), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// decryptRepoToken 解密仓库访问令牌，密钥变化或密文损坏时返回错误。
func decryptRepoToken(cipherText string) (string, error) {
	cipherText = strings.TrimSpace(cipherText)
	if cipherText == "" {
		return "", nil
	}
	key, err := repoSecretKey()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(cipherText)
	if err != nil {
		return "", fmt.Errorf("令牌密文格式无效: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("令牌密文长度不足")
	}
	nonce, data := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, data, nil)
	if err != nil {
		return "", errors.New("令牌解密失败")
	}
	return string(plain), nil
}

// normalizeRepoProvider 规范化提供方名称，空值时默认为 github。
func normalizeRepoProvider(provider string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		return "github"
	}
	return provider
}

// validRepoSegment 校验 owner/name，避免空值或路径分隔符注入。
func validRepoSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	return !strings.ContainsAny(s, "/\\ \t\r\n")
}

// findRepoConnection 按 ID 查找仓库连接记录。
func findRepoConnection(id string) (repoConnection, bool) {
	for _, c := range listRepoConnections() {
		if c.ID == id {
			return c, true
		}
	}
	return repoConnection{}, false
}

// handleRepoConnect 处理 POST /api/repos/connect，保存仓库连接并加密令牌。
func handleRepoConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in struct {
		Provider string `json:"provider"`
		Owner    string `json:"owner"`
		Name     string `json:"name"`
		Token    string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	provider := normalizeRepoProvider(in.Provider)
	if provider != "github" {
		writeErr(w, http.StatusBadRequest, "仅支持 github 仓库连接")
		return
	}
	owner := strings.TrimSpace(in.Owner)
	name := strings.TrimSpace(in.Name)
	if !validRepoSegment(owner) || !validRepoSegment(name) {
		writeErr(w, http.StatusBadRequest, "缺少有效的 owner 或 name")
		return
	}
	token := strings.TrimSpace(in.Token)
	tokenCipher := ""
	if token != "" {
		enc, err := encryptRepoToken(token)
		if err != nil {
			if errors.Is(err, errRepoSecretKey) {
				writeErr(w, http.StatusInternalServerError, "服务端未配置 BAREZEN_SECRET_KEY，无法加密访问令牌")
				return
			}
			writeErr(w, http.StatusInternalServerError, "令牌加密失败")
			return
		}
		tokenCipher = enc
	}
	conn, err := upsertRepoConnection(provider, owner, name, tokenCipher)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存仓库连接失败")
		return
	}
	// 响应只返回视图结构，令牌明文与密文都不会离开服务端。
	writeJSON(w, map[string]any{"ok": true, "repo": conn.view()})
}

// handleRepos 处理 GET /api/repos 列表与 DELETE /api/repos 删除。
func handleRepos(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list := listRepoConnections()
		views := make([]repoConnectionView, 0, len(list))
		for _, c := range list {
			views = append(views, c.view())
		}
		writeJSON(w, map[string]any{"repos": views})
	case http.MethodDelete:
		q := r.URL.Query()
		if id := strings.TrimSpace(q.Get("id")); id != "" {
			if !deleteRepoConnection(id) {
				writeErr(w, http.StatusNotFound, "repo connection not found")
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		provider := normalizeRepoProvider(q.Get("provider"))
		owner := strings.TrimSpace(q.Get("owner"))
		name := strings.TrimSpace(q.Get("name"))
		if owner == "" || name == "" {
			writeErr(w, http.StatusBadRequest, "缺少仓库连接 id 或 owner/name")
			return
		}
		if !deleteRepoConnectionByKey(provider, owner, name) {
			writeErr(w, http.StatusNotFound, "repo connection not found")
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleRepoByID 处理 /api/repos/{id} 的查询与删除。
func handleRepoByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/repos/"), "/")
	if rest == "" || strings.Contains(rest, "/") {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	id, err := url.PathUnescape(rest)
	if err != nil || strings.TrimSpace(id) == "" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		conn, ok := findRepoConnection(id)
		if !ok {
			writeErr(w, http.StatusNotFound, "repo connection not found")
			return
		}
		writeJSON(w, map[string]any{"repo": conn.view()})
	case http.MethodDelete:
		if !deleteRepoConnection(id) {
			writeErr(w, http.StatusNotFound, "repo connection not found")
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// appendReviewReason 将新的失败原因追加到已有原因字符串，使用中文分号分隔。
func appendReviewReason(current, add string) string {
	add = strings.TrimSpace(add)
	if add == "" {
		return current
	}
	if strings.TrimSpace(current) == "" {
		return add
	}
	return current + "；" + add
}

// reviewGitHubConnections 汇总所有仓库连接的 PR 拉取结果及失败原因。
func reviewGitHubConnections() (prs []vcs.PullRequest, available bool, withToken int, reason string) {
	prs = []vcs.PullRequest{}
	for _, c := range listRepoConnections() {
		if c.Provider != "github" || c.TokenCipher == "" {
			continue
		}
		withToken++
		token, err := decryptRepoToken(c.TokenCipher)
		if err != nil {
			reason = appendReviewReason(reason, fmt.Sprintf("%s/%s 令牌无法解密", c.Owner, c.Name))
			continue
		}
		list, err := vcs.FetchPullRequests(token, c.Owner, c.Name)
		if err != nil {
			reason = appendReviewReason(reason, fmt.Sprintf("%s/%s 拉取失败: %v", c.Owner, c.Name, err))
			continue
		}
		available = true
		prs = append(prs, list...)
	}
	return prs, available, withToken, reason
}

// handleReviewPRs 处理 GET /api/review/prs：默认保持数组响应以兼容旧客户端，
// 同时通过响应头标记可用性；?meta=1 时返回带 reason 字段的对象。
func handleReviewPRs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	prs := vcs.PullRequests()
	if prs == nil {
		prs = []vcs.PullRequest{}
	}
	ghPRs, available, withToken, reason := reviewGitHubConnections()
	prs = append(prs, ghPRs...)
	hasToken := withToken > 0
	if !hasToken {
		reason = "没有可用的 GitHub 访问令牌，请先连接带 token 的仓库"
	}
	// 响应头仅使用 ASCII 标记，方便旧客户端或测试判断状态。
	code := "ok"
	if !hasToken {
		code = "no_token"
	} else if !available {
		code = "github_error"
	}
	w.Header().Set("X-TNT-Review-Available", strconv.FormatBool(available))
	w.Header().Set("X-TNT-Review-Flag", code)
	if r.URL.Query().Get("meta") == "1" || r.URL.Query().Get("envelope") == "1" {
		writeJSON(w, map[string]any{
			"prs":       prs,
			"available": available,
			"reason":    reason,
		})
		return
	}
	writeJSON(w, prs)
}

// handleReviewChecks 处理 GET /api/review/checks?pr=N，返回该 PR 对应提交的检查运行。
func handleReviewChecks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	prNum, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("pr")))
	if err != nil || prNum <= 0 {
		writeErr(w, http.StatusBadRequest, "缺少有效的 pr 参数")
		return
	}
	checks := []vcs.CheckRun{}
	withToken := 0
	foundPR := false
	available := false
	reason := ""
	for _, c := range listRepoConnections() {
		if c.Provider != "github" || c.TokenCipher == "" {
			continue
		}
		withToken++
		token, err := decryptRepoToken(c.TokenCipher)
		if err != nil {
			reason = appendReviewReason(reason, fmt.Sprintf("%s/%s 令牌无法解密", c.Owner, c.Name))
			continue
		}
		prs, err := vcs.FetchPullRequests(token, c.Owner, c.Name)
		if err != nil {
			reason = appendReviewReason(reason, fmt.Sprintf("%s/%s 拉取 PR 失败: %v", c.Owner, c.Name, err))
			continue
		}
		sha := ""
		for _, pr := range prs {
			if pr.Number == prNum {
				sha = pr.HeadSHA
				break
			}
		}
		if sha == "" {
			continue
		}
		foundPR = true
		list, err := vcs.FetchCheckRuns(token, c.Owner, c.Name, sha)
		if err != nil {
			reason = appendReviewReason(reason, fmt.Sprintf("%s/%s 拉取检查失败: %v", c.Owner, c.Name, err))
			continue
		}
		available = true
		for i := range list {
			list[i].PR = prNum
			list[i].Repository = c.Owner + "/" + c.Name
		}
		checks = append(checks, list...)
	}
	if withToken == 0 {
		reason = "没有可用的 GitHub 访问令牌，请先连接带 token 的仓库"
	} else if !foundPR && reason == "" {
		reason = fmt.Sprintf("未找到编号为 %d 的开放 PR", prNum)
	}
	writeJSON(w, map[string]any{
		"pr":        prNum,
		"checks":    checks,
		"available": available,
		"reason":    reason,
	})
}
