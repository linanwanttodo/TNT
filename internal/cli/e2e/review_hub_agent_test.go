// E2E：review agent 来源校验。
//
// `tnt review --review-agents org/agent-name` 以前会一路走到 review worker，把 hub 形状的字符串
// 交给 fs.readFileSync 并死在 worktree 里的 ENOENT，用户什么也看不到。Hub 解析已移除
// （resolveFromHub() 返回 []），命令因此在前置校验就拒绝这个值。这里只端到端验证拒绝；本地
// 形式按定义同样过这道校验（isLocalPath，与 resolveReviews 一起做单元测试），在这里跑会真的
// 起一个 review worker。
//
// 来源：extensions/cli/e2e/review-hub-agent.test.ts
package e2e

import (
	"strings"
	"testing"
	"time"
)

func TestE2EReviewAgentSources(t *testing.T) {
	context := hostCreateContext(t)
	defer context.cleanup()

	result := context.run([]string{"review", "--review-agents", "org/agent-name"}, nil, 60*time.Second)
	if result.ExitCode != 1 {
		t.Errorf("exit code = %d, want 1", result.ExitCode)
	}
	output := result.Stdout + "\n" + result.Stderr
	for _, want := range []string{"hub reviews are not available", ".tnt/agents/my-review.md", "org/agent-name"} {
		if !strings.Contains(output, want) {
			t.Errorf("output = %q, want it to contain %q", output, want)
		}
	}
}
