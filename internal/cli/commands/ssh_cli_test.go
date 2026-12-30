// ssh CLI 测试：建立共享连接、路由工作区文件到远端、拒绝危险目标与传播连接失败。
//
// 来源：extensions/cli/src/commands/sshCli.test.ts
package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/ssh"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

const fakeSshScript = `#!/bin/sh
if [ -n "$FAKE_SSH_LOG" ]; then printf '%s\n' "$*" >> "$FAKE_SSH_LOG"; fi
state="${FAKE_SSH_STATE:-}"
case " $* " in
  *" -O check "*)
    if [ -n "$state" ] && [ -f "$state" ]; then exit 0; fi
    exit 1
    ;;
  *" -O exit "*)
    if [ -n "$state" ]; then rm -f "$state"; fi
    exit 0
    ;;
  *" -fN "*)
    if [ -n "$FAKE_SSH_ENSURE_FAIL" ]; then
      printf '%s\n' "$FAKE_SSH_ENSURE_FAIL" >&2
      exit 255
    fi
    if [ -n "$state" ]; then : > "$state"; fi
    exit 0
    ;;
esac
last=""
for arg in "$@"; do last="$arg"; done
if [ -n "$FAKE_SSH_CHANNEL_LOG" ]; then printf '%s\n' "$last" >> "$FAKE_SSH_CHANNEL_LOG"; fi
exec sh -c "$last"
`

type fakeSshRuntime struct {
	bin      string
	dir      string
	log      string
	previous map[string]*string
}

func installFakeSsh(t *testing.T) *fakeSshRuntime {
	t.Helper()
	dir, err := os.MkdirTemp("", "tnt-fake-ssh-")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	bin := filepath.Join(dir, "ssh")
	if err := os.WriteFile(bin, []byte(fakeSshScript), 0o755); err != nil {
		t.Fatalf("write fake ssh: %v", err)
	}
	env := map[string]string{
		"FAKE_SSH_STATE":       filepath.Join(dir, "master.state"),
		"FAKE_SSH_LOG":         filepath.Join(dir, "argv.log"),
		"FAKE_SSH_CHANNEL_LOG": filepath.Join(dir, "channel.log"),
		"XDG_RUNTIME_DIR":      filepath.Join(dir, "runtime"),
		"TNT_HOME":             filepath.Join(dir, "home"),
	}
	previous := map[string]*string{}
	for key, value := range env {
		if old, ok := os.LookupEnv(key); ok {
			saved := old
			previous[key] = &saved
		} else {
			previous[key] = nil
		}
		_ = os.Setenv(key, value)
	}
	runtime := &fakeSshRuntime{bin: bin, dir: dir, log: filepath.Join(dir, "argv.log"), previous: previous}
	t.Cleanup(func() {
		for key, value := range runtime.previous {
			if value == nil {
				_ = os.Unsetenv(key)
			} else {
				_ = os.Setenv(key, *value)
			}
		}
		_ = os.RemoveAll(runtime.dir)
	})
	return runtime
}

func (f *fakeSshRuntime) readLog() string {
	data, err := os.ReadFile(f.log)
	if err != nil {
		return ""
	}
	return string(data)
}

func sshTestCleanup(t *testing.T, session *ssh.ActiveSshSession) {
	t.Helper()
	if session != nil && session.Master != nil {
		_ = session.Master.Exit()
	}
	ssh.ClearActiveSshSession()
}

func TestCreateSshSessionEstablishesSharedConnection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake ssh shell script only runs on POSIX")
	}
	fake := installFakeSsh(t)
	// Go 侧 EnvironmentSection 的 SSH 说明通过宿主注入；这里接上活动会话供断言使用。
	agent.SetSystemMessageHost(agent.SystemMessageHost{
		ActiveSSHSession: func() *agent.SSHSession {
			active := ssh.GetActiveSshSession()
			if active == nil {
				return nil
			}
			return &agent.SSHSession{Destination: active.Destination, RemoteCwd: active.RemoteCwd, RemoteRoot: active.RemoteRoot}
		},
	})
	t.Cleanup(func() { agent.SetSystemMessageHost(agent.SystemMessageHost{}) })
	var session *ssh.ActiveSshSession
	t.Cleanup(func() { sshTestCleanup(t, session) })
	created, err := CreateSshSession("devbox", SshCliOptions{
		Cwd:       "/srv/app",
		Local:     []string{"5432:127.0.0.1:5432"},
		NoPersist: true,
		SSHBinary: fake.bin,
	})
	if err != nil {
		t.Fatalf("CreateSshSession: %v", err)
	}
	session = created
	if session.Destination != "devbox" {
		t.Errorf("destination = %q", session.Destination)
	}
	if session.RemoteCwd != "/srv/app" {
		t.Errorf("remoteCwd = %q", session.RemoteCwd)
	}
	if !session.NoPersist {
		t.Error("noPersist should be true")
	}
	if session.Degraded != "" {
		t.Errorf("degraded = %q", session.Degraded)
	}
	if !session.Master.Check() {
		t.Error("master check should be true")
	}
	if !strings.Contains(session.Master.SocketPath, "devbox-") {
		t.Errorf("socketPath = %q", session.Master.SocketPath)
	}
	if session.RemoteRoot != "/srv/app" {
		t.Errorf("remoteRoot = %q", session.RemoteRoot)
	}
	environment := agent.EnvironmentSection()
	if !strings.Contains(environment, "SSH session: devbox") {
		t.Errorf("environment missing ssh session: %s", environment)
	}
	if !strings.Contains(environment, "language server tools are disabled") {
		t.Errorf("environment missing disabled note: %s", environment)
	}
}

