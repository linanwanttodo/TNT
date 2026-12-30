// 文件说明：测试 VCS 状态、差异及评审 PR 三类 HTTP 接口的行为。
package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// newVCSMux 构造仅注册了 VCS 路由的测试多路复用器。
func newVCSMux() *http.ServeMux {
	mux := http.NewServeMux()
	registerVCSRoutes(mux)
	return mux
}

// getJSON 发起 GET 请求并校验状态码与 JSON 响应格式，返回解析后的对象。
func getJSON(t *testing.T, mux *http.ServeMux, target string) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, body %s", target, rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("GET %s content-type = %q", target, ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET %s invalid json: %v (%s)", target, err, rec.Body.String())
	}
	return body
}

// TestVCSStatusEndpoint 验证非仓库和仓库两种场景下的状态接口，以及差异接口的输出。
func TestVCSStatusEndpoint(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_WORKSPACE", dir)
	mux := newVCSMux()

	// 非 Git 仓库工作区仍应返回 200，且文件列表为空。
	body := getJSON(t, mux, "/api/vcs/status")
	if isRepo, _ := body["isRepo"].(bool); isRepo {
		t.Fatalf("expected isRepo=false, got %+v", body)
	}
	if files, ok := body["files"].([]any); !ok || len(files) != 0 {
		t.Fatalf("expected empty files array, got %+v", body["files"])
	}

	// 初始化 Git 仓库并提交初始文件，然后修改文件以产生变更。
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test User"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "main.go"}, {"commit", "-q", "-m", "init"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 再次查询状态应识别为仓库，并列出被修改的文件及其差异。
	body = getJSON(t, mux, "/api/vcs/status")
	if isRepo, _ := body["isRepo"].(bool); !isRepo {
		t.Fatalf("expected isRepo=true, got %+v", body)
	}
	files, _ := body["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("expected one changed file, got %+v", body["files"])
	}
	diffBody := getJSON(t, mux, "/api/vcs/diff?path=main.go")
	if diff, _ := diffBody["diff"].(string); diff == "" {
		t.Fatalf("expected non-empty diff, got %+v", diffBody)
	}
}

// TestReviewPRsEndpoint 验证评审 PR 接口在无配置时返回空数组、有配置时透传数据。
func TestReviewPRsEndpoint(t *testing.T) {
	// 清空环境变量后应得到空数组而不是 null。
	t.Setenv("BAREZEN_REVIEW_PRS", "")
	t.Setenv("BAREZEN_PRS", "")
	mux := newVCSMux()

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/review/prs", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status=%d content-type=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	var empty []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil {
		t.Fatalf("invalid json: %v (%s)", err, rec.Body.String())
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected empty array, got %s", rec.Body.String())
	}

	// 设置环境变量后接口应返回其中定义的 PR 数据。
	t.Setenv("BAREZEN_REVIEW_PRS", `[{"number":7,"title":"Review tab","state":"open"}]`)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/review/prs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var prs []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &prs); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(prs) != 1 || prs[0]["title"] != "Review tab" {
		t.Fatalf("unexpected prs: %+v", prs)
	}
}
