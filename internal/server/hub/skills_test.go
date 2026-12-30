// 文件说明：测试技能发现与文件/issue 链接提取工具。
package hub

import (
	"os"
	"path/filepath"
	"testing"
)

// TestListSkills 验证扫描 .tnt/skills 与 .continue/skills 目录并读取说明。
func TestListSkills(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, ".tnt", "skills", "deploy")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Deploy guide\n\n部署步骤"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	list := ListSkills(dir)
	if len(list) != 1 || list[0].Name != "deploy" || list[0].Description != "Deploy guide" {
		t.Fatalf("unexpected skills: %+v", list)
	}
	if got := ListSkills(t.TempDir()); len(got) != 0 {
		t.Fatalf("empty workspace should have no skills, got %+v", got)
	}
}

// TestExtractLinks 验证文件链接与 issue 链接的提取与去重。
func TestExtractLinks(t *testing.T) {
	text := "修改 go/internal/hub/hub.go:42 并查看 README.md，对应 TNT-12 与 TNT-12。"
	files := ExtractFileLinks(text)
	if len(files) != 2 {
		t.Fatalf("file links = %+v", files)
	}
	if files[0]["path"] != "go/internal/hub/hub.go" || files[0]["line"] != "42" {
		t.Fatalf("first link = %+v", files[0])
	}
	issues := ExtractIssueLinks(text)
	if len(issues) != 1 || issues[0] != "TNT-12" {
		t.Fatalf("issue links = %+v", issues)
	}
}
