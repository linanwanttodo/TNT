// `tnt goals`：自主目标的命令行管理（list|show|add|pause|resume|approve|drop|stop-all）。
// 目标只有在宿主运行（`tnt serve` 或 `tnt schedule daemon`）时才会推进。
//
// 来源：extensions/cli/src/commands/goals.ts
package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	cliautonomous "github.com/linanwanttodo/TNT/internal/cli/autonomous"
	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/core/autonomous"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// GoalOptions 是 `tnt goals` 的选项。
type GoalOptions struct {
	Title          string
	Detail         string
	Workspace      string
	MaxRuns        string
	MaxTokens      string
	MaxCost        string
	MaxWallMinutes string
	Priority       string
	Queued         bool
	JSON           bool
	Quiet          bool
}

func parseGoalNumber(value string) *float64 {
	if value == "" {
		return nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return nil
	}
	return &parsed
}

func buildGoalBudget(options GoalOptions) autonomous.AutonomousGoalBudget {
	budget := autonomous.AutonomousGoalBudget{}
	pairs := []struct {
		target **float64
		raw    string
	}{
		{&budget.MaxRuns, options.MaxRuns},
		{&budget.MaxTokens, options.MaxTokens},
		{&budget.MaxCostUsd, options.MaxCost},
		{&budget.MaxWallMinutes, options.MaxWallMinutes},
	}
	for _, pair := range pairs {
		if value := parseGoalNumber(pair.raw); value != nil {
			*pair.target = value
		}
	}
	return budget
}

func latestGoalReport(store *autonomous.AutonomousGoalStore, id string) *autonomous.AutonomousReport {
	reports := store.ListReports(id, 1)
	if len(reports) == 0 {
		return nil
	}
	return &reports[0]
}

func formatGoalBudget(goal *autonomous.AutonomousGoal) string {
	return i18n.T("goals.budget", map[string]any{
		"tokens":    formatGoalCount(goal.Spent.Tokens),
		"cost":      fmt.Sprintf("%.4f", goal.Spent.CostUsd),
		"runs":      goal.Spent.Runs,
		"remaining": autonomous.RemainingBudgetSummary(goal, time.Now().UnixMilli()),
	})
}

