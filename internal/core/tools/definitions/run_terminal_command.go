// 运行终端命令工具定义：按平台选择 shell 文案，并评估命令安全策略。
// 来源：core/tools/definitions/runTerminalCommand.ts
package definitions

import (
	"fmt"
	"os"
	"runtime"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// getPreferredShell 返回当前平台的首选 shell。
func getPreferredShell() string {
	switch runtime.GOOS {
	case "windows":
		return "powershell.exe"
	case "darwin":
		if shell := os.Getenv("SHELL"); shell != "" {
			return shell
		}
		return "/bin/zsh"
	default:
		if shell := os.Getenv("SHELL"); shell != "" {
			return shell
		}
		return "/bin/bash"
	}
}

// tsPlatform 把 Go 的平台名映射回 TS os.platform() 的取值（windows → win32）。
func tsPlatform() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}

// platformInfo 对应 TS 的 PLATFORM_INFO（模块加载时计算一次）。
var platformInfo = fmt.Sprintf("Choose terminal commands and scripts optimized for %s and %s and shell %s.", tsPlatform(), runtime.GOARCH, getPreferredShell())

// runCommandNotes 对应 TS 的 RUN_COMMAND_NOTES。
var runCommandNotes = `The shell is not stateful and will not remember any previous commands.      When a command is run in the background ALWAYS suggest using shell commands to stop it; NEVER suggest using Ctrl+C.      When suggesting subsequent shell commands ALWAYS format them in shell command blocks.      Do NOT perform actions requiring special/admin privileges.      IMPORTANT: To edit files, use Edit/MultiEdit tools instead of bash commands (sed, awk, etc).      ` + platformInfo

// RunTerminalCommandTool 对应 TS 的 runTerminalCommandTool。
var RunTerminalCommandTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Run Terminal Command",
	WouldLikeTo:  "run the following terminal command:",
	IsCurrently:  "running the following terminal command:",
	HasAlready:   "ran the following terminal command:",
	Readonly:     false,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.RunTerminalCommand,
		Description: "Run a terminal command in the current directory.\n" + runCommandNotes,
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"command"},
			"properties": map[string]any{
				"command": map[string]any{
					"type":        "string",
					"description": "The command to run. This will be passed directly into the IDE shell.",
				},
				"waitForCompletion": map[string]any{
					"type":        "boolean",
					"description": "Whether to wait for the command to complete before returning. Default is true. Set to false to run the command in the background. Set to true to run the command in the foreground and wait to collect the output.",
				},
			},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithPermission,
	EvaluateToolCallPolicy: func(basePolicy core.ToolPolicy, parsedArgs, processedArgs map[string]any) core.ToolPolicy {
		command, _ := parsedArgs["command"].(string)
		return terminal_security.EvaluateTerminalCommandSecurity(toolPolicyFromCore(basePolicy), command)
	},
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf(`To run a terminal command, use the %s tool
%s
You can also optionally include the waitForCompletion argument set to false to run the command in the background.      
For example, to see the git log, you could respond with:`, BuiltInToolNames.RunTerminalCommand, runCommandNotes),
		ExampleArgs: []any{
			[]any{"command", "git log"},
		},
	},
}
