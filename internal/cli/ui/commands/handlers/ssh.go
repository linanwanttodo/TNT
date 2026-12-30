// /ssh 处理器：`/ssh status` 显示共享连接与远端 shell 位置；`/ssh disconnect`
// 关闭 master 与远端 shell 通道，下条命令会经同一 socket 重连。
//
// 来源：extensions/cli/src/ui/commands/handlers/ssh.ts
package handlers

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/ssh"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// HandleSsh 处理 /ssh [status|disconnect]。
func HandleSsh(args []string) SlashCommandResult {
	active := ssh.GetActiveSshSession()
	if active == nil {
		return SlashCommandResult{Output: i18n.T("ssh.noSession", nil), LocalOnly: true}
	}
	sub := "status"
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}
	if sub == "status" {
		connected := active.Master != nil && active.Master.Check()
		cwd := ""
		if shell := tools.PeekShellSession(); shell != nil {
			cwd = shell.CurrentCwd()
		}
		if cwd == "" {
			cwd = active.RemoteCwd
		}
		if cwd == "" {
			cwd = i18n.T("ssh.home", nil)
		}
		socket := ""
		if active.Master != nil {
			socket = active.Master.SocketPath
		}
		if socket == "" {
			socket = i18n.T("ssh.noSocket", nil)
		}
		forwards := make([]string, 0, len(active.LocalForwards)+len(active.RemoteForwards))
		for _, spec := range active.LocalForwards {
			forwards = append(forwards, "-L "+spec)
		}
		for _, spec := range active.RemoteForwards {
			forwards = append(forwards, "-R "+spec)
		}
		forwardText := strings.Join(forwards, ", ")
		if forwardText == "" {
			forwardText = i18n.T("ssh.none", nil)
		}
		stateKey := "ssh.statusDown"
		if connected {
			stateKey = "ssh.statusUp"
		}
		return SlashCommandResult{
			Output: i18n.T("ssh.status", map[string]any{
				"destination": active.Destination,
				"state":       i18n.T(stateKey, nil),
				"socket":      socket,
				"cwd":         cwd,
				"forwards":    forwardText,
			}),
			LocalOnly: true,
		}
	}
	if sub == "disconnect" {
		if active.Master != nil {
			_ = active.Master.Exit()
		}
		tools.DisposeShellSessions()
		return SlashCommandResult{
			Output:    i18n.T("ssh.disconnected", map[string]any{"destination": active.Destination}),
			LocalOnly: true,
		}
	}
	return SlashCommandResult{Output: i18n.T("ssh.usage", nil), LocalOnly: true}
}
