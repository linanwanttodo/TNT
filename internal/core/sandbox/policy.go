// 沙箱策略：把 TNT_SANDBOX / TNT_SANDBOX_NETWORK / TNT_BWRAP 解析成一次运行的
// 文件系统与网络姿态，并据此拼出 bubblewrap 启动参数或给出“未加沙箱”的原因提示。
//
// 来源：core/sandbox/policy.ts
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SandboxLevel 是一次运行可选的三种文件系统姿态之一。
//
//   - read-only：工作区只读挂载。
//   - workspace-write：工作区可写，其余文件系统只读。
//   - danger-full-access：不加沙箱，沿用历史行为。
type SandboxLevel string

const (
	SandboxLevelReadOnly         SandboxLevel = "read-only"
	SandboxLevelWorkspaceWrite   SandboxLevel = "workspace-write"
	SandboxLevelDangerFullAccess SandboxLevel = "danger-full-access"
)

// SandboxPolicy 是一次运行采用的沙箱策略。
type SandboxPolicy struct {
	Level     SandboxLevel
	Network   bool
	Workspace string
	// WritableRoots 是工作区之外经 Write(...) 授权扩张出的可写根。
	WritableRoots []string
	// Requested 是环境变量显式点名的级别（nil 表示没点名）。
	//
	// 没点名级别的运行走默认姿态（完全访问），本来就没有沙箱可失去，所以不向用户报告；
	// 点名了级别说明用户有预期，工具结果里要写清实际拿到的是什么姿态。
	Requested *string
}

// SandboxLevelFromEnv 解析级别；nil 时读取 TNT_SANDBOX。
// 未知值与未设置一律回退到 danger-full-access。
func SandboxLevelFromEnv(value *string) SandboxLevel {
	if value == nil {
		value = envLookup("TNT_SANDBOX")
	}
	if value == nil {
		return SandboxLevelDangerFullAccess
	}
	switch *value {
	case string(SandboxLevelReadOnly):
		return SandboxLevelReadOnly
	case string(SandboxLevelWorkspaceWrite):
		return SandboxLevelWorkspaceWrite
	case string(SandboxLevelDangerFullAccess):
		return SandboxLevelDangerFullAccess
	default:
		return SandboxLevelDangerFullAccess
	}
}

// envLookup 读取环境变量；未设置时返回 nil，以区分“没设置”和“空串”。
func envLookup(key string) *string {
	value, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	return &value
}

// SandboxPolicyFromEnv 从环境变量组装当前策略。
func SandboxPolicyFromEnv(ctx context.Context) SandboxPolicy {
	configured := envLookup("TNT_SANDBOX")
	var requested *string
	if configured != nil && *configured != "" {
		requested = configured
	}
	workspace := util.WorkspaceRoot(ctx)
	return SandboxPolicy{
		Level:         SandboxLevelFromEnv(configured),
		Network:       os.Getenv("TNT_SANDBOX_NETWORK") != "0",
		Workspace:     workspace,
		WritableRoots: DynamicWritableRoots(workspace),
		Requested:     requested,
	}
}

var bubblewrapCandidates = []string{
	"/usr/bin/bwrap",
	"/bin/bwrap",
	"/usr/local/bin/bwrap",
}

