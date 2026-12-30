// 记录一次基线运行的结果：`npx tsx eval/agent/writeRuntimeBaseline.ts <outcomes.json>`。
//
// 记录下来的文件就是之后运行比对的对象，所以任务回合数或驱动工具的变化会以 diff 出现。
//
// 来源：extensions/cli/eval/agent/writeRuntimeBaseline.ts
package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// RunWriteRuntimeBaseline 是 writeRuntimeBaseline 的命令行入口，返回进程退出码。
func RunWriteRuntimeBaseline(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "" {
		fmt.Fprintln(stderr, "usage: writeRuntimeBaseline.ts <outcomes.json from runEval --json>")
		return 2
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	var outcomes []TaskOutcome
	if err := json.Unmarshal(data, &outcomes); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	baseline := RuntimeBaselineFromOutcomes(outcomes)
	file := RuntimeBaselinePath()

	// TS 侧用 prettier 重新排版以便仓库的格式检查；Go 侧没有对应检查，写缩进 JSON 即可。
	encoded, err := json.MarshalIndent(baseline, "", "  ")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := os.WriteFile(file, append(encoded, '\n'), 0o644); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "wrote %d tasks to %s\n", len(baseline.Tasks), file)
	return 0
}
