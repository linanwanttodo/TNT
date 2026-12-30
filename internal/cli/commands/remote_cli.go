// remote 子命令：把终端 UI 连到正在运行的 `tnt serve` 实例。
// URL 在启动 TUI 之前先校验，随后交给远程客户端。
//
// 来源：extensions/cli/src/commands/remoteCli.ts
package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// StartRemoteTUIChatHook 由远程 TUI 装配（ui/index.ts，batch 18）提供。
//
// shortcut: 远程 TUI 客户端尚未落盘，未注入时打印错误并返回 1。
var StartRemoteTUIChatHook func(url string, prompt string, token string) error

// RunRemoteCommand 解析 `remote <url> [prompt] [--token <token>]` 并启动远程 TUI。
func RunRemoteCommand(args []string) int {
	positional := make([]string, 0, 2)
	token := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--token":
			if i+1 < len(args) {
				token = args[i+1]
				i++
			}
		case strings.HasPrefix(arg, "--token="):
			token = strings.TrimPrefix(arg, "--token=")
		case arg == "--help" || arg == "-h":
			fmt.Println("Usage: tnt remote <url> [prompt] [--token <token>]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(os.Stderr, "error: unknown option '%s'\n", arg)
			return 1
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) == 0 {
		fmt.Fprintln(os.Stderr, "error: missing required argument 'url'")
		return 1
	}
	url := positional[0]
	prompt := ""
	if len(positional) > 1 {
		prompt = positional[1]
	}

	if _, err := coreutil.AssertConfiguredHTTPURL(url); err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("cli.invalidRemoteUrl", map[string]any{"message": err.Error()}))
		return 1
	}
	normalized := strings.TrimRight(url, "/")
	if StartRemoteTUIChatHook == nil {
		fmt.Fprintln(os.Stderr, "remote TUI is not available in this build")
		return 1
	}
	if err := StartRemoteTUIChatHook(normalized, prompt, token); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	return 0
}
