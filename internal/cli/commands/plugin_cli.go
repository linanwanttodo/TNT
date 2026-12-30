// plugin 子命令：/plugins 斜杠命令的 argv 形式，与它共用同一个执行器。
// Go 侧直接解析 `tnt plugin <action> [name] [--yes]` 并调用插件执行器。
//
// 来源：extensions/cli/src/commands/pluginCli.ts
package commands

import (
	"fmt"
	"os"
)

// pluginActionSummaries 是各 action 的帮助文案，顺序与 TS 一致。
var pluginActionSummaries = []struct {
	action  string
	summary string
}{
	{"install", "Install a plugin from a marketplace (asks before fetching)"},
	{"uninstall", "Uninstall a plugin"},
	{"list", "List installed plugins and their enabled state"},
	{"search", "Search registered marketplaces"},
	{"enable", "Enable an installed plugin"},
	{"disable", "Disable an installed plugin without uninstalling it"},
}

func pluginActionKnown(action string) bool {
	for _, entry := range pluginActionSummaries {
		if entry.action == action {
			return true
		}
	}
	return false
}

func pluginUsage() string {
	out := "Manage plugins (same actions as the /plugins slash command)\n\nUsage:\n  tnt plugin <action> [name] [options]\n\nActions:\n"
	for _, entry := range pluginActionSummaries {
		out += fmt.Sprintf("  %-10s %s\n", entry.action, entry.summary)
	}
	out += "\nOptions:\n  --yes      Confirm the install without the interactive source prompt\n"
	return out
}

// RunPluginCommand 解析参数并执行插件动作；返回进程退出码。
func RunPluginCommand(args []string) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Print(pluginUsage())
		return 0
	}
	action := args[0]
	if !pluginActionKnown(action) {
		fmt.Fprintf(os.Stderr, "unknown command '%s'\n", action)
		fmt.Fprint(os.Stderr, pluginUsage())
		return 1
	}

	name := ""
	yes := false
	for _, arg := range args[1:] {
		switch arg {
		case "--yes":
			yes = true
		case "--help", "-h":
			fmt.Print(pluginUsage())
			return 0
		default:
			if name == "" && arg != "" && arg[0] != '-' {
				name = arg
			}
		}
	}

	passed := []string{action}
	if name != "" {
		passed = append(passed, name)
	}
	if yes {
		passed = append(passed, "--yes")
	}

	return PluginCommand(passed, PluginCommandIO{})
}
