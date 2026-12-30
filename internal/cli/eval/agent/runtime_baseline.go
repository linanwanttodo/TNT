// 记录的基线运行结果：每个任务花了几轮模型、开了哪些工具。
//
// 任务清单说引擎必须做到什么，这里说它实际做到了什么——两者的漂移在没人读的报告里看不见，
// 却正是评审想在 diff 里看到的东西。
//
// 来源：extensions/cli/eval/agent/runtimeBaseline.ts
package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// RuntimeBaselineTask 是一个任务记录下来的运行结果。
type RuntimeBaselineTask struct {
	ID           string   `json:"id"`
	Passed       bool     `json:"passed"`
	MainRequests int      `json:"mainRequests"`
	Tools        []string `json:"tools"`
}

// RuntimeBaseline 是记录文件的内容。
type RuntimeBaseline struct {
	Tasks []RuntimeBaselineTask `json:"tasks"`
}

// RuntimeBaselinePath 返回与本源文件同目录的 runtime-baseline.json。
func RuntimeBaselinePath() string {
	if _, file, _, ok := runtime.Caller(0); ok {
		return filepath.Join(filepath.Dir(file), "runtime-baseline.json")
	}
	return "runtime-baseline.json"
}

// RuntimeBaselineFromOutcomes 把一次运行的结果折成基线形状。
func RuntimeBaselineFromOutcomes(outcomes []TaskOutcome) RuntimeBaseline {
	tasks := make([]RuntimeBaselineTask, 0, len(outcomes))
	for _, outcome := range outcomes {
		tools := outcome.ToolCalls
		if tools == nil {
			tools = []string{}
		}
		tasks = append(tasks, RuntimeBaselineTask{
			ID:           outcome.ID,
			Passed:       outcome.Passed,
			MainRequests: outcome.MainRequests,
			Tools:        tools,
		})
	}
	return RuntimeBaseline{Tasks: tasks}
}

// LoadRuntimeBaseline 读取基线文件；file 为空时用 RuntimeBaselinePath()。
func LoadRuntimeBaseline(file string) (RuntimeBaseline, error) {
	if file == "" {
		file = RuntimeBaselinePath()
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return RuntimeBaseline{}, err
	}
	var raw struct {
		Tasks []RuntimeBaselineTask `json:"tasks"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return RuntimeBaseline{}, err
	}
	if raw.Tasks == nil {
		return RuntimeBaseline{}, fmt.Errorf("%s is not a runtime baseline", file)
	}
	return RuntimeBaseline{Tasks: raw.Tasks}, nil
}

// RuntimeDifference 是记录基线和新运行之间的一次漂移。
type RuntimeDifference struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

// CompareRuntimeBaseline 比较记录基线与新运行。
func CompareRuntimeBaseline(baseline RuntimeBaseline, outcomes []TaskOutcome) []RuntimeDifference {
	current := RuntimeBaselineFromOutcomes(outcomes)
	differences := []RuntimeDifference{}
	baselineByID := make(map[string]RuntimeBaselineTask, len(baseline.Tasks))
	for _, task := range baseline.Tasks {
		baselineByID[task.ID] = task
	}
	for _, task := range current.Tasks {
		recorded, ok := baselineByID[task.ID]
		if !ok {
			differences = append(differences, RuntimeDifference{
				ID:     task.ID,
				Kind:   "added",
				Detail: "task is not in the recorded runtime baseline",
			})
			continue
		}
		delete(baselineByID, task.ID)
		if recorded.Passed && !task.Passed {
			differences = append(differences, RuntimeDifference{
				ID:     task.ID,
				Kind:   "regressed",
				Detail: "the task passed in the recorded baseline and fails now",
			})
		}
		if recorded.MainRequests != task.MainRequests {
			differences = append(differences, RuntimeDifference{
				ID:     task.ID,
				Kind:   "changed",
				Detail: fmt.Sprintf("cost %d model turns, baseline says %d", task.MainRequests, recorded.MainRequests),
			})
		}
		sameTools := len(recorded.Tools) == len(task.Tools)
		if sameTools {
			for index, tool := range recorded.Tools {
				if tool != task.Tools[index] {
					sameTools = false
					break
				}
			}
		}
		if !sameTools {
			differences = append(differences, RuntimeDifference{
				ID:     task.ID,
				Kind:   "changed",
				Detail: fmt.Sprintf("drove [%s], baseline says [%s]", strings.Join(task.Tools, ", "), strings.Join(recorded.Tools, ", ")),
			})
		}
	}
	// 按基线文件里的顺序报 removed，结果可复现。
	for _, recorded := range baseline.Tasks {
		if _, ok := baselineByID[recorded.ID]; !ok {
			continue
		}
		delete(baselineByID, recorded.ID)
		differences = append(differences, RuntimeDifference{
			ID:     recorded.ID,
			Kind:   "removed",
			Detail: "the recorded baseline has a task this run does not",
		})
	}
	return differences
}

// FormatRuntimeDiff 把漂移排成多行文本。
func FormatRuntimeDiff(differences []RuntimeDifference) string {
	if len(differences) == 0 {
		return "the run matches the runtime baseline"
	}
	lines := make([]string, 0, len(differences))
	for _, difference := range differences {
		lines = append(lines, fmt.Sprintf("%s: %s: %s", difference.Kind, difference.ID, difference.Detail))
	}
	return strings.Join(lines, "\n")
}
