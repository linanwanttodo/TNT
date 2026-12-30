// 冒烟：headless 模式让真实模型依次调用十个内置工具后结束。
// 未设 ANTHROPIC_API_KEY 时跳过（对应 TS 的 describe.skipIf）。
//
// 来源：extensions/cli/smoke-api/headless-all-tools.test.ts
package smoke_api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const allToolsPrompt = `You have access to tools. I need you to call EACH of the following tools in order, then say "ALL_TOOLS_DONE" when finished.

1. List: list the files in the current directory "."
2. Write: create a file called "created.txt" with content "smoke test"
3. Read: read the file "created.txt"
4. Edit: edit "created.txt" — replace "smoke test" with "smoke test edited"
5. MultiEdit: edit "seed.txt" — replace "line one" with "LINE ONE" and "line two" with "LINE TWO"
6. Search: search for "LINE" in the current directory "."
7. Bash: run the command "echo tool-test-ok"
8. Diff: show the git diff in the current directory
9. Fetch: fetch the URL "https://httpbin.org/get"
10. Checklist: create a checklist with a single item "smoke test passed"

After all tools complete, say exactly "ALL_TOOLS_DONE" as your final message.`

func TestSmokeHeadlessAllTools(t *testing.T) {
	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	if apiKey == "" {
		t.Skip("ANTHROPIC_API_KEY is not set; live Anthropic smoke test skipped")
	}
	ctx, err := CreateSmokeContext()
	if err != nil {
		t.Fatal(err)
	}
	defer CleanupSmokeContext(ctx)
	if _, err := WriteAnthropicConfig(&ctx, apiKey); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ctx.TestDir, "seed.txt"), []byte("line one\nline two\nline three\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 初始化 git 仓库，Diff 工具才有东西可看。
	gitEnv := append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@test.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@test.com",
	)
	for _, args := range [][]string{
		{"init"},
		{"add", "."},
		{"commit", "-m", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = ctx.TestDir
		cmd.Env = gitEnv
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
		}
	}

	result, err := RunHeadless(ctx, []string{"-p", "--auto", "--config", ctx.ConfigPath, allToolsPrompt}, 120*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 {
		t.Errorf("exit code = %d, want 0\nstderr: %s", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "ALL_TOOLS_DONE") {
		t.Errorf("stdout = %q, want it to contain ALL_TOOLS_DONE", result.Stdout)
	}
}
