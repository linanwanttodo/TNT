// 输入框下方的 workflow 进度行：运行中一行一条，落定后折叠为短期摘要。
//
// 来源：extensions/cli/src/ui/components/WorkflowProgress.tsx
package ui

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// WORKFLOW_PROGRESS_BAR_WIDTH 是进度条格数。
const WORKFLOW_PROGRESS_BAR_WIDTH = 10

// WORKFLOW_SUMMARY_VISIBLE_MS 是落定摘要停留时长。
const WORKFLOW_SUMMARY_VISIBLE_MS = 30_000

// MAX_WORKFLOW_PROGRESS_ROWS 是逐行展示的运行数上限。
const MAX_WORKFLOW_PROGRESS_ROWS = 3

// MAX_WORKFLOW_SUMMARY_ROWS 是一次展示的摘要条数上限。
const MAX_WORKFLOW_SUMMARY_ROWS = 2

// WorkflowProgressRun 是一条 workflow 进度的展示数据。
type WorkflowProgressRun struct {
	RunID               string
	Name                string
	Status              string
	StartedAt           int64
	FinishedAt          *int64
	CurrentPhase        string
	PhaseAgentsStarted  *int
	PhaseAgentsFinished *int
	AgentsStarted       int
	AgentsFinished      int
	AgentsFailed        *int
	Tokens              *int
}

// WorkflowProgressSelection 是分成可见行的运行集合。
type WorkflowProgressSelection struct {
	Running       []WorkflowProgressRun
	HiddenRunning []WorkflowProgressRun
	Summaries     []WorkflowProgressRun
}

// WorkflowProgressSelectionOptions 可选覆盖默认阈值（对应 TS 的 options 参数）。
type WorkflowProgressSelectionOptions struct {
	SummaryVisibleMs *int64
	MaxRunningRows   *int
	MaxSummaryRows   *int
}

func workflowRunSettledAt(run WorkflowProgressRun) int64 {
	if run.FinishedAt != nil {
		return *run.FinishedAt
	}
	return run.StartedAt
}

// SelectWorkflowProgressRuns 拆出运行中与刚落定的运行：运行中最旧在前，摘要最新在前。
func SelectWorkflowProgressRuns(runs []WorkflowProgressRun, now int64, options *WorkflowProgressSelectionOptions) WorkflowProgressSelection {
	summaryVisibleMs := int64(WORKFLOW_SUMMARY_VISIBLE_MS)
	maxRunningRows := MAX_WORKFLOW_PROGRESS_ROWS
	maxSummaryRows := MAX_WORKFLOW_SUMMARY_ROWS
	if options != nil {
		if options.SummaryVisibleMs != nil {
			summaryVisibleMs = *options.SummaryVisibleMs
		}
		if options.MaxRunningRows != nil {
			maxRunningRows = *options.MaxRunningRows
		}
		if options.MaxSummaryRows != nil {
			maxSummaryRows = *options.MaxSummaryRows
		}
	}

	running := make([]WorkflowProgressRun, 0, len(runs))
	summaries := make([]WorkflowProgressRun, 0, len(runs))
	for _, run := range runs {
		if run.Status == "running" {
			running = append(running, run)
		} else if now-workflowRunSettledAt(run) < summaryVisibleMs {
			summaries = append(summaries, run)
		}
	}
	sort.SliceStable(running, func(i, j int) bool { return running[i].StartedAt < running[j].StartedAt })
	sort.SliceStable(summaries, func(i, j int) bool {
		return workflowRunSettledAt(summaries[i]) > workflowRunSettledAt(summaries[j])
	})

	clampSlice := func(items []WorkflowProgressRun, limit int) []WorkflowProgressRun {
		if limit < 0 {
			limit = 0
		}
		if len(items) > limit {
			return items[:limit]
		}
		return items
	}
	hidden := []WorkflowProgressRun{}
	if maxRunningRows < 0 {
		maxRunningRows = 0
	}
	if len(running) > maxRunningRows {
		hidden = running[maxRunningRows:]
	}
	return WorkflowProgressSelection{
		Running:       clampSlice(running, maxRunningRows),
		HiddenRunning: hidden,
		Summaries:     clampSlice(summaries, maxSummaryRows),
	}
}

// WorkflowRunningAgents 返回已派发但未落定的 agent 数。
func WorkflowRunningAgents(run WorkflowProgressRun) int {
	n := run.AgentsStarted - run.AgentsFinished
	if n < 0 {
		return 0
	}
	return n
}

