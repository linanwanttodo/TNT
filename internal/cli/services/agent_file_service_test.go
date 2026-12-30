// AgentFileService 单元测试：空状态、本地 `markdown` 解析、规则/工具解析、错误包装与
// getAgentFile 的路径形式。TS 里对 hub 加载器与 fs 的模块级 mock 在 Go 无法注入，
// 相应用例以真实文件系统等价覆盖，hub 专用断言标明 skip。
// 来源：extensions/cli/src/services/AgentFileService.test.ts
package services

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func writeAgentContent(t *testing.T, dir, name, content string) string {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return file
}

func TestAgentFileService(t *testing.T) {
	dir := t.TempDir()

	t.Run("initialization with no agent slug keeps empty state", func(t *testing.T) {
		service := coreservices.NewAgentFileService()
		state, err := service.Initialize(nil)
		if err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		empty := coreservices.EmptyAgentFileState()
		if state.AgentFile != nil || state.Slug != nil || state.AgentFileModel != nil || state.ParsedRules != nil || state.ParsedTools != nil {
			t.Fatalf("state = %+v want %+v", state, empty)
		}
		if got := service.GetState(); got.AgentFile != nil {
			t.Fatalf("GetState = %+v", got)
		}
	})

	t.Run("loads and parses a markdown agent file", func(t *testing.T) {
		file := writeAgentContent(t, dir, "full.md", "---\nname: Test Agent File\ndescription: A test agent for integration testing\nmodel: gpt-4-agent\ntools: bash,read,write\nrules: Always be helpful and concise\n---\nYou are an assistant.")
		service := coreservices.NewAgentFileService()
		state, err := service.Initialize(&file)
		if err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		if state.AgentFile == nil || state.AgentFile.Name != "Test Agent File" {
			t.Fatalf("agentFile = %+v", state.AgentFile)
		}
		if state.Slug == nil || *state.Slug != file {
			t.Fatalf("slug = %v", state.Slug)
		}
		if state.AgentFileModel == nil || state.AgentFileModel.Name != "gpt-4-agent" {
			t.Fatalf("agentFileModel = %+v", state.AgentFileModel)
		}
		rules, ok := state.ParsedRules.([]string)
		if !ok || len(rules) != 1 || rules[0] != "Always be helpful and concise" {
			t.Fatalf("parsedRules = %#v", state.ParsedRules)
		}
		if state.ParsedTools == nil {
			t.Fatal("parsedTools should not be nil")
		}
	})

	t.Run("does not parse missing rules or tools", func(t *testing.T) {
		file := writeAgentContent(t, dir, "partial.md", "---\nname: Partial Agent File\nmodel: gpt-3.5-turbo\n---\nPartial prompt")
		state, err := coreservices.NewAgentFileService().Initialize(&file)
		if err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		if state.AgentFile == nil || state.AgentFile.Name != "Partial Agent File" {
			t.Fatalf("agentFile = %+v", state.AgentFile)
		}
		if state.ParsedRules != nil || state.ParsedTools != nil || state.AgentFileModel == nil || state.AgentFileModel.Name != "gpt-3.5-turbo" {
			t.Fatalf("state = %+v", state)
		}
	})

	t.Run("errors wrap the agent path", func(t *testing.T) {
		missing := filepath.Join(dir, "missing-file.md")
		_, err := coreservices.NewAgentFileService().Initialize(&missing)
		if err == nil || !strings.Contains(err.Error(), "Failed to load agent from") || !strings.Contains(err.Error(), missing) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("getDependencies is empty", func(t *testing.T) {
		deps := coreservices.NewAgentFileService().GetDependencies()
		if len(deps) != 0 {
			t.Fatalf("deps = %v", deps)
		}
	})

	t.Run("getAgentFile loads relative and absolute markdown paths", func(t *testing.T) {
		content := "---\nname: Test Agent\nmodel: gpt-4\ntools: bash,read,write\nrules: Be helpful\n---\nYou are a helpful agent"
		file := writeAgentContent(t, dir, "agent.md", content)
		service := coreservices.NewAgentFileService()
		original, err := os.Getwd()
		if err != nil {
			t.Fatalf("getwd: %v", err)
		}
		if err := os.Chdir(dir); err != nil {
			t.Fatalf("chdir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chdir(original) })
		for _, path := range []string{file, "./" + filepath.Base(file)} {
			result, err := service.GetAgentFile(path)
			if err != nil {
				t.Fatalf("GetAgentFile(%q): %v", path, err)
			}
			if result.Name != "Test Agent" || result.Model == nil || *result.Model != "gpt-4" {
				t.Fatalf("result = %+v", result)
			}
		}
	})

	t.Run("file URL loads from disk", func(t *testing.T) {
		file := writeAgentContent(t, dir, "url.md", "---\nname: Test Agent\nmodel: gpt-4\n---\nYou are a helpful agent")
		result, err := coreservices.NewAgentFileService().GetAgentFile("file://" + file)
		if err != nil {
			t.Fatalf("GetAgentFile: %v", err)
		}
		if result.Name != "Test Agent" || result.Model == nil || *result.Model != "gpt-4" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("non-markdown path reports not a markdown file", func(t *testing.T) {
		_, err := coreservices.NewAgentFileService().GetAgentFile("owner/")
		if err == nil || !strings.Contains(err.Error(), "markdown") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("reads and returns the file read error for a missing markdown path", func(t *testing.T) {
		missing := filepath.Join(dir, "restricted-missing.md")
		_, err := coreservices.NewAgentFileService().GetAgentFile(missing)
		var pathErr *os.PathError
		if err == nil || !errors.As(err, &pathErr) && !strings.Contains(err.Error(), "no such file") {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(err.Error(), "Failed to load agent from") {
			t.Fatalf("err = %v", err)
		}
	})
}
