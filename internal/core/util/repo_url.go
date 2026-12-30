// Git 仓库 URL 归一化：SSH/简写转成小写 HTTPS GitHub URL。
//
// 来源：core/util/repoUrl.ts
package util

import (
	"regexp"
	"strings"
)

var repoUrlSchemePattern = regexp.MustCompile(`(?i)^[a-z]+://`)

// NormalizeRepoURL 把各种 GitHub 仓库地址格式统一为 `https://github.com/owner/repo`。
func NormalizeRepoURL(url string) string {
	if url == "" {
		return ""
	}
	normalized := strings.TrimSpace(url)
	if normalized == "" {
		return ""
	}

	// git@github.com:owner/repo.git -> https://github.com/owner/repo
	if strings.HasPrefix(normalized, "git@github.com:") {
		normalized = strings.Replace(normalized, "git@github.com:", "https://github.com/", 1)
	}

	// ssh://git@github.com/owner/repo.git 与 ssh://git@github.com:owner/repo.git
	if strings.HasPrefix(normalized, "ssh://git@github.com") {
		normalized = strings.Replace(normalized, "ssh://git@github.com/", "https://github.com/", 1)
		normalized = strings.Replace(normalized, "ssh://git@github.com:", "https://github.com/", 1)
	}

	// 简写 owner/repo -> 完整 HTTPS URL；已有 scheme 的真实 URL 不做转换。
	if strings.Contains(normalized, "/") &&
		!repoUrlSchemePattern.MatchString(normalized) &&
		!strings.HasPrefix(normalized, "git@") {
		normalized = "https://github.com/" + normalized
	}

	if strings.HasSuffix(normalized, "/") {
		normalized = normalized[:len(normalized)-1]
	}
	if strings.HasSuffix(normalized, ".git") {
		normalized = normalized[:len(normalized)-4]
	}

	return strings.ToLower(normalized)
}
