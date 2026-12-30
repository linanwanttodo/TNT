// GitLab MR 提供者测试：git 参数不经 shell、注释头 SHA/路径不经 shell、remote 名正则转义。
//
// 来源：core/context/providers/GitLabMergeRequestContextProvider.vitest.ts
package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type gitLabTestIDE struct {
	core.IDE
	workspaceDir      string
	subprocessCalled  bool
	subprocessCallErr error
}

func (f *gitLabTestIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{"file://" + f.workspaceDir}, nil
}

func (f *gitLabTestIDE) Subprocess(ctx context.Context, command, cwd string) ([2]string, error) {
	f.subprocessCalled = true
	return [2]string{"", ""}, fmt.Errorf("unused")
}

func (f *gitLabTestIDE) IsWorkspaceRemote(ctx context.Context) (bool, error) {
	return false, nil
}

type gitLabMockTransport struct {
	mu      sync.Mutex
	calls   []*http.Request
	handler func(request *http.Request) string
}

func (m *gitLabMockTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	m.mu.Lock()
	m.calls = append(m.calls, request.Clone(request.Context()))
	m.mu.Unlock()
	body := m.handler(request)
	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", "application/json")
	recorder.WriteHeader(http.StatusOK)
	_, _ = recorder.WriteString(body)
	response := recorder.Result()
	response.Request = request
	return response, nil
}

func (m *gitLabMockTransport) callsFor(suffix string) []*http.Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	var matched []*http.Request
	for _, call := range m.calls {
		if strings.HasSuffix(call.URL.Path, suffix) {
			matched = append(matched, call)
		}
	}
	return matched
}

