// 会话房间的 CLI 宿主适配器：成员就是一次原生子代理派发。房间给出的提示词
// （看板 + 同步后的正文）是任务书，子代理最终消息是回传的结论正文；过程中流式
// 输出的内容（含工具结果）只作为 processLog 归档，绝不进入其他成员的上下文。
//
// 来源：extensions/cli/src/meeting/memberRunner.ts
package meeting

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// 会议成员的共享契约（core/meeting/types.ts 的最小 Go 镜像）。
type MeetingMember struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	Status       string `json:"status"`
	SessionID    string `json:"sessionId,omitempty"`
	RoundsSpoken int    `json:"roundsSpoken"`
	Kind         string `json:"kind,omitempty"`
	KernelID     string `json:"kernelId,omitempty"`
	KernelName   string `json:"kernelName,omitempty"`
	WorktreePath string `json:"worktreePath,omitempty"`
	Branch       string `json:"branch,omitempty"`
	Failure      string `json:"failure,omitempty"`
}

// MemberUsage 是成员一次运行的用量。
type MemberUsage struct {
	Tokens int     `json:"tokens,omitempty"`
	Usd    float64 `json:"usd,omitempty"`
}

// MemberRunResult 是成员一次运行的结论。
type MemberRunResult struct {
	Body       string
	SessionID  string
	Usage      *MemberUsage
	ProcessLog string
}

// PermissionOption 是成员权限问题的选项。
type PermissionOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind,omitempty"`
}

// PermissionAsk 是成员向宿主提出的权限问题。
type PermissionAsk struct {
	Title   string
	Detail  string
	Options []PermissionOption
}

// MemberRunContext 是房间发给成员的运行上下文。
type MemberRunContext struct {
	RequestPermission func(ctx context.Context, ask PermissionAsk) (string, error)
}

// MemberRunner 是宿主提供的成员执行函数。
type MemberRunner func(member MeetingMember, prompt string, signal context.Context, runCtx *MemberRunContext) (MemberRunResult, error)

// 进程细节只供查看，不长期保留。
const maxProcessLogChars = 32 * 1024

// SubAgentOptions 是派发子代理的输入。
type SubAgentOptions struct {
	Agent           any
	Prompt          string
	ParentSessionID string
	WorkspaceRoot   string
	OnOutputUpdate  func(output string)
}

// SubAgentResult 是派发子代理的结果。
type SubAgentResult struct {
	Success        bool
	Response       string
	ChildSessionID string
	Error          string
}

// NativeMemberRunnerDeps 是原生成员运行器的依赖。
type NativeMemberRunnerDeps struct {
	// ResolveAgent 把角色名解析为可运行的代理状态；未知角色返回 nil。
	ResolveAgent func(role string) any
	// Execute 派发子代理。
	Execute func(ctx context.Context, options SubAgentOptions) (SubAgentResult, error)
	// ParentSessionID 返回当前父会话 id。
	ParentSessionID func() string
	// UsageForChild 返回记在一个子会话上的用量；提供方未上报时为 nil。
	UsageForChild func(childSessionID string) *MemberUsage
	// WorkspaceRootFor 是隔离时成员的独立检出；执行器把工具范围限定在其中。
	WorkspaceRootFor func(member MeetingMember) string
}

