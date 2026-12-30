// 文件用途：markdown 声明的子代理 worktree 隔离字段往返测试（1:1 翻译自
// markdownAgents.test.ts）：序列化写出的 isolation 字段加载后仍为 worktree。
//
// 来源：extensions/cli/src/subagent/markdownAgents.test.ts
package subagent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

func TestMarkdownAgentRoundTripsIsolationFrontmatter(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	markdown := subagent.SerializeAgentMarkdown(subagent.AgentMarkdownInput{
		Name:         "isolated-reviewer",
		Description:  "Review without touching the checkout",
		SystemPrompt: "Review the implementation.",
		Isolation:    "worktree",
	})
	workspace := t.TempDir()
	directory := filepath.Join(workspace, ".tnt", "agents")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "isolated-reviewer.md"), []byte(markdown), 0o644); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	agents := subagent.LoadMarkdownAgents(workspace, home)
	if len(agents) != 1 {
		t.Fatalf("agents = %#v", agents)
	}
	agent := agents[0]
	if agent.Name != "isolated-reviewer" || agent.Scope != "workspace" {
		t.Fatalf("agent = %#v", agent)
	}
	if agent.Isolation == nil || *agent.Isolation != "worktree" {
		t.Fatalf("isolation = %v", agent.Isolation)
	}
}
