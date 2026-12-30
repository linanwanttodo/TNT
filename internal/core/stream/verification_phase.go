// 验证阶段：观察一轮实际运行的工具，判断项目声明的检查是否还欠一个结果。
// 每个非压缩回合使用一个实例；回合结束时据此决定继续、要求模型验证或判定失败。
//
// 来源：core/stream/verificationPhase.ts
package stream

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MAX_VERIFICATION_ROUNDS 是引擎把模型送回验证的最大次数。
const MAX_VERIFICATION_ROUNDS = 2

// VerificationDecision 是验证阶段的决定。
type VerificationDecision struct {
	// Kind 是 "done" | "prompt" | "failed"。
	Kind string
	// Prompt 是需要追加的验证提示词（done 时为空）。
	Prompt string
}

// VerificationPhase 观察工具运行并决定是否仍需验证。
type VerificationPhase struct {
	ctx           context.Context
	state         *loop.VerificationState
	planned       bool
	rounds        int
	lastEditBatch int
}

// NewVerificationPhase 创建一个验证阶段；ctx 用于解析工作区根目录。
func NewVerificationPhase(ctx context.Context) *VerificationPhase {
	return &VerificationPhase{ctx: ctx, state: loop.NewVerificationState(), lastEditBatch: -1}
}

func (p *VerificationPhase) ensureState() *loop.VerificationState {
	if p.state == nil {
		p.state = loop.NewVerificationState()
		p.lastEditBatch = -1
	}
	return p.state
}

// Observe 记录一次工具运行。batch 默认 0，表示工具所在的批次序号。
func (p *VerificationPhase) Observe(toolName string, succeeded bool, details *ToolOutcomeDetails, batch ...int) {
	if details == nil {
		return
	}
	batchIndex := 0
	if len(batch) > 0 {
		batchIndex = batch[0]
	}
	state := p.ensureState()

	if succeeded && loop.IsProjectEditTool(toolName) {
		p.ensurePlanned()
		state.NoteEdit()
		p.lastEditBatch = batchIndex
		return
	}
	if toolName != "Bash" || !state.HasEdits() {
		return
	}
	// 与编辑同批次的检查可能在该编辑落地前就已启动，其结果不能说明改动后的代码树。
	if batchIndex <= p.lastEditBatch {
		return
	}
	command, _ := details.Arguments["command"].(string)
	if command == "" {
		return
	}
	p.ensurePlanned()
	matched := loop.MatchProjectChecks(command, state.Checks())
	if len(matched) == 0 {
		return
	}

	// 超时、被停止或转后台的命令仍会带着像结果的文本返回；以工具报告的结果为准。
	result := loop.CommandResultFor(details.Output, details.Outcome)
	if result.Kind == loop.CommandResultPending {
		// 命令仍在运行：检查尚未报告结果，继续保持待定。
		ids := make([]string, len(matched))
		for i, check := range matched {
			ids[i] = check.ID
		}
		util.SessionLog.Debug("Verification check has not reported a result", map[string]any{
			"command": command,
			"checks":  ids,
			"reason":  result.Reason,
		})
		return
	}
	ok := succeeded && result.Kind == loop.CommandResultPass
	var failureText *string
	if !ok {
		var reason *string
		if result.Kind == loop.CommandResultFail {
			reason = result.Reason
		}
		failureText = loop.FailureOutput(details.Output, reason)
	}
	var output *string
	if failureText != nil {
		redacted := util.RedactSecretsForModel(*failureText, nil).Text
		output = &redacted
	}
	for _, check := range matched {
		state.Record(loop.CheckResult{CheckID: check.ID, OK: ok, Output: output})
	}
	ids := make([]string, len(matched))
	for i, check := range matched {
		ids[i] = check.ID
	}
	util.SessionLog.Debug("Recorded verification check", map[string]any{
		"command": command,
		"checks":  ids,
		"ok":      ok,
	})
}

// Decide 在模型停止调用工具时决定下一步。
func (p *VerificationPhase) Decide() VerificationDecision {
	state := p.ensureState()
	prompt := loop.VerificationPrompt(state)
	if prompt == nil {
		return VerificationDecision{Kind: "done"}
	}
	checkIDs := checkIDsOf(state.Checks())
	failureIDs := make([]string, 0)
	for _, failure := range state.Failures() {
		failureIDs = append(failureIDs, failure.CheckID)
	}
	pendingIDs := checkIDsOf(state.Pending())
	if p.rounds >= MAX_VERIFICATION_ROUNDS {
		util.SessionLog.Warn("Verification did not pass after the retry budget", map[string]any{
			"checks":   checkIDs,
			"failures": failureIDs,
			"pending":  pendingIDs,
		})
		return VerificationDecision{Kind: "failed", Prompt: *prompt}
	}
	p.rounds++
	util.SessionLog.Info("Sending the turn back for verification", map[string]any{
		"attempt":  p.rounds,
		"checks":   checkIDs,
		"failures": failureIDs,
		"pending":  pendingIDs,
	})
	return VerificationDecision{Kind: "prompt", Prompt: *prompt}
}

func checkIDsOf(checks []loop.ProjectCheck) []string {
	ids := make([]string, len(checks))
	for i, check := range checks {
		ids[i] = check.ID
	}
	return ids
}

func (p *VerificationPhase) ensurePlanned() {
	if p.planned {
		return
	}
	p.planned = true
	p.ensureState().Plan(loop.LoadProjectChecks(util.WorkspaceRoot(p.ctx)))
}
