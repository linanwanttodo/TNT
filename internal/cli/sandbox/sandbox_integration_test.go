// bubblewrap 真实生效的集成测试：只读/可写边界、PID 命名空间、私有 /tmp 与网络命名空间。
// 机器上 bubblewrap 跑不起来时整组跳过（与 TS 的 describe.skipIf(!usable) 一致）。
//
// 来源：extensions/cli/src/sandbox/sandbox.integration.test.ts
package sandbox_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/sandbox"
)

// bubblewrapProbeArgs 是一段固定的最小调用，只用来问“这台机器能不能跑 bubblewrap”。
// 它刻意独立于 BuildSandboxArgs：参数构造回归会让下面的强制用例失败，而不是被静默跳过。
func bubblewrapProbeArgs(workspace string) []string {
	return []string{
		"--die-with-parent",
		"--new-session",
		"--unshare-all",
		"--ro-bind", "/", "/",
		"--proc", "/proc",
		"--dev", "/dev",
		"--ro-bind", workspace, workspace,
		"--chdir", workspace,
		"--",
	}
}

var (
	usableOnce   sync.Once
	usableResult bool
)

func sandboxUsable() bool {
	usableOnce.Do(func() {
		bwrap := sandbox.BubblewrapBinary()
		if bwrap == nil {
			return
		}
		probe := sandbox.SandboxPolicy{
			Level:     sandbox.SandboxLevelReadOnly,
			Network:   true,
			Workspace: os.TempDir(),
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		args := append(bubblewrapProbeArgs(probe.Workspace), "/bin/true")
		cmd := exec.CommandContext(ctx, *bwrap, args...)
		usableResult = cmd.Run() == nil
	})
	return usableResult
}

func requireSandboxUsable(t *testing.T) {
	t.Helper()
	if !sandboxUsable() {
		t.Skip("TS 用例以 describe.skipIf(!usable) 在 bubblewrap 不可用时跳过")
	}
}

// runSandbox 用策略包裹 /bin/sh -c command 并执行它。
func runSandbox(t *testing.T, sample sandbox.SandboxPolicy, command string) (int, string) {
	t.Helper()
	wrapped, err := sandbox.WrapWithSandbox(context.Background(), "/bin/sh", []string{"-c", command}, &sample, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, wrapped.Command, wrapped.Args...)
	out, err := cmd.Output()
	status := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			status = exitErr.ExitCode()
		} else {
			t.Fatalf("run sandboxed command: %v", err)
		}
	}
	return status, string(out)
}

func TestSandboxReadOnlyRefusesWritesInsideAndOutsideWorkspace(t *testing.T) {
	requireSandboxUsable(t)
	sample := policy(t, func(p *sandbox.SandboxPolicy) { p.Level = sandbox.SandboxLevelReadOnly })
	outside := t.TempDir()
	seed := filepath.Join(sample.Workspace, "seed.txt")
	inside := filepath.Join(sample.Workspace, "inside.txt")
	outsideFile := filepath.Join(outside, "outside.txt")
	if err := os.WriteFile(seed, []byte("seed\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	status, stdout := runSandbox(t, sample,
		"printf x > '"+inside+"' || echo INSIDE-DENIED; printf y > '"+outsideFile+"' || echo OUTSIDE-DENIED; cat '"+seed+"'")

	if status != 0 {
		t.Fatalf("status = %d", status)
	}
	for _, want := range []string{"INSIDE-DENIED", "OUTSIDE-DENIED", "seed"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout %q missing %q", stdout, want)
		}
	}
	if _, err := os.Stat(inside); err == nil {
		t.Fatal("inside.txt must not exist")
	}
	if _, err := os.Stat(outsideFile); err == nil {
		t.Fatal("outside.txt must not exist")
	}
}

