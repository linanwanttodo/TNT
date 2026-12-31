// plugin 子命令：/plugins 斜杠命令的 argv 形式，与它共用同一个执行器。
// Go 侧直接解析 `tnt plugin <action> [name] [--yes]` 并调用插件执行器。
//
// 来源：extensions/cli/src/commands/pluginCli.ts
package commands

import (
	"fmt"
	"os"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
)

// pluginActionSummaries 是各 action 的帮助文案，顺序与 TS 一致。
var pluginActionSummaries = []struct {
	action  string
	summary string
}{
	{"install", "Install a plugin from a marketplace (asks before fetching)"},
	{"uninstall", "Uninstall a plugin"},
	{"update", "Update an installed plugin to the latest version"},
	{"list", "List installed plugins and their enabled state"},
	{"search", "Search registered marketplaces"},
	{"enable", "Enable an installed plugin"},
	{"disable", "Disable an installed plugin without uninstalling it"},
	{"marketplace", "Manage plugin marketplaces (add, list, update, remove)"},
}

// canonicalPluginAction 接受与参考客户端一致的短名和别名。
func canonicalPluginAction(action string) (string, bool) {
	switch action {
	case "install", "i":
		return "install", true
	case "uninstall", "remove":
		return "uninstall", true
	case "update", "u":
		return "update", true
	case "list", "ls":
		return "list", true
	case "search":
		return "search", true
	case "enable":
		return "enable", true
	case "disable":
		return "disable", true
	case "marketplace", "market", "plugins":
		return "marketplace", true
	}
	return "", false
}

func pluginUsage() string {
	out := "Manage plugins (same actions as the /plugins slash command)\n\nUsage:\n  tnt plugin <action> [name] [options]\n\nActions:\n"
	for _, entry := range pluginActionSummaries {
		out += fmt.Sprintf("  %-10s %s\n", entry.action, entry.summary)
	}
	out += "\nOptions:\n  --yes, -y   Confirm the install without the interactive source prompt\n  --json      Machine-readable JSON (list)\n  -q, --quiet Print only plugin ids (list)\n"
	out += "\nExamples:\n  tnt plugin list --json\n  tnt plugin list -q\n  tnt plugin install <name> --yes\n  tnt plugin marketplace list\n"
	return out
}

// pluginListJSON 与 pluginListQuiet 共用插件页快照，只渲染列表结果。
func pluginListStructured(format output.Format) (int, bool) {
	if format != output.JSON && format != output.Quiet {
		return 0, false
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1, true
	}
	snapshot, err := plugins.ListInstalledPlugins(cwd)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1, true
	}
	if format == output.Quiet {
		for _, plugin := range snapshot.Plugins {
			fmt.Println(plugin.ID)
		}
		return 0, true
	}
	if err := output.WriteJSON(os.Stdout, snapshot); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1, true
	}
	return 0, true
}

// RunPluginCommand 解析参数并执行插件动作；返回进程退出码。
func RunPluginCommand(args []string) int {
	args, outFlags := output.Split(args)
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Print(pluginUsage())
		return 0
	}
	action, ok := canonicalPluginAction(args[0])
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown command '%s'\n", args[0])
		fmt.Fprint(os.Stderr, pluginUsage())
		output.Hintf(os.Stderr, "tnt plugin list  # see installed plugins")
		return 1
	}
	if action == "list" {
		if code, handled := pluginListStructured(outFlags.Effective()); handled {
			return code
		}
	}

	yes := false
	passed := []string{action}
	for _, arg := range args[1:] {
		switch arg {
		case "--yes", "-y":
			yes = true
		case "--help", "-h":
			fmt.Print(pluginUsage())
			return 0
		default:
			passed = append(passed, arg)
		}
	}
	if yes {
		passed = append(passed, "--yes")
	}

	return PluginCommand(passed, PluginCommandIO{})
}
