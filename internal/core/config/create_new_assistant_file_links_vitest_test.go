// assistant 脚手架文档链接检查。
//
// 来源：core/config/createNewAssistantFileLinks.vitest.ts
package config

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

var scaffoldLinkPattern = regexp.MustCompile(`github\.com/linanwanttodo/TNT/(?:tree|blob)/main/([^` + "`" + `\s"']+)`)

func TestAssistantScaffoldDocumentationLinks(t *testing.T) {
	source, err := os.ReadFile("create_new_assistant_file.go")
	if err != nil {
		t.Fatalf("read scaffold source: %v", err)
	}
	seen := map[string]bool{}
	links := []string{}
	for _, match := range scaffoldLinkPattern.FindAllStringSubmatch(string(source), -1) {
		if !seen[match[1]] {
			seen[match[1]] = true
			links = append(links, match[1])
		}
	}
	// 没有下限时，坏正则也会“通过”。
	if len(links) < 2 {
		t.Fatalf("scaffold links = %v, want at least 2", links)
	}
	expected := map[string]bool{
		"docs/reference.mdx":  true,
		"docs/cli/models.mdx": true,
	}
	for _, link := range links {
		if !expected[link] {
			t.Fatalf("unexpected scaffold link %q", link)
		}
	}
	// tnt-go 仓库当前没有 docs/ 目录（文档在 TS 原仓库）；存在时校验链接真实可打开。
	repoRoot := filepath.Join("..", "..", "..", "..")
	if info, err := os.Stat(filepath.Join(repoRoot, "docs")); err == nil && info.IsDir() {
		for _, link := range links {
			if _, err := os.Stat(filepath.Join(repoRoot, link)); err != nil {
				t.Fatalf("scaffold link %q does not exist in repository: %v", link, err)
			}
		}
	} else {
		t.Log("docs/ 不在 tnt-go 仓库中，跳过文档路径存在性校验")
	}
}
