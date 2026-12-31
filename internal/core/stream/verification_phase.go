// 验证阶段：观察一轮实际运行的工具，判断项目声明的检查是否还欠一个结果。
// 每个非压缩回合使用一个实例；回合结束时据此决定继续、要求模型验证或判定失败。
//
// 来源：core/stream/verificationPhase.ts
package stream

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/evidence"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/lsp"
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
	editedFiles   []string
	seenFiles     map[string]bool
	// readiness 是验证失败时留下的缺口，供无头结果报告 readiness。
	readiness *loop.FinalReadiness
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
		p.recordEditedFile(details.Arguments)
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
	// 所有命令都进宿主账本：模型声称跑过的检查，必须能在账本里对上回执。
	result := loop.CommandResultFor(details.Output, details.Outcome)
	state.Ledger().Record(loop.CheckReceipt(command, succeeded, result.Kind))
	p.ensurePlanned()
	matched := loop.MatchProjectChecks(command, state.Checks())
	if len(matched) == 0 {
		return
	}

	// 超时、被停止或转后台的命令仍会带着像结果的文本返回；以工具报告的结果为准。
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
	diagnostics := p.diagnosticsSummary()
	if diagnostics != "" {
		util.SessionLog.Info("Language server diagnostics for edited files", map[string]any{
			"files":   len(p.editedFiles),
			"summary": diagnostics,
		})
	}
	prompt := loop.VerificationPrompt(state)
	if prompt == nil {
		return VerificationDecision{Kind: "done"}
	}
	text := *prompt
	if diagnostics != "" {
		text += "\n\n" + diagnostics
	}
	prompt = &text
	checkIDs := checkIDsOf(state.Checks())
	failureIDs := make([]string, 0)
	for _, failure := range state.Failures() {
		failureIDs = append(failureIDs, failure.CheckID)
	}
	pendingIDs := checkIDsOf(state.Pending())
	if p.rounds >= MAX_VERIFICATION_ROUNDS {
		// 模型在检查仍欠结果时停下：宿主账本拒绝这次完成声明，计入 false_completions。
		adjudicated := state.Adjudicate(evidence.Claim{Completed: true})
		util.SessionLog.Warn("Verification did not pass after the retry budget", map[string]any{
			"checks":           checkIDs,
			"failures":         failureIDs,
			"pending":          pendingIDs,
			"verdict":          string(adjudicated.Verdict),
			"false_completion": adjudicated.FalseCompletion,
		})
		missing := append(append([]string(nil), failureIDs...), pendingIDs...)
		p.readiness = &loop.FinalReadiness{Attempts: p.rounds, Missing: missing}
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

// Readiness 返回验证失败时未完成的检查清单；验证通过或尚未失败时为 nil。
func (p *VerificationPhase) Readiness() *loop.FinalReadiness {
	if p == nil || p.readiness == nil {
		return nil
	}
	return &loop.FinalReadiness{
		Attempts: p.readiness.Attempts,
		Missing:  append([]string(nil), p.readiness.Missing...),
	}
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

func (p *VerificationPhase) recordEditedFile(args map[string]any) {
	filePath, _ := args["file_path"].(string)
	if strings.TrimSpace(filePath) == "" {
		filePath, _ = args["path"].(string)
	}
	if strings.TrimSpace(filePath) == "" {
		return
	}
	root := util.WorkspaceRoot(p.ctx)
	if !filepath.IsAbs(filePath) {
		filePath = filepath.Join(root, filePath)
	}
	filePath = filepath.Clean(filePath)
	if p.seenFiles == nil {
		p.seenFiles = map[string]bool{}
	}
	if p.seenFiles[filePath] {
		return
	}
	p.seenFiles[filePath] = true
	p.editedFiles = append(p.editedFiles, filePath)
}

// diagnosticsSummary 在本轮改过文件时向语言服务器要一次诊断摘要；
// 没有可用的语言服务器时不产生文本。
func (p *VerificationPhase) diagnosticsSummary() string {
	if len(p.editedFiles) == 0 {
		return ""
	}
	root := util.WorkspaceRoot(p.ctx)
	manager := lsp.GetLspManager(root)
	lines := []string{}
	for _, file := range p.editedFiles {
		if len(lines) >= 20 {
			break
		}
		running, err := manager.EnsureStarted(root, file)
		if err != nil || running == 0 {
			continue
		}
		diagnostics, err := manager.CollectDiagnostics(file)
		if err != nil || len(diagnostics) == 0 {
			continue
		}
		relative, relErr := filepath.Rel(root, file)
		if relErr != nil {
			relative = file
		}
		for _, diagnostic := range diagnostics {
			if len(lines) >= 20 {
				lines = append(lines, "[more diagnostics omitted]")
				break
			}
			severity := "error"
			if diagnostic.Severity != nil {
				switch *diagnostic.Severity {
				case 2:
					severity = "warning"
				case 3:
					severity = "info"
				case 4:
					severity = "hint"
				}
			}
			where := ""
			if start := diagnosticRangeStart(diagnostic.Range); start != "" {
				where = ":" + start
			}
			lines = append(lines, fmt.Sprintf("%s%s %s: %s", relative, where, severity, diagnostic.Message))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "Language server diagnostics for the files you changed:\n" + strings.Join(lines, "\n")
}

func diagnosticRangeStart(rng any) string {
	entry, ok := rng.(map[string]any)
	if !ok {
		return ""
	}
	start, ok := entry["start"].(map[string]any)
	if !ok {
		return ""
	}
	line, lineOK := number(start["line"])
	character, charOK := number(start["character"])
	if !lineOK || !charOK {
		return ""
	}
	return fmt.Sprintf("%d:%d", int(line)+1, int(character)+1)
}

func number(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	}
	return 0, false
}
