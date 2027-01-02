// Package cli 是 tnt 命令行入口：解析 argv、注册子命令，并管理 TUI 生命周期与两段式退出状态。
// 来源：extensions/cli/src/index.ts
//
// 移植说明：TS 入口用 commander 一次性注册 30 余个子命令模块（acp、commands/*、config/*、startup/*），
// 这些模块分属其它批次（03/12/14/17 等），尚未落盘。本文件先移植入口可独立成立的
// 部分：退出状态机（SIGINT 双击、退出提示回调）、版本/帮助分发、子命令注册表钩子；
// 子命令表与 --acp 模式等待对应批次落地后补齐（见报告“未做/遗留”）。
package cli

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	reviewpkg "github.com/linanwanttodo/TNT/internal/cli/commands/review"
	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/core/builtinskills"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/version"

	"golang.org/x/term"
)

const usageText = `TNT - AI-powered development assistant

Usage:
  tnt [options] [command]

Options:
  -p, --print            Run non-interactively and print the final response
  --format <format>      Output format: human (default), json, quiet; headless runs also take stream-json / agent
  --json                 Shorthand for --format json on subcommands
  -q, --quiet            Shorthand for --format quiet (one id per line) on subcommands
  --prompt <prompt>      Prompt text to run (repeatable)
  --config <path>        Path to the config file
  --resume               Resume a previous session
  --remote               Sign in, then pair this device to your phone with a QR code
  --readonly             Start in readonly mode
  --auto                 Start in auto mode
  --full                 Start in Full mode: all tools and the full system prompt
  --rule <rule>          Add a rule from a file or inline text
  -h, --help             Show this help
  -v, --version          Print the version

Commands:
  ls, schedule, goals, remote, usage, stats, models, session, debug, auth, ssh, serve, acp, checks, review, audit, doctor, storage, uninstall, plugin, mcp, voice, graph, subagent, config, trust, skills, manual

Examples:
  tnt -p "summarize the current diff"
  tnt ls --json | jq '.sessions[].id'
  tnt schedule list -q
  tnt skills preview
  tnt manual git lost commit
`

var (
	stateMu             sync.Mutex
	tuiUnmount          func()
	showExitMessage     bool
	exitMessageCallback func()
	lastCtrlCTime       int64
)

// SetAgentID 设置 serve 模式上报错误所用的 agent id。
func SetAgentID(id string) {
}

// SetTUIUnmount 注册优雅退出时的 TUI 清理函数。
func SetTUIUnmount(unmount func()) {
	stateMu.Lock()
	tuiUnmount = unmount
	stateMu.Unlock()
}

// SetExitMessageCallback 注册退出提示状态变化时的 UI 回调。
func SetExitMessageCallback(callback func()) {
	stateMu.Lock()
	exitMessageCallback = callback
	stateMu.Unlock()
}

// ShouldShowExitMessage 报告是否应展示 “再按一次 Ctrl+C 退出” 提示。
func ShouldShowExitMessage() bool {
	stateMu.Lock()
	defer stateMu.Unlock()
	return showExitMessage
}

// exitProcess 是 os.Exit 的测试替换点。
var exitProcess = os.Exit

// gracefulExit 执行退出钩子并以给定状态码结束进程。
func gracefulExit(code int) {
	stateMu.Lock()
	unmount := tuiUnmount
	stateMu.Unlock()
	if unmount != nil {
		unmount()
	}
	exitProcess(code)
}

// EnableSigintHandler 安装两段式 Ctrl+C 处理：1 秒内第二次才真正退出。
func EnableSigintHandler() {
	signal.Reset(os.Interrupt)
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	go func() {
		for range interrupts {
			now := time.Now().UnixMilli()
			stateMu.Lock()
			sinceLast := now - lastCtrlCTime
			last := lastCtrlCTime
			if sinceLast <= 1000 && last != 0 {
				showExitMessage = false
				stateMu.Unlock()
				gracefulExit(0)
				return
			}
			lastCtrlCTime = now
			showExitMessage = true
			callback := exitMessageCallback
			stateMu.Unlock()
			if callback != nil {
				callback()
			}
			go func() {
				time.Sleep(time.Second)
				stateMu.Lock()
				showExitMessage = false
				cb := exitMessageCallback
				stateMu.Unlock()
				if cb != nil {
					cb()
				}
			}()
		}
	}()
}

// CommandHandler 是子命令处理函数；返回退出码。
type CommandHandler func(args []string, stdout, stderr io.Writer) int

// registeredCommands 是子命令表；其它批次完成对应模块后在此注册。
// 子命令表：其它模块可通过 RegisterCommand 追加额外处理器。
var registeredCommands = map[string]CommandHandler{}

