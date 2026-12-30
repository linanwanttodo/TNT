// 响应式仓库文本测试：仓库信息解析与按宽度在仓库/分支之间取舍。
//
// 来源：extensions/cli/src/ui/hooks/useTUIChatHooks.test.ts
package hooks

import (
	"testing"
)

func withRepoInfoMocks(t *testing.T, isGit bool, remote string, branch *string) {
	t.Helper()
	prevIsGit := repoInfoIsGitRepo
	prevRemote := repoInfoGetGitRemote
	prevBranch := repoInfoGetGitBranch
	repoInfoIsGitRepo = func(cwd ...string) bool { return isGit }
	repoInfoGetGitRemote = func(remoteName ...string) *string {
		if remote == "" {
			return nil
		}
		value := remote
		return &value
	}
	repoInfoGetGitBranch = func(now ...int64) *string { return branch }
	t.Cleanup(func() {
		repoInfoIsGitRepo = prevIsGit
		repoInfoGetGitRemote = prevRemote
		repoInfoGetGitBranch = prevBranch
	})
}

func defaultRepoMocks(t *testing.T) {
	t.Helper()
	branch := "feature/test-branch"
	withRepoInfoMocks(t, true, "https://github.com/testuser/testrepo.git", &branch)
}

func TestGetRepoInfoExtractsInfo(t *testing.T) {
	defaultRepoMocks(t)
	info := GetRepoInfo()
	if info.RepoName != "testuser/testrepo" {
		t.Fatalf("repoName = %q", info.RepoName)
	}
	if info.BranchName != "feature/test-branch" {
		t.Fatalf("branchName = %q", info.BranchName)
	}
	if !info.IsGitRepo {
		t.Fatal("isGitRepo = false, want true")
	}
}

func TestGetRepoInfoHandlesRemoteOverride(t *testing.T) {
	defaultRepoMocks(t)
	info := GetRepoInfo("https://github.com/override/repo.git")
	if info.RepoName != "override/repo" {
		t.Fatalf("repoName = %q", info.RepoName)
	}
	if info.BranchName != "feature/test-branch" {
		t.Fatalf("branchName = %q", info.BranchName)
	}
	if !info.IsGitRepo {
		t.Fatal("isGitRepo = false, want true")
	}
}

func TestGetResponsiveRepoTextCases(t *testing.T) {
	cases := []struct {
		name     string
		setup    func(t *testing.T)
		remote   string
		width    int
		hasWidth bool
		want     string
	}{
		{
			name:     "returns empty when no width provided",
			setup:    func(t *testing.T) { defaultRepoMocks(t) },
			remote:   "",
			hasWidth: false,
			want:     "",
		},
		{
			name:     "returns full text when width allows",
			setup:    func(t *testing.T) { defaultRepoMocks(t) },
			remote:   "",
			width:    100,
			hasWidth: true,
			want:     "testuser/testrepo ⊦feature/test-branch",
		},
		{
			name:     "prefers branch when both fit individually",
			setup:    func(t *testing.T) { defaultRepoMocks(t) },
			remote:   "",
			width:    20,
			hasWidth: true,
			want:     "feature/test-branch",
		},
		{
			name: "falls back to repo when branch doesn't fit",
			setup: func(t *testing.T) {
				branch := "very-long-feature-branch-name-that-wont-fit"
				withRepoInfoMocks(t, true, "https://github.com/testuser/testrepo.git", &branch)
			},
			remote:   "",
			width:    20,
			hasWidth: true,
			want:     "testuser/testrepo",
		},
		{
			name: "returns branch when repo doesn't fit but branch does",
			setup: func(t *testing.T) {
				branch := "main"
				withRepoInfoMocks(t, true, "https://github.com/very-long-repo-name/testrepo.git", &branch)
			},
			remote:   "",
			width:    10,
			hasWidth: true,
			want:     "main",
		},
		{
			name:     "returns empty when nothing fits",
			setup:    func(t *testing.T) { defaultRepoMocks(t) },
			remote:   "",
			width:    5,
			hasWidth: true,
			want:     "",
		},
		{
			name:     "returns empty when width is too small",
			setup:    func(t *testing.T) { defaultRepoMocks(t) },
			remote:   "",
			width:    2,
			hasWidth: true,
			want:     "",
		},
		{
			name: "handles non-git repos",
			setup: func(t *testing.T) {
				withRepoInfoMocks(t, false, "", nil)
			},
			remote:   "https://github.com/user/repo.git",
			width:    50,
			hasWidth: true,
			want:     "user/repo",
		},
		{
			name: "returns empty when repo name too long in non-git scenario",
			setup: func(t *testing.T) {
				withRepoInfoMocks(t, false, "", nil)
			},
			remote:   "https://github.com/very-long-user/repo.git",
			width:    8,
			hasWidth: true,
			want:     "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.setup(t)
			var got string
			if tc.hasWidth {
				got = GetResponsiveRepoText(tc.remote, tc.width)
			} else {
				got = GetResponsiveRepoText(tc.remote)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGetRepoUrlTextHasNoWidth(t *testing.T) {
	defaultRepoMocks(t)
	if got := GetRepoUrlText(); got != "" {
		t.Fatalf("getRepoUrlText = %q, want empty", got)
	}
}
