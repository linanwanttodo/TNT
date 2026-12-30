// 手工跑基准的入口：`go run ... eval/retrieval [--json]` 的 Go 对应。
//
// 在导入任何 core 之前就把全局目录指向临时 home，因为 core 会在导入/首次使用时解析
// TNT_GLOBAL_DIR，晚设会把索引库落在真实用户的目录里。
//
// 来源：extensions/cli/eval/retrieval/runEval.ts
package retrieval

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// RunEvalCLI 执行一次基准并打印报告（或 JSON），返回进程退出码。
func RunEvalCLI(args []string, stdout io.Writer) int {
	home, err := os.MkdirTemp("", "tnt-retrieval-eval-home-")
	if err != nil {
		fmt.Fprintln(stdout, err)
		return 1
	}
	_ = os.Setenv("TNT_GLOBAL_DIR", home)
	if os.Getenv("TNT_LOG_LEVEL") == "" {
		_ = os.Setenv("TNT_LOG_LEVEL", "warn")
	}
	// 与守卫测试同样的运行环境：core 只在测试模式下去 <cwd>/node_modules 找语法文件。
	_ = os.Setenv("NODE_ENV", "test")

	run, err := RunBenchmark(context.Background())
	if err != nil {
		fmt.Fprintln(stdout, err)
		_ = os.RemoveAll(home)
		return 1
	}
	asJSON := false
	for _, arg := range args {
		if arg == "--json" {
			asJSON = true
		}
	}
	if asJSON {
		payload := map[string]any{
			"scores":        run.Scores,
			"outcomes":      run.Outcomes,
			"labelProblems": run.LabelProblems,
		}
		encoded, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Fprintln(stdout, strings.TrimSpace(string(encoded)))
	} else {
		fmt.Fprintln(stdout, FormatReport(run))
	}

	_ = os.RemoveAll(run.Dir)
	_ = os.RemoveAll(home)
	return 0
}