// formatGoalCount 渲染已用 tokens；整数值不带小数点，与 JS 数字转字符串一致。
func formatGoalCount(value float64) string {
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func formatGoalReportLine(report *autonomous.AutonomousReport) string {
	marker := "no progress"
	if report.Progress {
		marker = "progress"
	}
	return i18n.T("goals.lastReport", map[string]any{"marker": marker, "summary": report.Summary})
}

func formatGoalReportDetail(report autonomous.AutonomousReport) string {
	marker := "no progress"
	if report.Progress {
		marker = "progress"
	}
	lines := []string{i18n.T("goals.reportLine", map[string]any{
		"at":      report.At,
		"marker":  marker,
		"summary": report.Summary,
	})}
	if len(report.Evidence) > 0 {
		lines = append(lines, i18n.T("goals.reportEvidence", map[string]any{
			"evidence": strings.Join(report.Evidence, "; "),
		}))
	}
	if report.NextStep != nil && *report.NextStep != "" {
		lines = append(lines, i18n.T("goals.reportNextStep", map[string]any{"next": *report.NextStep}))
	}
	if len(report.Blockers) > 0 {
		lines = append(lines, i18n.T("goals.reportBlockers", map[string]any{
			"blockers": strings.Join(report.Blockers, "; "),
		}))
	}
	return strings.Join(lines, "\n")
}

func formatGoal(store *autonomous.AutonomousGoalStore, goal *autonomous.AutonomousGoal, detailed bool) string {
	reason := ""
	if len(goal.Blockers) > 0 {
		reason = " (" + strings.Join(goal.Blockers, "; ") + ")"
	}
	marker := "○"
	if goal.Status == autonomous.GoalStatusActive {
		marker = "●"
	}
	lines := []string{
		i18n.T("goals.goalLine", map[string]any{"marker": marker, "title": goal.Title, "id": goal.ID}),
		i18n.T("goals.statusLine", map[string]any{"status": string(goal.Status), "reason": reason}),
		i18n.T("goals.meta", map[string]any{"source": string(goal.Source), "priority": formatGoalCount(goal.Priority)}),
		i18n.T("goals.workspace", map[string]any{"workspace": goal.Workspace}),
		formatGoalBudget(goal),
		i18n.T("goals.times", map[string]any{
			"next": formatGoalTime(goal.NextRunAt),
			"last": formatGoalTime(goal.LastReportAt),
		}),
	}
	if report := latestGoalReport(store, goal.ID); report != nil {
		lines = append(lines, formatGoalReportLine(report))
		if len(report.Evidence) > 0 {
			lines = append(lines, i18n.T("goals.reportEvidence", map[string]any{
				"evidence": strings.Join(report.Evidence, "; "),
			}))
		}
	}
	if detailed {
		reports := store.ListReports(goal.ID, 5)
		if len(reports) > 0 {
			lines = append(lines, i18n.T("goals.reportsHeader", nil))
			for _, report := range reports {
				lines = append(lines, formatGoalReportDetail(report))
			}
		}
	}
	return strings.Join(lines, "\n")
}

func formatGoalTime(value *string) string {
	if value == nil || *value == "" {
		return "-"
	}
	return *value
}

// goalWithLastReport 在 goal 的字段外附上最近一次报告（无报告时为 null）。
type goalWithLastReport struct {
	autonomous.AutonomousGoal
	LastReport *autonomous.AutonomousReport `json:"lastReport"`
}

func goalWithReport(store *autonomous.AutonomousGoalStore, goal autonomous.AutonomousGoal) goalWithLastReport {
	return goalWithLastReport{AutonomousGoal: goal, LastReport: latestGoalReport(store, goal.ID)}
}

func runGoalList(store *autonomous.AutonomousGoalStore, stdout io.Writer, jsonOutput, quiet, detailed bool) {
	goals := store.ListGoals()
	if quiet {
		for _, goal := range goals {
			fmt.Fprintln(stdout, goal.ID)
		}
		return
	}
	if jsonOutput {
		items := make([]goalWithLastReport, 0, len(goals))
		for _, goal := range goals {
			items = append(items, goalWithReport(store, goal))
		}
		encoded, _ := json.MarshalIndent(items, "", "  ")
		fmt.Fprintln(stdout, string(encoded))
		return
	}
	if len(goals) == 0 {
		fmt.Fprintln(stdout, i18n.T("goals.empty", nil))
		return
	}
	blocks := make([]string, 0, len(goals))
	for index := range goals {
		blocks = append(blocks, formatGoal(store, &goals[index], detailed))
	}
	fmt.Fprintln(stdout, strings.Join(blocks, "\n\n"))
}

func runGoalAdd(store *autonomous.AutonomousGoalStore, stdout io.Writer, options GoalOptions) error {
	workspace := options.Workspace
	if workspace == "" {
		workspace, _ = os.Getwd()
	}
	priority := 0.0
	if parsed := parseGoalNumber(options.Priority); parsed != nil {
		priority = *parsed
	}
	status := string(autonomous.GoalStatusActive)
	if options.Queued {
		status = string(autonomous.GoalStatusQueued)
	}
	budget := buildGoalBudget(options)
	goal, err := store.AddGoal(autonomous.AddAutonomousGoalInput{
		Title:     options.Title,
		Detail:    options.Detail,
		Workspace: workspace,
		Priority:  &priority,
		Budget:    &budget,
		Status:    &status,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, i18n.T("goals.created", nil))
	fmt.Fprintln(stdout, formatGoal(store, goal, false))
	fmt.Fprintln(stdout, i18n.T("goals.hostNote", nil))
	return nil
}

func reportMissingGoal(stderr io.Writer, id string) {
	if id == "" {
		id = "(missing)"
	}
	fmt.Fprintln(stderr, i18n.T("goals.notFound", map[string]any{"id": id}))
	output.Hintf(stderr, i18n.T("goals.hintList", map[string]any{"hash": "#"}))
}

func runGoalAction(store *autonomous.AutonomousGoalStore, stdout, stderr io.Writer, action string, args []string) (int, error) {
	id := ""
	if len(args) > 0 {
		id = args[0]
	}
	var goal *autonomous.AutonomousGoal
	if id != "" {
		goal = store.GetGoal(id)
	}
	if goal == nil {
		reportMissingGoal(stderr, id)
		return 1, nil
	}
	switch action {
	case "pause":
		if _, err := store.PauseGoal(goal.ID); err != nil {
			return 0, err
		}
		fmt.Fprintln(stdout, i18n.T("goals.paused", map[string]any{"id": goal.ID}))
	case "resume":
		if _, err := store.ResumeGoal(goal.ID); err != nil {
			return 0, err
		}
		fmt.Fprintln(stdout, i18n.T("goals.resumed", map[string]any{"id": goal.ID}))
	case "approve":
		if _, err := store.ApproveGoal(goal.ID); err != nil {
			return 0, err
		}
		fmt.Fprintln(stdout, i18n.T("goals.approved", map[string]any{"id": goal.ID}))
	default:
		if err := store.DropGoal(goal.ID); err != nil {
			return 0, err
		}
		fmt.Fprintln(stdout, i18n.T("goals.dropped", map[string]any{"id": goal.ID}))
	}
	return 0, nil
}

// GoalsCommand 执行 `tnt goals`，返回进程退出码。
func GoalsCommand(action string, args []string, options GoalOptions) int {
	return GoalsCommandTo(action, args, options, os.Stdout, os.Stderr)
}

// GoalsCommandTo 是 GoalsCommand 的显式输出流版本，供测试与嵌入方使用。
func GoalsCommandTo(action string, args []string, options GoalOptions, stdout, stderr io.Writer) int {
	store, err := cliautonomous.AutonomousGoalStore()
	if err != nil {
		fmt.Fprintln(stderr, i18n.T("goals.error", map[string]any{"message": err.Error()}))
		return 1
	}
	exitCode := 0
	var actionErr error
	switch action {
	case "list":
		runGoalList(store, stdout, options.JSON, options.Quiet, false)
	case "show":
		id := ""
		if len(args) > 0 {
			id = args[0]
		}
		var goal *autonomous.AutonomousGoal
		if id != "" {
			goal = store.GetGoal(id)
		}
		if goal == nil {
			reportMissingGoal(stderr, id)
			return 1
		}
		if options.JSON {
			encoded, _ := json.MarshalIndent(goalWithReport(store, *goal), "", "  ")
			fmt.Fprintln(stdout, string(encoded))
		} else {
			fmt.Fprintln(stdout, formatGoal(store, goal, true))
		}
	case "add":
		actionErr = runGoalAdd(store, stdout, options)
	case "pause", "resume", "approve", "drop":
		exitCode, actionErr = runGoalAction(store, stdout, stderr, action, args)
	case "stop-all":
		stopped, err := store.StopAll()
		if err != nil {
			actionErr = err
			break
		}
		fmt.Fprintln(stdout, i18n.T("goals.stopAll", map[string]any{"count": len(stopped)}))
	default:
		fmt.Fprintln(stderr, i18n.T("goals.usage", nil))
		output.Hintf(stderr, i18n.T("goals.hintActions", map[string]any{"hash": "#"}))
		return 1
	}
	if actionErr != nil {
		var goalErr *autonomous.AutonomousGoalError
		if errors.As(actionErr, &goalErr) {
			fmt.Fprintln(stderr, i18n.T("goals.error", map[string]any{"message": goalErr.Message}))
			return 1
		}
		fmt.Fprintln(stderr, i18n.T("goals.error", map[string]any{"message": actionErr.Error()}))
		return 1
	}
	return exitCode
}
