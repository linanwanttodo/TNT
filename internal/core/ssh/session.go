// 文件用途：活动 SSH 会话的全局状态：远端 IDE、工作区文件服务、工具路径解析、
// 远端 shell 引导脚本与 SSH shell 传输实现。
// 来源：core/ssh/session.ts
package ssh

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// ActiveSshSession 描述一个已激活的 SSH 会话。
type ActiveSshSession struct {
	Destination string
	Master      *SshMaster
	LocalCwd    string
	// RemoteCwd 是远端 shell 与文件工具的起始目录。
	RemoteCwd string
	// RemoteRoot 是远端工作区根的绝对路径；由 --cwd 或远端 home 解析而来。
	RemoteRoot     string
	NoPersist      bool
	LocalForwards  []string
	RemoteForwards []string
	// Degraded 在本地平台无法复用连接时记录原因。
	Degraded string
}

var (
	sshSessionMu sync.Mutex
	active       *ActiveSshSession
	cachedIde    *cachedSshIde
)

type cachedSshIde struct {
	session *ActiveSshSession
	ide     *SshIde
}

// SetActiveSshSession 设置当前 SSH 会话并清空缓存的 IDE。
func SetActiveSshSession(session *ActiveSshSession) {
	sshSessionMu.Lock()
	defer sshSessionMu.Unlock()
	active = session
	cachedIde = nil
}

// GetActiveSshSession 返回当前 SSH 会话；未激活时为 nil。
func GetActiveSshSession() *ActiveSshSession {
	sshSessionMu.Lock()
	defer sshSessionMu.Unlock()
	return active
}

// ClearActiveSshSession 清除会话并卸载远端工作区文件服务。
func ClearActiveSshSession() {
	sshSessionMu.Lock()
	hadActive := active != nil
	active = nil
	cachedIde = nil
	sshSessionMu.Unlock()
	if hadActive {
		tools.SetWorkspaceFileService(nil)
	}
}

// IsSshSession 报告当前是否处于 SSH 会话。
func IsSshSession() bool {
	sshSessionMu.Lock()
	defer sshSessionMu.Unlock()
	return active != nil
}

// InstallSshWorkspace 为活动会话安装远端工作区文件服务并返回其 IDE。
func InstallSshWorkspace(session *ActiveSshSession) *SshIde {
	ide := getIdeFor(session)
	tools.SetWorkspaceFileService(NewSshWorkspaceFileService(
		ide,
		session.LocalCwd,
		remoteRootOf(session),
	))
	return ide
}

func remoteRootOf(session *ActiveSshSession) string {
	if session.RemoteRoot != "" {
		return session.RemoteRoot
	}
	if session.RemoteCwd != "" {
		return session.RemoteCwd
	}
	return "/"
}

func getIdeFor(session *ActiveSshSession) *SshIde {
	sshSessionMu.Lock()
	defer sshSessionMu.Unlock()
	if cachedIde != nil && cachedIde.session == session {
		return cachedIde.ide
	}
	ide := NewSshIde(SshIdeOptions{Master: session.Master, RemoteRoot: remoteRootOf(session)})
	cachedIde = &cachedSshIde{session: session, ide: ide}
	return ide
}

// GetActiveSshIde 返回活动会话的远端 IDE；无会话时为 nil。
func GetActiveSshIde() *SshIde {
	sshSessionMu.Lock()
	session := active
	sshSessionMu.Unlock()
	if session == nil {
		return nil
	}
	return getIdeFor(session)
}

// RemoteToolPath 把工具的路径参数解析到远端工作区根下：本地工作区相对路径与
// 远端绝对路径都接受，但结果必须留在远端根内。
func RemoteToolPath(pathArg string) (string, error) {
	sshSessionMu.Lock()
	session := active
	sshSessionMu.Unlock()
	if session == nil {
		return "", &SshDestinationError{Message: "No SSH session is active."}
	}
	root := remoteRootOf(session)
	if pathArg == "" || pathArg == "." {
		return root, nil
	}
	if strings.HasPrefix(pathArg, "/") {
		return ensureRemotePathWithinRoot(root, pathArg)
	}
	localCwd := resolvePath(session.LocalCwd)
	localAbsolute := resolvePath(filepath.Join(session.LocalCwd, pathArg))
	relative, err := filepath.Rel(localCwd, localAbsolute)
	if err != nil {
		return ensureRemotePathWithinRoot(root, filepath.ToSlash(pathArg))
	}
	if relative == "" || relative == "." {
		return root, nil
	}
	if !strings.HasPrefix(relative, "..") && !filepath.IsAbs(relative) {
		return ensureRemotePathWithinRoot(root, filepath.ToSlash(relative))
	}
	return ensureRemotePathWithinRoot(root, filepath.ToSlash(pathArg))
}

// RemoteShellBootstrap 让远端 shell 从上次上报的目录启动，重连后用户仍在模型
// 离开的位置；导出的环境变量仍会重置。
func RemoteShellBootstrap(remoteCwd string) string {
	cd := `cd "$HOME"`
	if remoteCwd != "" && remoteCwd != "~" {
		if quoted, err := QuotePosix(remoteCwd); err == nil {
			cd = "cd -- " + quoted + ` 2>/dev/null || cd "$HOME"`
		}
	}
	return cd + "; if command -v bash >/dev/null 2>&1; then exec bash --noprofile --norc; else exec sh; fi"
}

// sshShellTransport 是在共享 master 连接上打开通道的 ShellTransport。
type sshShellTransport struct {
	master   *SshMaster
	localCwd string
}

// CreateSshShellTransport 构造 SSH shell 传输实现。
func CreateSshShellTransport(master *SshMaster, localCwd string) tools.ShellTransport {
	return &sshShellTransport{master: master, localCwd: localCwd}
}

func (t *sshShellTransport) Kind() string { return "ssh" }

func (t *sshShellTransport) Prepare() error { return t.master.Ensure() }

func (t *sshShellTransport) Spawn(remoteCwd string) tools.ShellSpawnSpec {
	detached := runtime.GOOS != "windows"
	return tools.ShellSpawnSpec{
		Command:  t.master.SSHBinary,
		Args:     t.master.ChannelArgs(RemoteShellBootstrap(remoteCwd)),
		Cwd:      t.localCwd,
		Detached: &detached,
	}
}

func (t *sshShellTransport) LostMessage() string {
	return "SSH connection to " + t.master.Destination + " lost; the command's outcome is unknown"
}

func (t *sshShellTransport) RestartNotice(restoredCwd string) string {
	return "[remote shell restarted; cwd restored to " + restoredCwd + "; exported variables were reset]"
}
