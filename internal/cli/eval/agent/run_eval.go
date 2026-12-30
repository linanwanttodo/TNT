// 手工读 agent 基准：对应 `npx tsx eval/agent/runEval.ts [--json] [--task <id>] [--baseline]`。
//
// 它需要能跑起来的 CLI（Go 侧由 harness 现场 `go build ./cmd/tnt`）。每个任务有自己的临时
// HOME 和脚本端点，运行不会在真实目录里留下任何东西。
//
// 带 --baseline 时还会与记录的运行时基线比较：曾经通过现在失败、回合数变化或驱动的工具变化
// 都会报出来，并以非零码退出。
//
// 来源：extensions/cli/eval/agent/runEval.ts
package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// RunAgentEval 是 runEval 的命令行入口，返回进程退出码。
func RunAgentEval(args []string, stdout, stderr io.Writer) int {
	asJSON := false
	compare := false
	taskID := ""
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "--json":
			asJSON = true
		case "--baseline":
			compare = true
		case "--task":
			if index+1 < len(args) {
				taskID = args[index+1]
				index++
			}
		}
	}

	selected := Tasks
	if taskID != "" {
		selected = []AgentEvalTask{}
		for _, task := range Tasks {
			if task.ID == taskID {
				selected = append(selected, task)
			}
		}
	}
	if len(selected) == 0 {
		ids := make([]string, 0, len(Tasks))
		for _, task := range Tasks {
			ids = append(ids, task.ID)
		}
		fmt.Fprintf(stderr, "No task %q. Known tasks: %s\n", taskID, strings.Join(ids, ", "))
		return 2
	}

	outcomes := []TaskOutcome{}
	for _, task := range selected {
		outcomes = append(outcomes, RunAgentTask(task))
	}

	if asJSON {
		encoded, _ := json.MarshalIndent(outcomes, "", "  ")
		fmt.Fprintln(stdout, string(encoded))
	} else {
		fmt.Fprintln(stdout, FormatReport(outcomes))
	}

	failed := false
	for _, outcome := range outcomes {
		if !outcome.Passed {
			failed = true
		}
	}
	if compare {
		baseline, err := LoadRuntimeBaseline("")
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		differences := CompareRuntimeBaseline(baseline, outcomes)
		if len(differences) > 0 {
			fmt.Fprintf(stdout, "\n%s\n", FormatRuntimeDiff(differences))
			failed = true
		}
	}
	if failed {
		return 1
	}
	return 0
}