func TestSandboxWorkspaceWriteAllowsInsideWritesButNotOutside(t *testing.T) {
	requireSandboxUsable(t)
	sample := policy(t)
	outside := t.TempDir()
	inside := filepath.Join(sample.Workspace, "inside.txt")
	outsideFile := filepath.Join(outside, "outside.txt")

	status, stdout := runSandbox(t, sample,
		"printf hello > '"+inside+"' && echo INSIDE-OK; printf y > '"+outsideFile+"' || echo OUTSIDE-DENIED")

	if status != 0 {
		t.Fatalf("status = %d", status)
	}
	for _, want := range []string{"INSIDE-OK", "OUTSIDE-DENIED"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout %q missing %q", stdout, want)
		}
	}
	contents, err := os.ReadFile(inside)
	if err != nil || string(contents) != "hello" {
		t.Fatalf("inside.txt = %q, %v", contents, err)
	}
	if _, err := os.Stat(outsideFile); err == nil {
		t.Fatal("outside.txt must not exist")
	}
}

func TestSandboxGivesCommandOwnPIDNamespaceAndWritableDevNull(t *testing.T) {
	requireSandboxUsable(t)
	if runtime.GOOS != "linux" {
		t.Skip("读取 /proc/self/ns/pid 仅限 Linux")
	}
	sample := policy(t)

	status, stdout := runSandbox(t, sample,
		"printf ok > /dev/null && echo DEVNULL-OK; readlink /proc/self/ns/pid")

	if status != 0 {
		t.Fatalf("status = %d", status)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) < 2 || lines[0] != "DEVNULL-OK" || lines[1] == "" {
		t.Fatalf("stdout = %q", stdout)
	}
	hostNamespace, err := os.Readlink("/proc/self/ns/pid")
	if err != nil {
		t.Fatal(err)
	}
	if lines[1] == hostNamespace {
		t.Fatalf("pid namespace %q must differ from host %q", lines[1], hostNamespace)
	}
}

func TestSandboxHidesHostProcessesAndKeepsPrivateWritableTmp(t *testing.T) {
	requireSandboxUsable(t)
	if runtime.GOOS != "linux" {
		t.Skip("读取 /proc/<pid> 仅限 Linux")
	}
	sample := policy(t)
	probe := filepath.Join(os.TempDir(), "tnt-sandbox-private-tmp-"+strconv.Itoa(os.Getpid()))

	status, stdout := runSandbox(t, sample,
		"test -d /proc/"+strconv.Itoa(os.Getpid())+" && echo HOST-PID-VISIBLE || echo HOST-PID-HIDDEN; printf t > '"+probe+"' && echo TMP-OK")

	if status != 0 {
		t.Fatalf("status = %d", status)
	}
	for _, want := range []string{"HOST-PID-HIDDEN", "TMP-OK"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout %q missing %q", stdout, want)
		}
	}
	// 文件落在沙箱自己的 tmpfs 里，宿主看不到。
	if _, err := os.Stat(probe); err == nil {
		t.Fatal("probe file must not land on the host")
	}
}

func TestSandboxSharesHostNetworkOnlyWhenNetworkIsOn(t *testing.T) {
	requireSandboxUsable(t)
	if runtime.GOOS != "linux" {
		t.Skip("读取 /proc/self/ns/net 仅限 Linux")
	}
	hostNetwork, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}

	shared := policy(t)
	status, stdout := runSandbox(t, shared, "readlink /proc/self/ns/net")
	if status != 0 || strings.TrimSpace(stdout) != hostNetwork {
		t.Fatalf("shared network status=%d stdout=%q want %q", status, stdout, hostNetwork)
	}

	isolated := policy(t, func(p *sandbox.SandboxPolicy) { p.Network = false })
	status, stdout = runSandbox(t, isolated, "readlink /proc/self/ns/net")
	if status != 0 {
		t.Fatalf("isolated network status = %d", status)
	}
	if strings.TrimSpace(stdout) == hostNetwork {
		t.Fatalf("isolated network namespace must differ from host %q", hostNetwork)
	}
}