// WorkflowProgressBar 按完成/开始比例绘制进度条。
func WorkflowProgressBar(finished, started int, width ...int) string {
	cells := WORKFLOW_PROGRESS_BAR_WIDTH
	if len(width) > 0 {
		cells = width[0]
	}
	if cells < 0 {
		cells = 0
	}
	ratio := 0.0
	if started > 0 {
		ratio = math.Min(1, math.Max(0, float64(finished)/float64(started)))
	}
	filled := int(math.Round(ratio * float64(cells)))
	if filled < 0 {
		filled = 0
	}
	if filled > cells {
		filled = cells
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", cells-filled)
}

// WorkflowProgressLineParts 是运行中进度行的分段（前缀、进度条、后缀）。
type WorkflowProgressLineParts struct {
	Prefix string
	Bar    string
	Suffix string
}

// WorkflowProgressLinePartsFor 组装运行中进度行。
func WorkflowProgressLinePartsFor(run WorkflowProgressRun, now int64) WorkflowProgressLineParts {
	name := utils.SanitizeTerminalText(run.Name)
	if name == "" {
		name = "workflow"
	}
	phase := ""
	if run.CurrentPhase != "" {
		phase = utils.SanitizeTerminalText(run.CurrentPhase)
	}
	phaseCounts := ""
	if phase != "" && run.PhaseAgentsStarted != nil {
		finished := 0
		if run.PhaseAgentsFinished != nil {
			finished = *run.PhaseAgentsFinished
		}
		phaseCounts = fmt.Sprintf(" %d/%d", finished, *run.PhaseAgentsStarted)
	}
	parts := []string{
		fmt.Sprintf("%d/%d", run.AgentsFinished, run.AgentsStarted),
		fmt.Sprintf("%d running", WorkflowRunningAgents(run)),
	}
	if run.AgentsFailed != nil && *run.AgentsFailed != 0 {
		parts = append(parts, i18n.T("subagent.tree.failedCount", map[string]any{"count": *run.AgentsFailed}))
	}
	parts = append(parts, utils.FormatDuration(float64(now-run.StartedAt)))
	if run.Tokens != nil && *run.Tokens != 0 {
		parts = append(parts, i18n.T("subagent.tree.tokens", map[string]any{"count": FormatTreeTokenCount(*run.Tokens)}))
	}
	prefix := "Workflow " + name
	if phase != "" {
		prefix += " · " + phase + phaseCounts
	}
	prefix += " · "
	return WorkflowProgressLineParts{
		Prefix: prefix,
		Bar:    WorkflowProgressBar(run.AgentsFinished, run.AgentsStarted),
		Suffix: " " + strings.Join(parts, " · "),
	}
}

// FormatWorkflowProgressLine 返回完整的运行中进度行。
func FormatWorkflowProgressLine(run WorkflowProgressRun, now int64) string {
	parts := WorkflowProgressLinePartsFor(run, now)
	return parts.Prefix + parts.Bar + parts.Suffix
}

// FormatWorkflowOverflowLine 返回被折叠的运行聚合行。
func FormatWorkflowOverflowLine(hiddenRunning []WorkflowProgressRun) string {
	agents := 0
	for _, run := range hiddenRunning {
		agents += WorkflowRunningAgents(run)
	}
	line := i18n.T("ui.workflowMoreRunning", map[string]any{"count": len(hiddenRunning)})
	if agents > 0 {
		line += i18n.T("ui.workflowAgents", map[string]any{"count": agents})
	}
	return line
}

func workflowSummaryStatusText(run WorkflowProgressRun) string {
	switch run.Status {
	case "completed":
		return i18n.T("subagent.tree.done", nil)
	case "cancelled":
		return i18n.T("subagent.tree.cancelled", nil)
	case "failed":
		return i18n.T("subagent.tree.failed", nil)
	default:
		return run.Status
	}
}

// FormatWorkflowSummaryLine 返回落定运行的一行摘要。
func FormatWorkflowSummaryLine(run WorkflowProgressRun) string {
	icon := "✗"
	if run.Status == "completed" {
		icon = compSymbols().Check
	} else if run.Status == "cancelled" {
		icon = "⊘"
	}
	name := utils.SanitizeTerminalText(run.Name)
	if name == "" {
		name = "workflow"
	}
	parts := []string{
		workflowSummaryStatusText(run),
		utils.FormatDuration(float64(workflowRunSettledAt(run) - run.StartedAt)),
		fmt.Sprintf("%d agents", run.AgentsStarted),
	}
	if run.AgentsFailed != nil && *run.AgentsFailed != 0 {
		parts = append(parts, i18n.T("subagent.tree.failedCount", map[string]any{"count": *run.AgentsFailed}))
	}
	if run.Tokens != nil && *run.Tokens != 0 {
		parts = append(parts, i18n.T("subagent.tree.tokens", map[string]any{"count": FormatTreeTokenCount(*run.Tokens)}))
	}
	return fmt.Sprintf("%s Workflow %s · %s", icon, name, strings.Join(parts, " · "))
}

// RenderWorkflowProgress 返回进度组件应绘制的文本行；没有可绘制项时返回 nil。
func RenderWorkflowProgress(runs []WorkflowProgressRun, now int64) []string {
	selection := SelectWorkflowProgressRuns(runs, now, nil)
	if len(selection.Running) == 0 && len(selection.Summaries) == 0 {
		return nil
	}
	lines := make([]string, 0, len(selection.Running)+1+len(selection.Summaries))
	for _, run := range selection.Running {
		parts := WorkflowProgressLinePartsFor(run, now)
		lines = append(lines, parts.Prefix+parts.Bar+parts.Suffix)
	}
	if len(selection.HiddenRunning) > 0 {
		lines = append(lines, FormatWorkflowOverflowLine(selection.HiddenRunning))
	}
	for _, run := range selection.Summaries {
		lines = append(lines, FormatWorkflowSummaryLine(run))
	}
	return lines
}