func capProcessLog(log string) string {
	if strings.TrimSpace(log) == "" {
		return ""
	}
	if len(log) <= maxProcessLogChars {
		return log
	}
	return "[process log truncated to the last " + itoa(maxProcessLogChars) + " chars]\n" + log[len(log)-maxProcessLogChars:]
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// CreateNativeMemberRunner 构造原生成员运行器。
func CreateNativeMemberRunner(deps NativeMemberRunnerDeps) MemberRunner {
	return func(member MeetingMember, prompt string, signal context.Context, _ *MemberRunContext) (MemberRunResult, error) {
		if signal == nil {
			signal = context.Background()
		}
		if signal.Err() != nil {
			return MemberRunResult{}, &meetingError{i18n.T("meeting.memberStoppedBeforeStart", map[string]any{"name": member.Name})}
		}
		agent := deps.ResolveAgent(member.Role)
		if agent == nil {
			return MemberRunResult{}, &meetingError{i18n.T("meeting.memberUnknownRole", map[string]any{"role": member.Role})}
		}
		parentSessionID := ""
		if deps.ParentSessionID != nil {
			parentSessionID = deps.ParentSessionID()
		}
		if parentSessionID == "" {
			return MemberRunResult{}, &meetingError{i18n.T("meeting.noActiveSession", nil)}
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		stopWatcher := context.AfterFunc(signal, cancel)
		defer stopWatcher()

		var streamed string
		workspaceRoot := ""
		if deps.WorkspaceRootFor != nil {
			workspaceRoot = deps.WorkspaceRootFor(member)
		}
		if workspaceRoot == "" {
			workspaceRoot = member.WorktreePath
		}
		type executionResult struct {
			result SubAgentResult
			err    error
		}
		execution := make(chan executionResult, 1)
		go func() {
			result, err := deps.Execute(ctx, SubAgentOptions{
				Agent:           agent,
				Prompt:          prompt,
				ParentSessionID: parentSessionID,
				WorkspaceRoot:   workspaceRoot,
				OnOutputUpdate:  func(output string) { streamed = output },
			})
			execution <- executionResult{result, err}
		}()

		select {
		case <-signal.Done():
			cancel()
			return MemberRunResult{}, &meetingError{"meeting member " + member.Name + " stopped"}
		case outcome := <-execution:
			if outcome.err != nil {
				return MemberRunResult{}, outcome.err
			}
			result := outcome.result
			if !result.Success {
				if result.Error != "" {
					return MemberRunResult{}, &meetingError{result.Error}
				}
				return MemberRunResult{}, &meetingError{i18n.T("meeting.memberFailed", map[string]any{"name": member.Name})}
			}
			run := MemberRunResult{
				Body:       result.Response,
				SessionID:  result.ChildSessionID,
				ProcessLog: capProcessLog(streamed),
			}
			if result.ChildSessionID != "" && deps.UsageForChild != nil {
				run.Usage = deps.UsageForChild(result.ChildSessionID)
			}
			return run, nil
		}
	}
}

type meetingError struct{ message string }

func (e *meetingError) Error() string { return e.message }

// builtInAgents 是内置子代理角色名（与 core/subagent/builtInAgents 的 BUILT_IN_AGENTS 对齐）。
// shortcut: core/subagent/builtInAgents（batch 15）未落盘，这里保留名字常量表；落盘后改为读取导出表。
var builtInAgents = []string{
	"verification", "explore", "debug", "security-review", "shell",
	"ci-investigator", "browser", "best-of-n", "research",
}

// BuiltInRoleNames 返回默认面板与错误信息可提供的角色名。
func BuiltInRoleNames() []string {
	return append([]string(nil), builtInAgents...)
}

// DefaultNativeMemberRunnerDeps 返回默认依赖。
// shortcut: services/subagent 执行链（batch 15）未落盘，默认解析返回 nil、执行直接报错；
// 落盘后接入 services.model / resolveAgentState / executeSubAgent / getSessionUsage。
func DefaultNativeMemberRunnerDeps() NativeMemberRunnerDeps {
	return NativeMemberRunnerDeps{
		ResolveAgent: func(role string) any { return nil },
		Execute: func(ctx context.Context, options SubAgentOptions) (SubAgentResult, error) {
			return SubAgentResult{}, &meetingError{"subagent executor is not ported yet"}
		},
		ParentSessionID: func() string { return "" },
	}
}

// CreateDefaultMemberRunner 用默认依赖构造成员运行器。
func CreateDefaultMemberRunner() MemberRunner {
	return CreateNativeMemberRunner(DefaultNativeMemberRunnerDeps())
}

// RoleIsDispatchable 报告角色当前能否派发。
func RoleIsDispatchable(role string) bool {
	return DefaultNativeMemberRunnerDeps().ResolveAgent(role) != nil
}