func TestCreateSshSessionRoutesWorkspaceTextFilesToRemoteRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake ssh shell script only runs on POSIX")
	}
	fake := installFakeSsh(t)
	remote := t.TempDir()
	var session *ssh.ActiveSshSession
	t.Cleanup(func() { sshTestCleanup(t, session) })
	created, err := CreateSshSession("devbox", SshCliOptions{Cwd: remote, SSHBinary: fake.bin})
	if err != nil {
		t.Fatalf("CreateSshSession: %v", err)
	}
	session = created
	ctx := context.Background()
	if _, err := tools.WriteWorkspaceTextFile(ctx, "nested/remote.txt", "remote content", &tools.WorkspaceWriteOptions{CreateParent: true}); err != nil {
		t.Fatalf("WriteWorkspaceTextFile: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(remote, "nested", "remote.txt"))
	if err != nil {
		t.Fatalf("read remote file: %v", err)
	}
	if string(data) != "remote content" {
		t.Fatalf("remote file = %q", string(data))
	}
	read, err := tools.ReadWorkspaceTextFile(ctx, "nested/remote.txt")
	if err != nil {
		t.Fatalf("ReadWorkspaceTextFile: %v", err)
	}
	if read.Content != "remote content" {
		t.Fatalf("read content = %q", read.Content)
	}
}

func TestCreateSshSessionRejectsOptionLikeDestinationBeforeSpawn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake ssh shell script only runs on POSIX")
	}
	fake := installFakeSsh(t)
	_, err := CreateSshSession("-oProxyCommand=sh", SshCliOptions{SSHBinary: fake.bin})
	var destinationErr *ssh.SshDestinationError
	if !errors.As(err, &destinationErr) {
		t.Fatalf("err = %v, want SshDestinationError", err)
	}
	if log := fake.readLog(); log != "" {
		t.Fatalf("ssh should not be spawned, log = %q", log)
	}
}

func TestCreateSshSessionPropagatesConnectionFailureCategory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake ssh shell script only runs on POSIX")
	}
	fake := installFakeSsh(t)
	ssh.ClearActiveSshSession()
	_ = os.Setenv("FAKE_SSH_ENSURE_FAIL", "Permission denied (publickey).")
	t.Cleanup(func() { _ = os.Unsetenv("FAKE_SSH_ENSURE_FAIL") })
	_, err := CreateSshSession("devbox", SshCliOptions{SSHBinary: fake.bin})
	var masterErr *ssh.SshMasterError
	if !errors.As(err, &masterErr) {
		t.Fatalf("err = %v, want SshMasterError", err)
	}
	if masterErr.Category != ssh.SshErrorAuth {
		t.Fatalf("category = %q, want auth", masterErr.Category)
	}
	if ssh.GetActiveSshSession() != nil {
		t.Fatal("active session should not be set on failure")
	}
}

func TestSshSlashHandlerStatusAndDisconnect(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake ssh shell script only runs on POSIX")
	}
	// shortcut: /ssh 斜杠命令处理器属于 batch 20（internal/cli/ui/commands/handlers），
	// 落盘后接回 handleSsh / handleIndex 的断言。
	t.Skip("skip: ui/commands/handlers/ssh.go (batch 20) 尚未落盘")
}

func TestSshIndexReportsUnavailableInSshSession(t *testing.T) {
	t.Skip("skip: ui/commands/handlers/codebase_index.go (batch 20) 尚未落盘")
}
