// agent 文件从磁盘读取的集成测试：模型名、规则与工具解析、hub slug 拒绝、缺失文件报错。
// 来源：extensions/cli/src/services/AgentFileService.localFile.test.ts
package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func writeLocalAgentFile(t *testing.T, dir, name, frontmatter string) string {
	t.Helper()
	file := filepath.Join(dir, name)
	content := "---\n" + frontmatter + "\n---\nReview the diff.\n"
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("write agent file: %v", err)
	}
	return file
}

func TestAgentFilesReadFromDisk(t *testing.T) {
	dir := t.TempDir()

	t.Run("keeps the model an agent file names, without fetching a package", func(t *testing.T) {
		file := writeLocalAgentFile(t, dir, "review.md", "name: review\nmodel: claude-sonnet-4-5")
		state, err := coreservices.NewAgentFileService().Initialize(&file)
		if err != nil {
			t.Fatalf("Initialize error: %v", err)
		}
		if state.AgentFileModel == nil || state.AgentFileModel.Name != "claude-sonnet-4-5" {
			t.Fatalf("agentFileModel = %+v", state.AgentFileModel)
		}
	})

	t.Run("parses the rules and tools written in the same frontmatter", func(t *testing.T) {
		file := writeLocalAgentFile(t, dir, "with-tools.md", "name: reviewer\nrules: Be terse\ntools: Read, Grep")
		state, err := coreservices.NewAgentFileService().Initialize(&file)
		if err != nil {
			t.Fatalf("Initialize error: %v", err)
		}
		if state.AgentFile == nil || state.AgentFile.Name != "reviewer" {
			t.Fatalf("agentFile = %+v", state.AgentFile)
		}
		rules, ok := state.ParsedRules.([]string)
		if !ok || len(rules) != 1 || rules[0] != "Be terse" {
			t.Fatalf("parsedRules = %#v", state.ParsedRules)
		}
		if state.ParsedTools == nil {
			t.Fatal("parsedTools should not be nil")
		}
	})

	t.Run("refuses an org/agent slug instead of pretending to download it", func(t *testing.T) {
		_, err := coreservices.NewAgentFileService().Initialize(agentStrPtr("myorg/review-bot"))
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "hub") {
			t.Fatalf("err = %v, want hub error", err)
		}
	})

	t.Run("names the file it could not read", func(t *testing.T) {
		missing := filepath.Join(dir, "not-committed.md")
		_, err := coreservices.NewAgentFileService().Initialize(&missing)
		if err == nil || !strings.Contains(err.Error(), "not-committed.md") {
			t.Fatalf("err = %v, want filename", err)
		}
	})
}

func agentStrPtr(v string) *string { return &v }
