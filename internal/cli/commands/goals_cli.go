// goals 子命令的参数解析：`tnt goals [action] [args...]`。
//
// 来源：extensions/cli/src/commands/goalsCli.ts
package commands

import (
	"io"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/output"
)

// ParseGoalsArgs 解析 `tnt goals` 的 argv：位置参数为 action 与 args，其余是选项。
func ParseGoalsArgs(args []string) (string, []string, GoalOptions) {
	options := GoalOptions{}
	positional := []string{}
	valueOption := func(name string) *string {
		switch name {
		case "--title":
			return &options.Title
		case "--detail":
			return &options.Detail
		case "--workspace":
			return &options.Workspace
		case "--max-runs":
			return &options.MaxRuns
		case "--max-tokens":
			return &options.MaxTokens
		case "--max-cost":
			return &options.MaxCost
		case "--max-wall-minutes":
			return &options.MaxWallMinutes
		case "--priority":
			return &options.Priority
		}
		return nil
	}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--queued":
			options.Queued = true
		case arg == "--json":
			options.JSON = true
		case strings.HasPrefix(arg, "--") && strings.Contains(arg, "="):
			parts := strings.SplitN(arg, "=", 2)
			if target := valueOption(parts[0]); target != nil {
				*target = parts[1]
			}
		case strings.HasPrefix(arg, "--") && index+1 < len(args):
			if target := valueOption(arg); target != nil {
				index++
				*target = args[index]
			}
		default:
			positional = append(positional, arg)
		}
	}
	action := "list"
	rest := positional
	if len(positional) > 0 {
		action = positional[0]
		rest = positional[1:]
	}
	return action, rest, options
}

// RunGoalsCLI 是 goals 子命令的入口处理器。
func RunGoalsCLI(args []string, stdout, stderr io.Writer) int {
	args, outFlags := output.Split(args)
	action, rest, options := ParseGoalsArgs(args)
	switch outFlags.Effective() {
	case output.JSON:
		options.JSON = true
	case output.Quiet:
		options.Quiet = true
	}
	return GoalsCommandTo(action, rest, options, stdout, stderr)
}
