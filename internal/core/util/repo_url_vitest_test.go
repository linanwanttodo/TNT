// 仓库 URL 归一化测试：SSH、ssh://、简写、.git 后缀、尾斜杠与大小写。
// 来源：core/util/repoUrl.vitest.ts
package util

import "testing"

func TestNormalizeRepoURL(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"SSH format", "git@github.com:owner/repo.git", "https://github.com/owner/repo"},
		{"SSH without .git", "git@github.com:owner/repo", "https://github.com/owner/repo"},
		{"SSH uppercase", "git@github.com:Owner/Repo.git", "https://github.com/owner/repo"},
		{"ssh:// slash", "ssh://git@github.com/owner/repo.git", "https://github.com/owner/repo"},
		{"ssh:// colon", "ssh://git@github.com:owner/repo.git", "https://github.com/owner/repo"},
		{"ssh:// without .git", "ssh://git@github.com/owner/repo", "https://github.com/owner/repo"},
		{"shorthand", "owner/repo", "https://github.com/owner/repo"},
		{"shorthand uppercase", "Owner/Repo", "https://github.com/owner/repo"},
		{"shorthand punctuation", "owner-name/repo_name", "https://github.com/owner-name/repo_name"},
		{"HTTPS .git", "https://github.com/owner/repo.git", "https://github.com/owner/repo"},
		{"HTTPS trailing slash", "https://github.com/owner/repo/", "https://github.com/owner/repo"},
		{"HTTPS .git and slash", "https://github.com/owner/repo.git/", "https://github.com/owner/repo"},
		{"mixed case HTTPS", "https://github.com/Owner/Repo", "https://github.com/owner/repo"},
		{"all uppercase", "HTTPS://GITHUB.COM/OWNER/REPO", "https://github.com/owner/repo"},
		{"already normalized", "https://github.com/owner/repo", "https://github.com/owner/repo"},
		{"empty", "", ""},
		{"whitespace only", "   ", ""},
		{"trimmed", "  owner/repo  ", "https://github.com/owner/repo"},
		{"gitlab untouched", "https://gitlab.com/owner/repo", "https://gitlab.com/owner/repo"},
		{"gitlab ssh untouched", "ssh://git@gitlab.com/owner/repo.git", "ssh://git@gitlab.com/owner/repo"},
		{"port number", "https://github.com:443/owner/repo", "https://github.com:443/owner/repo"},
		{"complex name", "owner/repo-with-dashes-123", "https://github.com/owner/repo-with-dashes-123"},
		{"query with ://", "owner/repo?redirect=https://example.com", "https://github.com/owner/repo?redirect=https://example.com"},
		{"fragment with ://", "owner/repo#section=https://example.com", "https://github.com/owner/repo#section=https://example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeRepoURL(tc.input); got != tc.want {
				t.Errorf("NormalizeRepoURL(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}