// BubblewrapBinary 返回 bubblewrap 可执行文件路径；本平台没有后端时返回 nil。
func BubblewrapBinary() *string {
	if runtime.GOOS != "linux" {
		return nil
	}
	if configured := os.Getenv("TNT_BWRAP"); configured != "" {
		if isExecutable(configured) {
			return &configured
		}
		return nil
	}
	for _, candidate := range bubblewrapCandidates {
		if isExecutable(candidate) {
			c := candidate
			return &c
		}
	}
	return nil
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// SandboxedCommand 是包裹后的命令：要么是 bubblewrap + 原命令，要么原命令加原因提示。
type SandboxedCommand struct {
	Command string
	Args    []string
	// Sandboxed 表示命令是否确实跑在沙箱里。
	Sandboxed bool
	// Reason 是没加沙箱的原因，调用方要转告用户。
	Reason *string
	// Notice 是没加沙箱时展示给用户的一行提示。
	Notice *string
}

// BuildSandboxArgs 构造强制给定策略的 bubblewrap 参数。
//
// 只读根放在最前面，因为 bubblewrap 按顺序应用 bind，后一次 bind 同一路径才生效：
// 若根目录在 /proc、/dev 之后绑定，宿主自己的 /proc 和 /dev 会盖掉沙箱里的，
// 既把宿主进程暴露给命令，又让 /dev 不可写。工作区同理绑在根之后，它才是让工作区
// 可写的那次 bind，必须是对该路径的最终决定。/tmp 的私有 tmpfs 夹在两者之间：
// 临时文件留在沙箱内，而位于 /tmp 下的工作区仍能在之后拿到自己的 bind。
func BuildSandboxArgs(policy SandboxPolicy, cwd string) []string {
	workspaceBind := "--bind"
	if policy.Level == SandboxLevelReadOnly {
		workspaceBind = "--ro-bind"
	}
	args := []string{
		"--die-with-parent",
		"--new-session",
		"--unshare-all",
	}
	if policy.Network {
		args = append(args, "--share-net")
	}
	args = append(args,
		"--ro-bind", "/", "/",
		"--proc", "/proc",
		"--dev", "/dev",
		"--tmpfs", "/tmp",
		workspaceBind, policy.Workspace, policy.Workspace,
	)
	// 只有工作区可写档才把授权扩张出的可写根按写权限绑进沙箱。
	if policy.Level == SandboxLevelWorkspaceWrite {
		for _, root := range policy.WritableRoots {
			if root == "" || root == policy.Workspace {
				continue
			}
			args = append(args, "--bind", root, root)
		}
	}
	args = append(args,
		"--chdir", cwd,
		"--",
	)
	return args
}

// SandboxNotice 返回提示“命令没有跑在要求的沙箱里”的一行文本；
// 运行没有点名级别时返回 nil。
func SandboxNotice(policy SandboxPolicy, detail string) *string {
	if policy.Requested == nil || *policy.Requested == "" {
		return nil
	}
	notice := "[sandbox] " + detail
	return &notice
}

// WrapWithSandbox 按策略级别把 shell 调用包进 bubblewrap。
//
// danger-full-access、缺少 bubblewrap 二进制、或非 Linux 平台时，原样返回命令并给出原因，
// 让调用方告诉用户沙箱没生效，而不是悄悄假装生效。policy 为 nil 时取当前环境策略，
// cwd 为空时取 policy.Workspace。
func WrapWithSandbox(
	ctx context.Context,
	shell string,
	shellArgs []string,
	policy *SandboxPolicy,
	cwd string,
) (SandboxedCommand, error) {
	if policy == nil {
		computed := SandboxPolicyFromEnv(ctx)
		policy = &computed
	}
	if cwd == "" {
		cwd = policy.Workspace
	}
	if policy.Level == SandboxLevelDangerFullAccess {
		reason := "the sandbox level is danger-full-access, so the command runs with full access to the filesystem."
		if policy.Requested != nil && *policy.Requested != "" && *policy.Requested != string(SandboxLevelDangerFullAccess) {
			reason = fmt.Sprintf(
				"TNT_SANDBOX=%q is not a known sandbox level, so the command runs with full access to the filesystem.",
				*policy.Requested,
			)
		}
		return SandboxedCommand{
			Command:   shell,
			Args:      shellArgs,
			Sandboxed: false,
			Reason:    &reason,
			Notice:    SandboxNotice(*policy, reason),
		}, nil
	}
	bwrap := BubblewrapBinary()
	if bwrap == nil {
		platformReason := "the sandbox backend is only available on Linux for now"
		if runtime.GOOS == "linux" {
			if configured := os.Getenv("TNT_BWRAP"); configured != "" {
				platformReason = fmt.Sprintf("TNT_BWRAP=%q is not an executable bubblewrap binary", configured)
			} else {
				platformReason = "bubblewrap is not available"
			}
		}
		// 要求隔离的运行不能悄悄退化成完全访问：默认失败关闭，
		// 除非运维用 TNT_SANDBOX_ALLOW_DEGRADE=1 明确接受降级。
		if os.Getenv("TNT_SANDBOX_ALLOW_DEGRADE") != "1" {
			return SandboxedCommand{}, fmt.Errorf(
				"Sandbox level %q was requested but %s, so the command is refused. Install bubblewrap, set TNT_BWRAP to a working binary, or set TNT_SANDBOX_ALLOW_DEGRADE=1 to run without confinement.",
				policy.Level, platformReason,
			)
		}
		reason := platformReason + ", so the command runs without the sandbox."
		return SandboxedCommand{
			Command:   shell,
			Args:      shellArgs,
			Sandboxed: false,
			Reason:    &reason,
			Notice:    SandboxNotice(*policy, reason),
		}, nil
	}
	args := append(BuildSandboxArgs(*policy, cwd), shell)
	args = append(args, shellArgs...)
	return SandboxedCommand{
		Command:   *bwrap,
		Args:      args,
		Sandboxed: true,
	}, nil
}

// WithSandboxNotice 把沙箱提示放在命令输出前面；没有提示时输出原样返回。
func WithSandboxNotice(notice *string, output string) string {
	if notice == nil || *notice == "" {
		return output
	}
	return *notice + "\n" + output
}

// WithSandboxNoticeOn 是给已结算（值 + 错误）结果的 WithSandboxNotice：
// 值会加前缀，错误消息同样加前缀后返回。
func WithSandboxNoticeOn(notice *string, value string, err error) (string, error) {
	if notice == nil || *notice == "" {
		return value, err
	}
	if err != nil {
		return value, errors.New(WithSandboxNotice(notice, err.Error()))
	}
	return WithSandboxNotice(notice, value), nil
}

// UnappliedSandboxNotice 是给无法自行套沙箱的命令路径（如编辑器客户端持有的终端）用的提示。
func UnappliedSandboxNotice(ctx context.Context, detail string) *string {
	policy := SandboxPolicyFromEnv(ctx)
	return SandboxNotice(policy, detail)
}
