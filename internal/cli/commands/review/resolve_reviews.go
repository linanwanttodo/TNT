// 决定跑哪些评审，按一个顺序：CLI 给出的路径（必须是文件路径），
// 然后是本地 .tnt/agents/*.md 与 .tnt/checks/*.md（agents 同名优先）。
// 已没有 hub 可回退，不是路径的名字在这里就被拒绝。
//
// 来源：extensions/cli/src/commands/review/resolveReviews.ts
package review

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ResolvedReview 是一条可运行的评审来源。
type ResolvedReview struct {
	// Name 是展示名。
	Name string `json:"name"`
	// Source 是评审文件路径。
	Source string `json:"source"`
	// SourceType 可解析的来源都是本地文件。
	SourceType string `json:"sourceType"`
}

var windowsPathPattern = regexp.MustCompile(`^[A-Za-z]:[/\\]`)

// ResolveReviews 解析要运行的评审。agentFlags 为空时扫描本地目录。
func ResolveReviews(agentFlags ...string) ([]ResolvedReview, error) {
	if len(agentFlags) > 0 {
		for _, agent := range agentFlags {
			if !IsLocalPath(agent) {
				return nil, errors.New("hub review sources are not available: " + agent + " is not a file path")
			}
		}
		reviews := make([]ResolvedReview, 0, len(agentFlags))
		for _, agent := range agentFlags {
			reviews = append(reviews, ResolvedReview{
				Name:       agentDisplayName(agent),
				Source:     agent,
				SourceType: "local",
			})
		}
		return reviews, nil
	}

	localReviews := resolveFromLocal()
	if len(localReviews) > 0 {
		return localReviews, nil
	}
	return []ResolvedReview{}, nil
}

// resolveFromLocal 扫描 .tnt/agents 与 .tnt/checks；agents 的同名文件优先。
func resolveFromLocal() []ResolvedReview {
	cwd, err := os.Getwd()
	if err != nil {
		return []ResolvedReview{}
	}
	dirs := []string{
		filepath.Join(cwd, ".tnt", "agents"),
		filepath.Join(cwd, ".tnt", "checks"),
	}

	seen := map[string]struct{}{}
	results := make([]ResolvedReview, 0)
	for _, dir := range dirs {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			// 目录读取失败就跳过。
			continue
		}
		for _, entry := range entries {
			file := entry.Name()
			if !strings.HasSuffix(file, ".md") {
				continue
			}
			if _, ok := seen[file]; ok {
				continue
			}
			seen[file] = struct{}{}
			base := strings.TrimSuffix(file, ".md")
			results = append(results, ResolvedReview{
				Name:       strings.NewReplacer("-", " ", "_", " ").Replace(base),
				Source:     filepath.Join(dir, file),
				SourceType: "local",
			})
		}
	}
	return results
}

// IsLocalPath 判断参数是否本地文件路径（含 Windows 盘符路径）。
func IsLocalPath(agent string) bool {
	return strings.HasPrefix(agent, ".") ||
		strings.HasPrefix(agent, "/") ||
		strings.HasPrefix(agent, "~") ||
		strings.HasSuffix(agent, ".md") ||
		strings.HasSuffix(agent, ".yaml") ||
		strings.HasSuffix(agent, ".yml") ||
		windowsPathPattern.MatchString(agent)
}

func agentDisplayName(agent string) string {
	replace := strings.NewReplacer("-", " ", "_", " ")
	if IsLocalPath(agent) {
		base := filepath.Base(agent)
		base = strings.TrimSuffix(base, filepath.Ext(base))
		return replace.Replace(base)
	}
	parts := strings.Split(agent, "/")
	last := agent
	if len(parts) > 0 && parts[len(parts)-1] != "" {
		last = parts[len(parts)-1]
	}
	return replace.Replace(last)
}
