// 沙箱策略单测：级别解析、环境读取、bubblewrap 参数顺序与提示文案。
//
// 来源：extensions/cli/src/sandbox/policy.test.ts
package sandbox_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/sandbox"
)

func strPtr(s string) *string { return &s }

// policy 构造一份 workspace-write / network=true 的默认策略，overrides 逐项覆盖。
func policy(t *testing.T, overrides ...func(*sandbox.SandboxPolicy)) sandbox.SandboxPolicy {
	t.Helper()
	p := sandbox.SandboxPolicy{
		Level:     sandbox.SandboxLevelWorkspaceWrite,
		Network:   true,
		Workspace: t.TempDir(),
	}
	for _, override := range overrides {
		override(&p)
	}
	return p
}

// clearSandboxEnv 隔离环境变量，测试结束后恢复原值。
func clearSandboxEnv(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		previous, existed := os.LookupEnv(name)
		t.Cleanup(func() {
			if existed {
				_ = os.Setenv(name, previous)
			} else {
				_ = os.Unsetenv(name)
			}
		})
		_ = os.Unsetenv(name)
	}
}

func TestSandboxLevelFromEnvDefaultsToFullAccessAndParsesKnownLevels(t *testing.T) {
	clearSandboxEnv(t, "TNT_SANDBOX")
	cases := []struct {
		name  string
		value *string
		want  sandbox.SandboxLevel
	}{
		{"unset", nil, sandbox.SandboxLevelDangerFullAccess},
		{"nonsense", strPtr("nonsense"), sandbox.SandboxLevelDangerFullAccess},
		{"read-only", strPtr("read-only"), sandbox.SandboxLevelReadOnly},
		{"workspace-write", strPtr("workspace-write"), sandbox.SandboxLevelWorkspaceWrite},
		{"danger-full-access", strPtr("danger-full-access"), sandbox.SandboxLevelDangerFullAccess},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sandbox.SandboxLevelFromEnv(tc.value); got != tc.want {
				t.Fatalf("SandboxLevelFromEnv(%v) = %q, want %q", tc.value, got, tc.want)
			}
		})
	}
}

func TestSandboxPolicyFromEnvReadsLevelAndNetwork(t *testing.T) {
	clearSandboxEnv(t, "TNT_SANDBOX", "TNT_SANDBOX_NETWORK")
	ctx := context.Background()

	_ = os.Setenv("TNT_SANDBOX", "workspace-write")
	got := sandbox.SandboxPolicyFromEnv(ctx)
	if got.Level != sandbox.SandboxLevelWorkspaceWrite || !got.Network || got.Requested == nil || *got.Requested != "workspace-write" {
		t.Fatalf("workspace-write policy = %+v", got)
	}

	_ = os.Setenv("TNT_SANDBOX", "read-only")
	_ = os.Setenv("TNT_SANDBOX_NETWORK", "0")
	got = sandbox.SandboxPolicyFromEnv(ctx)
	if got.Level != sandbox.SandboxLevelReadOnly || got.Network || got.Requested == nil || *got.Requested != "read-only" {
		t.Fatalf("read-only policy = %+v", got)
	}

	_ = os.Unsetenv("TNT_SANDBOX")
	got = sandbox.SandboxPolicyFromEnv(ctx)
	if got.Level != sandbox.SandboxLevelDangerFullAccess || got.Requested != nil {
		t.Fatalf("default policy = %+v", got)
	}
}

