// `tnt plugin <action> …`：`/plugins` 的 argv 形式，调用与斜杠处理器同一个执行器，
// 因此安装解析、信任门与输出文案不会在两个入口间漂移。唯一差别是确认：TTY 上
// 把源码披露作为问题问操作者；没有 TTY（或已给 `--yes`）时走执行器自己的规则。
//
// 来源：extensions/cli/src/commands/plugin.ts
package commands

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// PluginCommandOutcome 是插件命令执行结果。
type PluginCommandOutcome struct {
	OK     bool   `json:"ok"`
	Output string `json:"output"`
}

// PluginCommandRunOptions 是传给插件执行器的选项。
type PluginCommandRunOptions struct {
	Confirm func(disclosure string) (bool, error)
}

// PluginCommandIO 是 pluginCommand 的注入点。
type PluginCommandIO struct {
	Confirm func(disclosure string) (bool, error)
	Print   func(text string)
}

var pluginConfirmPattern = regexp.MustCompile(`(?i)^y(es)?$`)

// runPluginCommandHook 是斜杠命令插件处理器（ui/commands/handlers/plugins）的入口，
// 由 wire 包在启动时注入真实实现。
var runPluginCommandHook = func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error) {
	return PluginCommandOutcome{}, fmt.Errorf("plugin command handler is not available yet")
}

// SetPluginCommandHandler 注册插件命令执行器；传入 nil 时保持原实现。
func SetPluginCommandHandler(handler func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error)) {
	if handler != nil {
		runPluginCommandHook = handler
	}
}

// SetPluginCommandHook 由上层装配包（internal/cli）注入真正的插件执行器，
// 让 `tnt plugin` 与 `/plugins` 走同一份处理器。
func SetPluginCommandHook(hook func(args []string, options PluginCommandRunOptions) (PluginCommandOutcome, error)) {
	runPluginCommandHook = hook
}

func stdStreamIsTTY(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// PluginCommand 执行 `tnt plugin <action> …`，返回进程退出码：
// 只有命令确实做到了它说的事才返回 0。
func PluginCommand(args []string, io PluginCommandIO) int {
	interactive := stdStreamIsTTY(os.Stdin) && stdStreamIsTTY(os.Stdout)
	confirm := io.Confirm
	if confirm == nil && interactive {
		confirm = func(disclosure string) (bool, error) {
			answer, err := utils.Question(fmt.Sprintf("%s\n%s", disclosure, i18n.T("pluginCli.installPrompt", nil)))
			if err != nil {
				return false, err
			}
			return pluginConfirmPattern.MatchString(strings.TrimSpace(answer)), nil
		}
	}
	outcome, err := runPluginCommandHook(args, PluginCommandRunOptions{Confirm: confirm})
	print := io.Print
	if print == nil {
		print = func(text string) { fmt.Println(text) }
	}
	if err != nil {
		print(err.Error())
		return 1
	}
	print(outcome.Output)
	if outcome.OK {
		return 0
	}
	return 1
}
