// 文件说明：测试 GitHub PR、检查运行与错误状态响应的解析与字段映射。
package vcs

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestFetchGitHubPullRequests 验证假 GitHub 服务上的 PR 字段映射。
func TestFetchGitHubPullRequests(t *testing.T) {
	var auth string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.URL.Path != "/repos/acme/widget/pulls" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[{"id":9,"number":3,"title":"Fix bug","body":"b","state":"open","html_url":"https://github.com/acme/widget/pull/3","user":{"login":"bob"},"head":{"ref":"fix","sha":"deadbeef"},"base":{"ref":"main"},"draft":true}]`)
	}))
	defer fake.Close()
	t.Setenv("BAREZEN_GITHUB_API", fake.URL)

	prs, err := FetchPullRequests("tok-1", "acme", "widget")
	if err != nil {
		t.Fatalf("FetchPullRequests: %v", err)
	}
	if auth != "Bearer tok-1" {
		t.Fatalf("auth header = %q", auth)
	}
	if len(prs) != 1 {
		t.Fatalf("expected 1 PR, got %+v", prs)
	}
	pr := prs[0]
	if pr.Number != 3 || pr.Title != "Fix bug" || pr.Author != "bob" ||
		pr.Repository != "acme/widget" || pr.HeadSHA != "deadbeef" || !pr.Draft {
		t.Fatalf("unexpected PR mapping: %+v", pr)
	}
}

// TestFetchGitHubCheckRuns 验证检查运行字段映射与空 conclusion 的兼容。
func TestFetchGitHubCheckRuns(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/widget/commits/deadbeef/check-runs" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"total_count":2,"check_runs":[
			{"id":1,"name":"build","status":"completed","conclusion":"failure","html_url":"https://x/1","details_url":"https://x/1/details","app":{"name":"CI"},"output":{"title":"Build failed","summary":"long"}},
			{"id":2,"name":"lint","status":"queued","conclusion":null,"app":{"name":"CI"}}
		]}`)
	}))
	defer fake.Close()
	t.Setenv("BAREZEN_GITHUB_API", fake.URL)

	checks, err := FetchCheckRuns("tok-2", "acme", "widget", "deadbeef")
	if err != nil {
		t.Fatalf("FetchCheckRuns: %v", err)
	}
	if len(checks) != 2 {
		t.Fatalf("expected 2 checks, got %+v", checks)
	}
	if checks[0].Name != "build" || checks[0].Conclusion != "failure" ||
		checks[0].App != "CI" || checks[0].Summary != "Build failed" ||
		checks[0].DetailsURL != "https://x/1/details" {
		t.Fatalf("unexpected check mapping: %+v", checks[0])
	}
	if checks[1].Conclusion != "" || checks[1].Status != "queued" {
		t.Fatalf("unexpected queued check: %+v", checks[1])
	}
}

// TestFetchGitHubErrorStatus 验证非 2xx 响应会返回带状态码的错误。
func TestFetchGitHubErrorStatus(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
	}))
	defer fake.Close()
	t.Setenv("BAREZEN_GITHUB_API", fake.URL)

	if _, err := FetchPullRequests("bad", "acme", "widget"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got %v", err)
	}
}