func TestBubblewrapBinaryHonoursTNTBwrapOnlyWhenExecutable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("TS 用例以 it.runIf(process.platform === \"linux\") 只在 Linux 上跑")
	}
	clearSandboxEnv(t, "TNT_BWRAP")
	fake := filepath.Join(t.TempDir(), "tnt-fake-bwrap")
	if err := os.WriteFile(fake, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Setenv("TNT_BWRAP", fake)
	if got := sandbox.BubblewrapBinary(); got != nil {
		t.Fatalf("non-executable TNT_BWRAP = %q, want nil", *got)
	}
	if err := os.Chmod(fake, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := sandbox.BubblewrapBinary(); got == nil || *got != fake {
		t.Fatalf("executable TNT_BWRAP = %v, want %q", got, fake)
	}
}

func TestWrapWithSandboxLeavesCommandAloneAtFullAccessAndSaysWhy(t *testing.T) {
	wrapped, err := sandbox.WrapWithSandbox(
		context.Background(),
		"/bin/sh",
		[]string{"-c", "true"},
		strPtrPolicy(t, func(p *sandbox.SandboxPolicy) { p.Level = sandbox.SandboxLevelDangerFullAccess }),
		"/",
	)
	if err != nil {
		t.Fatal(err)
	}
	if wrapped.Command != "/bin/sh" || strings.Join(wrapped.Args, " ") != "-c true" || wrapped.Sandboxed {
		t.Fatalf("wrapped = %+v", wrapped)
	}
	if wrapped.Reason == nil || !strings.Contains(*wrapped.Reason, "danger-full-access") {
		t.Fatalf("reason = %v", wrapped.Reason)
	}
	if wrapped.Notice != nil {
		t.Fatalf("notice = %q, want nil", *wrapped.Notice)
	}
}

func TestWrapWithSandboxTellsUserWhenFullAccessAskedExplicitly(t *testing.T) {
	wrapped, err := sandbox.WrapWithSandbox(
		context.Background(),
		"/bin/sh",
		[]string{"-c", "true"},
		strPtrPolicy(t, func(p *sandbox.SandboxPolicy) {
			p.Level = sandbox.SandboxLevelDangerFullAccess
			p.Requested = strPtr("danger-full-access")
		}),
		"/",
	)
	if err != nil {
		t.Fatal(err)
	}
	if wrapped.Notice == nil || *wrapped.Notice != "[sandbox] "+*wrapped.Reason {
		t.Fatalf("notice = %v, reason = %v", wrapped.Notice, wrapped.Reason)
	}
	if !strings.Contains(*wrapped.Notice, "danger-full-access") {
		t.Fatalf("notice = %q", *wrapped.Notice)
	}
}

func TestWrapWithSandboxReportsUnknownLevelInsteadOfPretending(t *testing.T) {
	wrapped, err := sandbox.WrapWithSandbox(
		context.Background(),
		"/bin/sh",
		[]string{"-c", "true"},
		strPtrPolicy(t, func(p *sandbox.SandboxPolicy) {
			p.Level = sandbox.SandboxLevelDangerFullAccess
			p.Requested = strPtr("read-write")
		}),
		"/",
	)
	if err != nil {
		t.Fatal(err)
	}
	if wrapped.Sandboxed {
		t.Fatal("unknown level must not be reported as sandboxed")
	}
	want := `TNT_SANDBOX="read-write" is not a known sandbox level, so the command runs with full access to the filesystem.`
	if wrapped.Reason == nil || *wrapped.Reason != want {
		t.Fatalf("reason = %v, want %q", wrapped.Reason, want)
	}
	if wrapped.Notice == nil || *wrapped.Notice != "[sandbox] "+*wrapped.Reason {
		t.Fatalf("notice = %v", wrapped.Notice)
	}
}

func TestWrapWithSandboxRefusesWhenTNTBwrapIsNotExecutable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("TS 用例以 it.runIf(process.platform === \"linux\") 只在 Linux 上跑")
	}
	clearSandboxEnv(t, "TNT_BWRAP", "TNT_SANDBOX_ALLOW_DEGRADE")
	missing := filepath.Join(t.TempDir(), "tnt-missing-bwrap")
	_ = os.Setenv("TNT_BWRAP", missing)

	_, err := sandbox.WrapWithSandbox(
		context.Background(),
		"/bin/sh",
		[]string{"-c", "true"},
		strPtrPolicy(t, func(p *sandbox.SandboxPolicy) {
			p.Level = sandbox.SandboxLevelReadOnly
			p.Requested = strPtr("read-only")
		}),
		"",
	)
	if err == nil || !strings.Contains(err.Error(), "not an executable bubblewrap binary") || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("err = %v", err)
	}

	_ = os.Setenv("TNT_SANDBOX_ALLOW_DEGRADE", "1")
	wrapped, err := sandbox.WrapWithSandbox(
		context.Background(),
		"/bin/sh",
		[]string{"-c", "true"},
		strPtrPolicy(t, func(p *sandbox.SandboxPolicy) {
			p.Level = sandbox.SandboxLevelReadOnly
			p.Requested = strPtr("read-only")
		}),
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	if wrapped.Sandboxed {
		t.Fatal("degraded run must not be reported as sandboxed")
	}
	if wrapped.Reason == nil || !strings.Contains(*wrapped.Reason, `TNT_BWRAP="`+missing+`" is not an executable bubblewrap binary`) {
		t.Fatalf("reason = %v", wrapped.Reason)
	}
	if wrapped.Notice == nil || *wrapped.Notice != "[sandbox] "+*wrapped.Reason {
		t.Fatalf("notice = %v", wrapped.Notice)
	}
}