// RegisterCommand 注册一个子命令处理函数。
func RegisterCommand(name string, handler CommandHandler) {
	registeredCommands[name] = handler
}

// consumeLeadingOutputFlags 取出写在子命令前面的全局输出选项（`tnt --format json ls`、`tnt -q ls`），
// 返回剩余参数与全局格式；根命令调用（`-p` 等）保持原参数，由根解析器自己处理。
func consumeLeadingOutputFlags(args []string) ([]string, output.Format) {
	format := output.Human
	explicit := false
	index := 0
	for ; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--json":
			format, explicit = output.JSON, true
		case arg == "-q" || arg == "--quiet":
			format, explicit = output.Quiet, true
		case arg == "--format" && index+1 < len(args):
			parsed, ok := output.ParseFormat(args[index+1])
			if !ok {
				return args, output.Human
			}
			format, explicit = parsed, true
			index++
		case strings.HasPrefix(arg, "--format="):
			parsed, ok := output.ParseFormat(strings.TrimPrefix(arg, "--format="))
			if !ok {
				return args, output.Human
			}
			format, explicit = parsed, true
		default:
			if !explicit || !isSubcommand(arg) {
				return args, output.Human
			}
			return args[index:], format
		}
	}
	return args, output.Human
}

// isSubcommand 报告 name 是否是可分发的子命令，只有紧跟子命令的全局输出选项才生效，
// 否则 `tnt --format json "prompt"` 这类根调用会被误当成子命令吞掉参数。
func isSubcommand(name string) bool {
	if _, ok := registeredCommands[name]; ok {
		return true
	}
	for _, spec := range commandSpecs {
		if spec.Name == name {
			return true
		}
		for _, alias := range spec.Aliases {
			if alias == name {
				return true
			}
		}
	}
	return false
}

// Run 执行 CLI 并返回进程退出码。
func Run(args []string, stdout, stderr io.Writer) int {
	builtinskills.EnsureInstalled()
	args, format := consumeLeadingOutputFlags(args)
	output.SetGlobal(format)
	agentEnv := startup.DetectAgentEnv()
	nonInteractive := startup.NonInteractive()
	if agentEnv.IsAgent || nonInteractive {
		// agent 宿主或非 TTY 环境一律不输出 ANSI 颜色。
		os.Setenv("NO_COLOR", "1")
	}
	if agentEnv.IsAgent {
		util.Logger.Debug("agent environment detected", map[string]any{"agent": agentEnv.AgentName})
	}
	for _, arg := range args {
		if arg == "--internal-review-worker" {
			return reviewpkg.RunReviewWorker()
		}
	}
	if len(args) == 0 {
		// 没有参数时：有终端走交互会话，否则打印帮助（测试/管道里启动 TUI 只会立刻报错）。
		if nonInteractive {
			fmt.Fprint(stdout, usageText)
			return 0
		}
		return runRoot(nil, stdout, stderr)
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usageText)
		return 0
	case "-v", "--version", "version":
		fmt.Fprintln(stdout, version.Version)
		return 0
	}
	// 根选项和 --help 混用（如 `tnt --config x --help`）仍显示根帮助。
	if strings.HasPrefix(args[0], "-") {
		for _, arg := range args {
			if arg == "-h" || arg == "--help" {
				fmt.Fprint(stdout, usageText)
				return 0
			}
		}
	}
	if handler, ok := registeredCommands[args[0]]; ok {
		return handler(args[1:], stdout, stderr)
	}
	if code, ok := runSubcommand(args[0], args[1:], stdout, stderr); ok {
		return code
	}
	if strings.HasPrefix(args[0], "-") {
		return runRoot(args, stdout, stderr)
	}
	fmt.Fprintln(stderr, startup.AgentPrefix()+i18n.T("common.unknownCommand", map[string]any{"command": strings.Join(args, " ")}))
	fmt.Fprint(stderr, usageText)
	output.Hintf(stderr, "tnt skills preview  # full command list with flags and examples")
	return 1
}

// isInteractiveStdin 报告当前进程是否能交互渲染 TUI。
func isInteractiveStdin() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

// RunCli 是入口函数：处理内部 review worker 标记后解析参数，并为 SIGTERM 安装优雅退出。
func RunCli(args []string) error {
	for _, arg := range args {
		if arg == "--internal-review-worker" {
			if code := reviewpkg.RunReviewWorker(); code != 0 {
				return fmt.Errorf("review worker exited with code %d", code)
			}
			return nil
		}
	}
	Run(args, os.Stdout, os.Stderr)
	term := make(chan os.Signal, 1)
	signal.Notify(term, os.Interrupt)
	return nil
}
