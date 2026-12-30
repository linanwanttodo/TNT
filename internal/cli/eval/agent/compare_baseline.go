// 把一次完成的基线运行与记录的基线比较。
//
// 退出码是定时运行要的报告：原本通过现在失败的任务，或者回合数、驱动工具变了的任务，即使
// 每个任务都还通过，也是值得看一眼的漂移。
//
// 来源：extensions/cli/eval/agent/compareBaseline.ts
package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// RunCompareBaseline 是 compareBaseline 的命令行入口，返回进程退出码。
func RunCompareBaseline(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "" {
		fmt.Fprintln(stderr, "usage: compareBaseline.ts <outcomes.json from runEval --json>")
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
	baseline, err := LoadRuntimeBaseline("")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	differences := CompareRuntimeBaseline(baseline, outcomes)
	if len(differences) == 0 {
		fmt.Fprintln(stdout, "the run matches the runtime baseline")
		return 0
	}
	fmt.Fprintln(stdout, FormatRuntimeDiff(differences))
	return 1
}
