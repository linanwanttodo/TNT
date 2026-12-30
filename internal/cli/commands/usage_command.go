// usage 子命令的参数解析与入口处理。
//
// 来源：extensions/cli/src/commands/usageCommand.ts
package commands

import (
	"io"
	"strings"
)

const (
	usageCommandDescription = "Show local token usage, cost, daily heatmap and session spend"
	usageJSONOptionHelp     = "Output the machine-readable usage schema"
	usageDaysOptionHelp     = "Window in days for --json (default 30, max 371)"
	usageWidthOptionHelp    = "Terminal width for the heatmap"
)

// ParseUsageArgs 解析 `tnt usage` 的 argv。
func ParseUsageArgs(args []string) UsageCommandOptions {
	options := UsageCommandOptions{Days: "30"}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--json":
			options.JSON = true
		case arg == "--days" && index+1 < len(args):
			index++
			options.Days = args[index]
		case strings.HasPrefix(arg, "--days="):
			options.Days = strings.TrimPrefix(arg, "--days=")
		case arg == "--width" && index+1 < len(args):
			index++
			options.Width = args[index]
		case strings.HasPrefix(arg, "--width="):
			options.Width = strings.TrimPrefix(arg, "--width=")
		}
	}
	return options
}

// RunUsageCLI 是 usage 子命令的入口处理器。
func RunUsageCLI(args []string, _ io.Writer, stderr io.Writer) int {
	if err := UsageCommand(ParseUsageArgs(args)); err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	return 0
}
