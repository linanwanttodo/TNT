// `tnt ssh`：在 TUI 启动前校验目标并建立共享 SSH 连接，
// 让认证与 host-key 问题立刻暴露，而不是在第一条命令才失败。
//
// 来源：extensions/cli/src/commands/sshCli.ts
package commands

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/ssh"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// SshCliOptions 是 ssh 命令的选项。
type SshCliOptions struct {
	Cwd            string
	Local          []string
	Remote         []string
	NoPersist      bool
	ControlPersist string
	// SSHBinary 是测试缝隙：用指定 ssh 可执行文件替代 PATH 上的 ssh。
	SSHBinary string
}

// CreateSshSession 校验目标并建立共享连接，返回可用的活动会话。
func CreateSshSession(destination string, options SshCliOptions) (*ssh.ActiveSshSession, error) {
	if _, err := ssh.ValidateDestination(destination); err != nil {
		return nil, err
	}
	var persistSeconds *int
	if options.ControlPersist != "" {
		parsed, err := strconv.ParseFloat(options.ControlPersist, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || math.Trunc(parsed) != parsed || parsed < 0 {
			return nil, &ssh.SshDestinationError{
				Message: i18n.T("ssh.invalidControlPersist", map[string]any{"value": options.ControlPersist}),
			}
		}
		seconds := int(parsed)
		persistSeconds = &seconds
	}
	masterOptions := ssh.SshMasterOptions{
		Destination:    destination,
		LocalForwards:  options.Local,
		RemoteForwards: options.Remote,
		SSHBinary:      options.SSHBinary,
	}
	if persistSeconds != nil {
		masterOptions.ControlPersistSeconds = *persistSeconds
	}
	master, err := ssh.NewSshMaster(masterOptions)
	if err != nil {
		return nil, err
	}
	if err := master.Ensure(); err != nil {
		return nil, err
	}
	remoteRoot := options.Cwd
	if remoteRoot == "" {
		home := master.Channel(`printf %s "$HOME"`, ssh.SshChannelOptions{})
		if home.Code != nil && *home.Code == 0 && strings.TrimSpace(home.Stdout) != "" {
			remoteRoot = strings.TrimSpace(home.Stdout)
		} else {
			remoteRoot = "/"
		}
	}
	localCwd, _ := os.Getwd()
	remoteCwd := options.Cwd
	if remoteCwd == "" {
		remoteCwd = remoteRoot
	}
	degraded := ""
	if !master.ControlMaster {
		degraded = i18n.T("ssh.degraded", map[string]any{"host": destination})
	}
	session := &ssh.ActiveSshSession{
		Destination:    destination,
		Master:         master,
		LocalCwd:       localCwd,
		RemoteCwd:      remoteCwd,
		RemoteRoot:     remoteRoot,
		NoPersist:      options.NoPersist,
		LocalForwards:  options.Local,
		RemoteForwards: options.Remote,
		Degraded:       degraded,
	}
	ssh.SetActiveSshSession(session)
	ssh.InstallSshWorkspace(session)
	tools.SetShellSessionProvider(func() *tools.ShellSessionConfiguration {
		active := ssh.GetActiveSshSession()
		if active == nil {
			return nil
		}
		initialCwd := active.RemoteCwd
		if initialCwd == "" {
			initialCwd = "~"
		}
		return &tools.ShellSessionConfiguration{
			InitialCwd: initialCwd,
			Transport:  ssh.CreateSshShellTransport(active.Master, active.LocalCwd),
		}
	})
	return session, nil
}

// RunSshCommand 建立 SSH 会话后进入 chat；失败信息按 TS 的 console.error 输出。
// Go 版把退出码交还调用方（CLI 接线收到错误后以 1 退出）。
func RunSshCommand(destination string, prompt *string, options SshCliOptions, chatOptions ChatOptions) error {
	session, err := CreateSshSession(destination, options)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return err
	}
	if session.Degraded != "" {
		fmt.Fprintln(os.Stderr, session.Degraded)
	}
	if session.NoPersist {
		defer session.Master.ExitSync()
	}
	return Chat(prompt, chatOptions)
}
