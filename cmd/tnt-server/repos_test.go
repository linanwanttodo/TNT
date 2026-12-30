// 文件说明：测试仓库连接令牌加密存储、评审 PR 与检查运行拉取，以及无令牌时的降级标记。
package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestRepoConnectionsEncryptAndList 验证连接可保存、令牌加密落盘、列表不回传令牌、删除生效。
func TestRepoConnectionsEncryptAndList(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_SECRET_KEY", "test-secret-key")
	t.Setenv("BAREZEN_GITHUB_API", "http://127.0.0.1:1")
	mux := newVCSMux()

	const token = "ghp_super_secret_token_123"
	body := `{"provider":"github","owner":"acme","name":"widget","token":"` + token + `"}`
	rec := testRequest(t, mux, http.MethodPost, "/api/repos/connect", body, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("connect status = %d, body %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), token) {
		t.Fatalf("connect response leaked token: %s", rec.Body.String())
	}
	var connected map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &connected); err != nil {
		t.Fatalf("decode connect response: %v", err)
	}
	repoView, _ := connected["repo"].(map[string]any)
	if repoView == nil || repoView["hasToken"] != true {
		t.Fatalf("unexpected repo view: %+v", connected)
	}
	id, _ := repoView["id"].(string)
	if !strings.HasPrefix(id, "repo-") {
		t.Fatalf("unexpected repo id: %q", id)
	}

	// 列表响应同样不能出现令牌明文。
	listRec := testRequest(t, mux, http.MethodGet, "/api/repos", "", "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d", listRec.Code)
	}
	if strings.Contains(listRec.Body.String(), token) {
		t.Fatalf("list response leaked token: %s", listRec.Body.String())
	}
	var listed struct {
		Repos []repoConnectionView `json:"repos"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listed.Repos) != 1 || listed.Repos[0].Owner != "acme" || !listed.Repos[0].HasToken {
		t.Fatalf("unexpected repo list: %+v", listed.Repos)
	}

	// 磁盘上的 repos.json 只能包含密文，不能出现明文令牌。
	raw, err := os.ReadFile(filepath.Join(dir, "repos.json"))
	if err != nil {
		t.Fatalf("read repos.json: %v", err)
	}
	if strings.Contains(string(raw), token) {
		t.Fatalf("repos.json stored plaintext token: %s", string(raw))
	}
	conns := listRepoConnections()
	if len(conns) != 1 || conns[0].TokenCipher == "" {
		t.Fatalf("missing encrypted token: %+v", conns)
	}
	got, err := decryptRepoToken(conns[0].TokenCipher)
	if err != nil || got != token {
		t.Fatalf("decrypt token = %q, %v", got, err)
	}

	// 删除后列表应为空。
	delRec := testRequest(t, mux, http.MethodDelete, "/api/repos/"+id, "", "")
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, body %s", delRec.Code, delRec.Body.String())
	}
	after := testRequest(t, mux, http.MethodGet, "/api/repos", "", "")
	if strings.Contains(after.Body.String(), id) {
		t.Fatalf("deleted repo still listed: %s", after.Body.String())
	}
}

// TestRepoConnectRequiresSecretKey 验证带令牌连接在缺少密钥时会被拒绝。
func TestRepoConnectRequiresSecretKey(t *testing.T) {
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	t.Setenv("BAREZEN_SECRET_KEY", "")
	mux := newVCSMux()
	rec := testRequest(t, mux, http.MethodPost, "/api/repos/connect",
		`{"provider":"github","owner":"acme","name":"widget","token":"ghp_x"}`, "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500, body %s", rec.Code, rec.Body.String())
	}
}

// TestReviewGitHubFake 使用 httptest 假 GitHub 服务验证 PR 与检查运行拉取。
func TestReviewGitHubFake(t *testing.T) {
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	t.Setenv("BAREZEN_SECRET_KEY", "test-secret-key")
	t.Setenv("BAREZEN_REVIEW_PRS", "")
	t.Setenv("BAREZEN_PRS", "")

	const token = "ghp_fake_token"
	var mu sync.Mutex
	var authHeaders []string
	var paths []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/acme/widget/pulls":
			_, _ = io.WriteString(w, `[{
				"id": 101,
				"number": 7,
				"title": "Add feature",
				"body": "PR body",
				"state": "open",
				"html_url": "https://github.com/acme/widget/pull/7",
				"user": {"login": "alice"},
				"head": {"ref": "feature/x", "sha": "abc123456"},
				"base": {"ref": "main"},
				"created_at": "2026-01-01T00:00:00Z",
				"updated_at": "2026-01-02T00:00:00Z"
			}]`)
		case "/repos/acme/widget/commits/abc123456/check-runs":
			_, _ = io.WriteString(w, `{
				"total_count": 2,
				"check_runs": [
					{"id": 1, "name": "build", "status": "completed", "conclusion": "success",
					 "html_url": "https://github.com/acme/widget/runs/1", "app": {"name": "GitHub Actions"}},
					{"id": 2, "name": "test", "status": "in_progress", "conclusion": null,
					 "html_url": "https://github.com/acme/widget/runs/2", "app": {"name": "GitHub Actions"}}
				]
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	t.Setenv("BAREZEN_GITHUB_API", fake.URL)

	mux := newVCSMux()
	connect := testRequest(t, mux, http.MethodPost, "/api/repos/connect",
		`{"provider":"github","owner":"acme","name":"widget","token":"`+token+`"}`, "")
	if connect.Code != http.StatusOK {
		t.Fatalf("connect status = %d, body %s", connect.Code, connect.Body.String())
	}

	prsRec := testRequest(t, mux, http.MethodGet, "/api/review/prs", "", "")
	if prsRec.Code != http.StatusOK {
		t.Fatalf("prs status = %d, body %s", prsRec.Code, prsRec.Body.String())
	}
	if got := prsRec.Header().Get("X-TNT-Review-Available"); got != "true" {
		t.Fatalf("available header = %q, want true", got)
	}
	var prs []map[string]any
	if err := json.Unmarshal(prsRec.Body.Bytes(), &prs); err != nil {
		t.Fatalf("decode prs: %v (%s)", err, prsRec.Body.String())
	}
	if len(prs) != 1 || prs[0]["title"] != "Add feature" || prs[0]["number"] != float64(7) {
		t.Fatalf("unexpected prs: %+v", prs)
	}
	if prs[0]["repository"] != "acme/widget" || prs[0]["headSha"] != "abc123456" {
		t.Fatalf("unexpected pr mapping: %+v", prs[0])
	}

	checksRec := testRequest(t, mux, http.MethodGet, "/api/review/checks?pr=7", "", "")
	if checksRec.Code != http.StatusOK {
		t.Fatalf("checks status = %d, body %s", checksRec.Code, checksRec.Body.String())
	}
	var checksResp struct {
		PR        int              `json:"pr"`
		Checks    []map[string]any `json:"checks"`
		Available bool             `json:"available"`
		Reason    string           `json:"reason"`
	}
	if err := json.Unmarshal(checksRec.Body.Bytes(), &checksResp); err != nil {
		t.Fatalf("decode checks: %v (%s)", err, checksRec.Body.String())
	}
	if checksResp.PR != 7 || !checksResp.Available || len(checksResp.Checks) != 2 {
		t.Fatalf("unexpected checks response: %+v", checksResp)
	}
	if checksResp.Checks[0]["name"] != "build" || checksResp.Checks[0]["conclusion"] != "success" {
		t.Fatalf("unexpected first check: %+v", checksResp.Checks[0])
	}
	if checksResp.Checks[0]["pr"] != float64(7) || checksResp.Checks[0]["repository"] != "acme/widget" {
		t.Fatalf("missing check context: %+v", checksResp.Checks[0])
	}

	// 验证所有 GitHub 请求都携带令牌，且命中了预期的 PR 与 check-runs 路径。
	mu.Lock()
	defer mu.Unlock()
	if len(paths) < 3 {
		t.Fatalf("expected at least 3 GitHub calls, got %v", paths)
	}
	for i, h := range authHeaders {
		if h != "Bearer "+token {
			t.Fatalf("request %d auth = %q, want Bearer token", i, h)
		}
	}
	joined := strings.Join(paths, " ")
	if !strings.Contains(joined, "/repos/acme/widget/pulls") ||
		!strings.Contains(joined, "/repos/acme/widget/commits/abc123456/check-runs") {
		t.Fatalf("unexpected GitHub paths: %v", paths)
	}
}

// TestReviewWithoutTokenFlags 验证未配置令牌时返回空列表并附带原因标记。
func TestReviewWithoutTokenFlags(t *testing.T) {
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	t.Setenv("BAREZEN_SECRET_KEY", "")
	t.Setenv("BAREZEN_REVIEW_PRS", "")
	t.Setenv("BAREZEN_PRS", "")
	t.Setenv("BAREZEN_GITHUB_API", "http://127.0.0.1:1")
	mux := newVCSMux()

	connect := testRequest(t, mux, http.MethodPost, "/api/repos/connect",
		`{"provider":"github","owner":"acme","name":"widget"}`, "")
	if connect.Code != http.StatusOK {
		t.Fatalf("connect status = %d, body %s", connect.Code, connect.Body.String())
	}

	prsRec := testRequest(t, mux, http.MethodGet, "/api/review/prs", "", "")
	var prs []map[string]any
	if err := json.Unmarshal(prsRec.Body.Bytes(), &prs); err != nil {
		t.Fatalf("decode prs: %v", err)
	}
	if prs == nil || len(prs) != 0 {
		t.Fatalf("expected empty pr list, got %s", prsRec.Body.String())
	}
	if prsRec.Header().Get("X-TNT-Review-Flag") != "no_token" {
		t.Fatalf("flag header = %q, want no_token", prsRec.Header().Get("X-TNT-Review-Flag"))
	}

	metaRec := testRequest(t, mux, http.MethodGet, "/api/review/prs?meta=1", "", "")
	if strings.TrimSpace(metaRec.Body.String()) == "" {
		t.Fatalf("empty meta response")
	}
	var meta struct {
		PRs       []map[string]any `json:"prs"`
		Available bool             `json:"available"`
		Reason    string           `json:"reason"`
	}
	if err := json.Unmarshal(metaRec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode meta: %v", err)
	}
	if meta.Available || len(meta.PRs) != 0 || strings.TrimSpace(meta.Reason) == "" {
		t.Fatalf("unexpected meta response: %+v", meta)
	}

	checksRec := testRequest(t, mux, http.MethodGet, "/api/review/checks?pr=7", "", "")
	var checksResp struct {
		Checks    []map[string]any `json:"checks"`
		Available bool             `json:"available"`
		Reason    string           `json:"reason"`
	}
	if err := json.Unmarshal(checksRec.Body.Bytes(), &checksResp); err != nil {
		t.Fatalf("decode checks: %v (%s)", err, checksRec.Body.String())
	}
	if checksResp.Available || len(checksResp.Checks) != 0 || strings.TrimSpace(checksResp.Reason) == "" {
		t.Fatalf("unexpected checks response: %+v", checksResp)
	}

	// 缺少 pr 参数应返回 400。
	bad := testRequest(t, mux, http.MethodGet, "/api/review/checks", "", "")
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("missing pr status = %d, want 400", bad.Code)
	}
}
