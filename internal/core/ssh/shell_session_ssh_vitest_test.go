// 文件用途：SSH 持久 shell 测试：远端目录执行、cwd 保持、连接丢失上报与
// 重连后恢复 cwd（不重放命令、清空导出变量）。
// 来源：core/ssh/shellSession.ssh.vitest.ts
package ssh

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

const sshShellTestTimeout = 15000

func setupShellSession(t *testing.T, remoteCwd string) (*tools.ShellSession, *SshMaster, *fakeSshRuntime, string) {
	t.Helper()
	fake := installFakeSsh(t)
	target := remoteCwd
	if target == "" {
		target = t.TempDir()
	}
	master, err := NewSshMaster(SshMasterOptions{Destination: "testhost", SSHBinary: fake.Bin})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	session := tools.NewShellSessionWithTransport(target, CreateSshShellTransport(master, cwd))
	t.Cleanup(func() {
		session.Dispose()
		_ = master.Exit()
		fake.Cleanup()
		tools.ResetShellSessionsForTests()
	})
	return session, master, fake, target
}

func TestSSHPersistentShellKeepsCwd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SSH persistent shell tests skipped on win32")
	}
	session, master, fake, remoteCwd := setupShellSession(t, "")
	first := session.Run("pwd", tools.ShellRunOptions{TimeoutMs: sshShellTestTimeout})
	if first.ExitCode == nil || *first.ExitCode != 0 {
		t.Fatalf("pwd exit code = %v, output=%s", first.ExitCode, first.Output)
	}
	if strings.TrimSpace(first.Output) != remoteCwd {
		t.Fatalf("pwd = %q, want %q", strings.TrimSpace(first.Output), remoteCwd)
	}
	sub := t.TempDir()
	cd := session.Run("cd "+strconv.Quote(sub), tools.ShellRunOptions{TimeoutMs: sshShellTestTimeout})
	if cd.ExitCode == nil || *cd.ExitCode != 0 {
		t.Fatalf("cd exit code = %v", cd.ExitCode)
	}
	if cd.Cwd != sub {
		t.Fatalf("cd cwd = %q, want %q", cd.Cwd, sub)
	}
	again := session.Run("pwd", tools.ShellRunOptions{TimeoutMs: sshShellTestTimeout})
	if strings.TrimSpace(again.Output) != sub {
		t.Fatalf("pwd after cd = %q, want %q", strings.TrimSpace(again.Output), sub)
	}
	log := fake.ReadLog()
	spawns := 0
	for _, line := range strings.Split(log, "\n") {
		if containsField(line, "-fN") {
			spawns++
		}
	}
	if spawns != 1 {
		t.Fatalf("expected one master spawn, got %d", spawns)
	}
	if !strings.Contains(log, "ControlPath="+master.SocketPath) {
		t.Fatalf("log missing ControlPath: %s", log)
	}
}

func TestSSHPersistentShellReportsLostConnectionAndRestoresCwd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SSH persistent shell tests skipped on win32")
	}
	session, _, fake, remoteCwd := setupShellSession(t, "")
	marker := filepath.Join(fake.Dir, "replayed.log")

	setupResult := session.Run(`export TNT_SSH_TEST_VAR=kept; cd `+strconv.Quote(remoteCwd), tools.ShellRunOptions{TimeoutMs: sshShellTestTimeout})
	if setupResult.ExitCode == nil || *setupResult.ExitCode != 0 {
		t.Fatalf("setup exit code = %v", setupResult.ExitCode)
	}
	dropped := session.Run(`echo before; echo ran >> `+strconv.Quote(marker)+`; kill -9 $$`, tools.ShellRunOptions{TimeoutMs: sshShellTestTimeout})
	if !dropped.ConnectionLost {
		t.Fatalf("expected connectionLost, output=%s", dropped.Output)
	}
	if dropped.ExitCode != nil {
		t.Fatalf("expected nil exit code, got %d", *dropped.ExitCode)
	}
	if !strings.Contains(dropped.Output, "before") {
		t.Errorf("dropped output missing before: %s", dropped.Output)
	}
	if !strings.Contains(dropped.Output, "SSH connection to testhost lost; the command's outcome is unknown") {
		t.Errorf("dropped output missing lost message: %s", dropped.Output)
	}

	restarted := session.Run("pwd", tools.ShellRunOptions{TimeoutMs: sshShellTestTimeout})
	if restarted.ExitCode == nil || *restarted.ExitCode != 0 {
		t.Fatalf("restarted exit code = %v", restarted.ExitCode)
	}
	notice := "remote shell restarted; cwd restored to " + remoteCwd + "; exported variables were reset"
	if !strings.Contains(restarted.Output, notice) {
		t.Errorf("restarted output missing notice: %s", restarted.Output)
	}
	if !strings.Contains(restarted.Output, remoteCwd) {
		t.Errorf("restarted output missing cwd: %s", restarted.Output)
	}

	envValue := session.Run(`printf %s "$TNT_SSH_TEST_VAR"`, tools.ShellRunOptions{TimeoutMs: sshShellTestTimeout})
	if envValue.Output != "" {
		t.Errorf("exported variable should be reset, got %q", envValue.Output)
	}

	runs := strings.Split(strings.TrimSpace(readFileOrEmpty(marker)), "\n")
	if len(runs) != 1 || runs[0] != "ran" {
		t.Errorf("command should not be replayed, marker=%q", readFileOrEmpty(marker))
	}
}

func TestSSHPersistentShellSurfacesFailedReconnect(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SSH persistent shell tests skipped on win32")
	}
	session, master, _, _ := setupShellSession(t, "")
	ok := session.Run("pwd", tools.ShellRunOptions{TimeoutMs: sshShellTestTimeout})
	if ok.ExitCode == nil || *ok.ExitCode != 0 {
		t.Fatalf("pwd exit code = %v", ok.ExitCode)
	}
	_ = master.Exit()
	_ = os.Setenv("FAKE_SSH_ENSURE_FAIL", "Permission denied (publickey).")
	failed := session.Run("pwd", tools.ShellRunOptions{TimeoutMs: sshShellTestTimeout})
	_ = os.Unsetenv("FAKE_SSH_ENSURE_FAIL")
	if !failed.ConnectionLost {
		t.Fatalf("expected connectionLost, output=%s", failed.Output)
	}
	if !strings.Contains(failed.Output, "SSH authentication to testhost failed") {
		t.Errorf("failed output missing auth hint: %s", failed.Output)
	}
	recovered := session.Run("pwd", tools.ShellRunOptions{TimeoutMs: sshShellTestTimeout})
	if recovered.ExitCode == nil || *recovered.ExitCode != 0 {
		t.Fatalf("recovered exit code = %v", recovered.ExitCode)
	}
	if !strings.Contains(recovered.Output, "remote shell restarted") {
		t.Errorf("recovered output missing restart notice: %s", recovered.Output)
	}
}