func TestWrapWithSandboxExplainsLinuxOnlyOnOtherPlatforms(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("TS 用例以 it.skipIf(process.platform === \"linux\") 只在非 Linux 上跑")
	}
	clearSandboxEnv(t, "TNT_BWRAP", "TNT_SANDBOX_ALLOW_DEGRADE")

	_, err := sandbox.WrapWithSandbox(
		context.Background(),
		"/bin/sh",
		[]string{"-c", "true"},
		strPtrPolicy(t, func(p *sandbox.SandboxPolicy) {
			p.Level = sandbox.SandboxLevelReadOnly
			p.Requested = strPtr("read-only")
		}),
		"",
	)
	if err == nil || !strings.Contains(err.Error(), "only available on Linux") || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("err = %v", err)
	}

	_ = os.Setenv("TNT_SANDBOX_ALLOW_DEGRADE", "1")
	wrapped, err := sandbox.WrapWithSandbox(
		context.Background(),
		"/bin/sh",
		[]string{"-c", "true"},
		strPtrPolicy(t, func(p *sandbox.SandboxPolicy) {
			p.Level = sandbox.SandboxLevelReadOnly
			p.Requested = strPtr("read-only")
		}),
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	if wrapped.Sandboxed {
		t.Fatal("degraded run must not be reported as sandboxed")
	}
	if wrapped.Reason == nil || !strings.Contains(*wrapped.Reason, "Linux") {
		t.Fatalf("reason = %v", wrapped.Reason)
	}
	if wrapped.Notice == nil || *wrapped.Notice != "[sandbox] "+*wrapped.Reason {
		t.Fatalf("notice = %v", wrapped.Notice)
	}
}

func TestSandboxNoticeReportsOnlyWhenLevelWasNamed(t *testing.T) {
	unnamed := policy(t, func(p *sandbox.SandboxPolicy) { p.Level = sandbox.SandboxLevelReadOnly })
	if got := sandbox.SandboxNotice(unnamed, "why"); got != nil {
		t.Fatalf("unnamed level notice = %q, want nil", *got)
	}
	named := policy(t, func(p *sandbox.SandboxPolicy) {
		p.Level = sandbox.SandboxLevelReadOnly
		p.Requested = strPtr("read-only")
	})
	if got := sandbox.SandboxNotice(named, "why"); got == nil || *got != "[sandbox] why" {
		t.Fatalf("named level notice = %v", got)
	}
}

func TestWithSandboxNoticePrefersNoticeOnlyWhenPresent(t *testing.T) {
	if got := sandbox.WithSandboxNotice(nil, "hello"); got != "hello" {
		t.Fatalf("nil notice = %q", got)
	}
	if got := sandbox.WithSandboxNotice(strPtr("[sandbox] x"), "hello"); got != "[sandbox] x\nhello" {
		t.Fatalf("notice = %q", got)
	}
}

func TestWithSandboxNoticeOnAppliesToValuesAndErrors(t *testing.T) {
	if got, err := sandbox.WithSandboxNoticeOn(strPtr("[sandbox] x"), "hello", nil); err != nil || got != "[sandbox] x\nhello" {
		t.Fatalf("resolved = %q, %v", got, err)
	}
	if got, err := sandbox.WithSandboxNoticeOn(nil, "hello", nil); err != nil || got != "hello" {
		t.Fatalf("no notice = %q, %v", got, err)
	}
	if _, err := sandbox.WithSandboxNoticeOn(strPtr("[sandbox] x"), "", errors.New("failed")); err == nil || err.Error() != "[sandbox] x\nfailed" {
		t.Fatalf("rejected = %v", err)
	}
	if _, err := sandbox.WithSandboxNoticeOn(nil, "", errors.New("failed")); err == nil || err.Error() != "failed" {
		t.Fatalf("rejected without notice = %v", err)
	}
	_, err := sandbox.WithSandboxNoticeOn(strPtr("[sandbox] x"), "", errors.New("it failed"))
	if err == nil || err.Error() != "[sandbox] x\nit failed" {
		t.Fatalf("error message = %v", err)
	}
}

// strPtrPolicy 构造覆盖后的策略指针，供 WrapWithSandbox 使用。
func strPtrPolicy(t *testing.T, overrides ...func(*sandbox.SandboxPolicy)) *sandbox.SandboxPolicy {
	t.Helper()
	p := policy(t, overrides...)
	return &p
}

func TestBuildSandboxArgsMountsWorkspaceReadOnlyAtReadOnly(t *testing.T) {
	sample := policy(t, func(p *sandbox.SandboxPolicy) { p.Level = sandbox.SandboxLevelReadOnly })
	args := sandbox.BuildSandboxArgs(sample, sample.Workspace)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--ro-bind "+sample.Workspace+" "+sample.Workspace) {
		t.Fatalf("args miss ro-bind: %s", joined)
	}
	if strings.Contains(joined, "--bind "+sample.Workspace+" "+sample.Workspace) {
		t.Fatalf("args must not contain writable bind: %s", joined)
	}
	if !containsArg(args, "--unshare-all") || !containsArg(args, "--share-net") {
		t.Fatalf("args = %v", args)
	}
}