func runGitTest(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = cwd
	env := append([]string{}, os.Environ()...)
	env = append(env,
		"GIT_AUTHOR_NAME=t",
		"GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t",
		"GIT_COMMITTER_EMAIL=t@example.com",
	)
	command.Env = env
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func setupGitLabRepoTests(t *testing.T) (string, string) {
	t.Helper()
	repo := t.TempDir()
	marker := filepath.Join(repo, "injected")
	runGitTest(t, repo, "init", "-q", "-b", "main", ".")
	if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte("line one\nline two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, repo, "add", "f.txt")
	runGitTest(t, repo, "commit", "-qm", "init")
	runGitTest(t, repo, "remote", "add", "origin", "https://gitlab.example/group/project.git")
	return repo, marker
}

func installGitLabMock(t *testing.T, handler func(request *http.Request) string) *gitLabMockTransport {
	t.Helper()
	transport := &gitLabMockTransport{handler: handler}
	previous := gitLabHTTPClient
	gitLabHTTPClient = &http.Client{Transport: transport}
	t.Cleanup(func() { gitLabHTTPClient = previous })
	return transport
}

func gitLabExtras(repo string) core.ContextProviderExtras {
	return core.ContextProviderExtras{
		FullInput:    "",
		IDE:          &gitLabTestIDE{workspaceDir: repo},
		SelectedCode: []core.RangeInFile{},
	}
}

func makeGitLabMRProvider() *GitLabMergeRequestContextProvider {
	return NewGitLabMergeRequestContextProvider(map[string]any{"token": "t"})
}

func TestGitLabMergeRequestProviderRunsGitWithoutShellWithShellSyntaxInBranchAndRemote(t *testing.T) {
	repo, marker := setupGitLabRepoTests(t)
	branch := "x$(touch${IFS}injected)"
	runGitTest(t, repo, "checkout", "-q", "-b", branch)
	runGitTest(t, repo, "config", "branch."+branch+".remote", "origin")
	runGitTest(t, repo, "config", "branch."+branch+".merge", "refs/heads/"+branch)
	runGitTest(t, repo, "update-ref", "refs/remotes/origin/"+branch, "HEAD")

	transport := installGitLabMock(t, func(request *http.Request) string {
		if strings.HasSuffix(request.URL.Path, "/merge_requests") {
			return `[{"iid":1,"project_id":2,"title":"MR","description":""}]`
		}
		return `[]`
	})

	ide := &gitLabTestIDE{workspaceDir: repo}
	items, err := makeGitLabMRProvider().GetContextItems(context.Background(), "", core.ContextProviderExtras{
		FullInput:    "",
		IDE:          ide,
		SelectedCode: []core.RangeInFile{},
	})
	if err != nil {
		t.Fatalf("GetContextItems error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d: %+v", len(items), items)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("shell injection marker file was created: %s", marker)
	}
	if ide.subprocessCalled {
		t.Fatalf("ide.subprocess must not be called")
	}
	mergeCalls := transport.callsFor("/merge_requests")
	if len(mergeCalls) == 0 {
		t.Fatalf("expected a merge_requests call")
	}
	query := mergeCalls[0].URL.Query()
	if query.Get("source_branch") != branch || query.Get("state") != "opened" {
		t.Fatalf("merge_requests params = %v", query)
	}
}

func TestGitLabMergeRequestProviderPassesCommentHeadShaAndPathToGitShowWithoutShell(t *testing.T) {
	repo, marker := setupGitLabRepoTests(t)
	branch := "feature"
	runGitTest(t, repo, "checkout", "-q", "-b", branch)
	runGitTest(t, repo, "config", "branch."+branch+".remote", "origin")
	runGitTest(t, repo, "config", "branch."+branch+".merge", "refs/heads/"+branch)
	runGitTest(t, repo, "update-ref", "refs/remotes/origin/"+branch, "HEAD")
	sha := runGitTest(t, repo, "rev-parse", "HEAD")
	hostilePath := fmt.Sprintf("f.txt;touch%s", marker)

	installGitLabMock(t, func(request *http.Request) string {
		if strings.HasSuffix(request.URL.Path, "/merge_requests") {
			return `[{"iid":1,"project_id":2,"title":"MR","description":""}]`
		}
		return fmt.Sprintf(`[{"type":"DiffNote","resolvable":true,"body":"look","created_at":"2026-01-01","author":{"name":"a"},"position":{"new_path":%q,"new_line":1,"head_sha":%q}}]`,
			hostilePath, sha+";touch"+marker)
	})

	items, err := makeGitLabMRProvider().GetContextItems(context.Background(), "", gitLabExtras(repo))
	if err != nil {
		t.Fatalf("GetContextItems error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d: %+v", len(items), items)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("shell injection marker file was created: %s", marker)
	}
}

func TestGitLabMergeRequestProviderEscapesRegexMetacharactersInRemoteName(t *testing.T) {
	repo, _ := setupGitLabRepoTests(t)
	branch := "feature"
	runGitTest(t, repo, "checkout", "-q", "-b", branch)
	remote := "origin(x"
	runGitTest(t, repo, "config", "branch."+branch+".remote", remote)
	runGitTest(t, repo, "config", "branch."+branch+".merge", "refs/heads/"+branch)
	runGitTest(t, repo, "remote", "add", remote, "https://gitlab.example/g/p.git")
	runGitTest(t, repo, "update-ref", "refs/remotes/"+remote+"/"+branch, "HEAD")

	transport := installGitLabMock(t, func(request *http.Request) string {
		if strings.HasSuffix(request.URL.Path, "/merge_requests") {
			return `[{"iid":1,"project_id":2,"title":"MR","description":""}]`
		}
		return `[]`
	})

	items, err := makeGitLabMRProvider().GetContextItems(context.Background(), "", gitLabExtras(repo))
	if err != nil {
		t.Fatalf("GetContextItems error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d: %+v", len(items), items)
	}
	mergeCalls := transport.callsFor("/merge_requests")
	if len(mergeCalls) == 0 {
		t.Fatalf("expected a merge_requests call")
	}
	if !strings.Contains(mergeCalls[0].URL.EscapedPath(), "g%2Fp") {
		t.Fatalf("escaped path = %q, expected g%%2Fp", mergeCalls[0].URL.EscapedPath())
	}
}