func TestBuildSandboxArgsMountsWorkspaceWritableAtWorkspaceWrite(t *testing.T) {
	sample := policy(t)
	args := sandbox.BuildSandboxArgs(sample, sample.Workspace)
	if !strings.Contains(strings.Join(args, " "), "--bind "+sample.Workspace+" "+sample.Workspace) {
		t.Fatalf("args = %v", args)
	}
}

func TestBuildSandboxArgsDropsNetworkNamespaceWhenNetworkOff(t *testing.T) {
	sample := policy(t, func(p *sandbox.SandboxPolicy) { p.Network = false })
	args := sandbox.BuildSandboxArgs(sample, sample.Workspace)
	if !containsArg(args, "--unshare-all") {
		t.Fatalf("args = %v", args)
	}
	if containsArg(args, "--share-net") {
		t.Fatalf("network-off args must not share net: %v", args)
	}
}

func TestBuildSandboxArgsBindsRootBeforeProcDevTmpAndWorkspace(t *testing.T) {
	sample := policy(t)
	args := sandbox.BuildSandboxArgs(sample, sample.Workspace)
	rootBind := indexOfArg(args, "--ro-bind", 0)
	if rootBind < 0 || strings.Join(args[rootBind:rootBind+3], " ") != "--ro-bind / /" {
		t.Fatalf("root bind = %v", args)
	}
	proc := indexOfArg(args, "--proc", 0)
	dev := indexOfArg(args, "--dev", 0)
	tmp := indexOfArg(args, "--tmpfs", 0)
	workspaceBind := -1
	for i, arg := range args {
		if arg == "--bind" && i+1 < len(args) && args[i+1] == sample.Workspace {
			workspaceBind = i
			break
		}
	}
	if rootBind >= proc || rootBind >= dev || proc >= tmp || dev >= tmp {
		t.Fatalf("bind order wrong: %v", args)
	}
	if strings.Join(args[tmp:tmp+2], " ") != "--tmpfs /tmp" || tmp >= workspaceBind {
		t.Fatalf("tmpfs order wrong: %v", args)
	}
	if !containsArg(args, "--die-with-parent") || !containsArg(args, "--new-session") {
		t.Fatalf("args = %v", args)
	}
}

func TestBuildSandboxArgsChangesIntoGivenCwdAndEndsOptionsBeforeCommand(t *testing.T) {
	sample := policy(t)
	args := append(sandbox.BuildSandboxArgs(sample, "/some/other/dir"), "/bin/sh", "-c", "true")
	chdir := indexOfArg(args, "--chdir", 0)
	if chdir < 0 || args[chdir+1] != "/some/other/dir" {
		t.Fatalf("args = %v", args)
	}
	separator := indexOfArg(args, "--", 0)
	if strings.Join(args[separator+1:], " ") != "/bin/sh -c true" {
		t.Fatalf("args after -- = %v", args[separator+1:])
	}
}

func TestWrapWithSandboxWithBubblewrapPresentRunsShellAfterSeparator(t *testing.T) {
	bwrap := sandbox.BubblewrapBinary()
	if bwrap == nil {
		t.Skip("TS 用例以 describe.skipIf(!bwrap) 在无 bubblewrap 时跳过")
	}
	sample := policy(t, func(p *sandbox.SandboxPolicy) { p.Level = sandbox.SandboxLevelReadOnly })
	wrapped, err := sandbox.WrapWithSandbox(context.Background(), "/bin/sh", []string{"-c", "true"}, &sample, "")
	if err != nil {
		t.Fatal(err)
	}
	if !wrapped.Sandboxed || wrapped.Command != *bwrap || wrapped.Notice != nil {
		t.Fatalf("wrapped = %+v", wrapped)
	}
	separator := indexOfArg(wrapped.Args, "--", 0)
	if strings.Join(wrapped.Args[separator+1:], " ") != "/bin/sh -c true" {
		t.Fatalf("args after -- = %v", wrapped.Args[separator+1:])
	}
}

func containsArg(args []string, target string) bool {
	return indexOfArg(args, target, 0) >= 0
}

// indexOfArg 从 from 开始找目标参数的位置；找不到返回 -1。
func indexOfArg(args []string, target string, from int) int {
	for i := from; i < len(args); i++ {
		if args[i] == target {
			return i
		}
	}
	return -1
}
