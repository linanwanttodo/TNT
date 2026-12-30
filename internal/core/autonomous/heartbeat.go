// 本地心跳运行器：轮询共享存储找出到期目标，给每个目标一份只追加的唤醒上下文，
// 并把结果保存为结构化报告或失败退避。与宿主无关，CLI、IDE 与测试共用。
//
// 来源：core/autonomous/heartbeat.ts
package autonomous

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DEFAULT_HEARTBEAT_RUNNER_INTERVAL_MS 是检查是否有目标到期的基础间隔。
const DEFAULT_HEARTBEAT_RUNNER_INTERVAL_MS int64 = 5 * 60_000

const MAX_WAKE_REPORTS = 5

func nowMillis() int64 { return time.Now().UnixMilli() }

// AutonomousRunResult 是一次目标运行的结果。
type AutonomousRunResult struct {
	Summary  string
	Evidence []string
	Progress bool
	Tokens   *float64
	CostUsd  *float64
	NextStep *string
	Blockers []string
	Failed   *bool
}

// AutonomousHeartbeatContext 传给 runGoal 的唤醒上下文。
type AutonomousHeartbeatContext struct {
	// Goal 是 claim 时的目标快照；之后的变化不会影响它。
	Goal *AutonomousGoal
	// RunNumber 是本次尝试的运行编号（在 ClaimRun 之后计数）。
	RunNumber int
	// Attempt 是 RunNumber 对按尝试命名调用方的别名。
	Attempt int
	// BudgetSummary 是 remainingBudgetSummary 生成的可读剩余预算。
	BudgetSummary string
	// RecentReports 是本次运行之前最近的报告（最多五条），最旧在前。
	RecentReports []AutonomousReport
	// WakePrompt 是包含时间、目标、预算、历史与安全规则的唤醒提示词。
	WakePrompt string
	NowMs      int64
	TimeZone   string
	Signal     context.Context
}

// AutonomousWakeContextInput 是构造唤醒上下文的输入。
type AutonomousWakeContextInput struct {
	Goal             *AutonomousGoal
	NowMs            int64
	RunNumber        *int
	RecentReports    []AutonomousReport
	TimeZone         string
	Signal           context.Context
	ExistingPrompt   string
	MaxRecentReports *int
}

// AutonomousHeartbeatOutcomeKind 是一次目标尝试的结果种类。
type AutonomousHeartbeatOutcomeKind string

const (
	OutcomeReported AutonomousHeartbeatOutcomeKind = "reported"
	OutcomeFailed   AutonomousHeartbeatOutcomeKind = "failed"
	OutcomeAborted  AutonomousHeartbeatOutcomeKind = "aborted"
	OutcomeSkipped  AutonomousHeartbeatOutcomeKind = "skipped"
	OutcomeError    AutonomousHeartbeatOutcomeKind = "error"
)

// AutonomousHeartbeatGoalOutcome 是单个目标在一次 tick 中的结果。
type AutonomousHeartbeatGoalOutcome struct {
	GoalID         string                         `json:"goalId"`
	Title          string                         `json:"title"`
	Outcome        AutonomousHeartbeatOutcomeKind `json:"outcome"`
	Reason         *string                        `json:"reason,omitempty"`
	Error          *string                        `json:"error,omitempty"`
	Status         *AutonomousGoalStatus          `json:"status,omitempty"`
	NextRunAt      *string                        `json:"nextRunAt,omitempty"`
	ReportRecorded bool                           `json:"reportRecorded"`
	RateLimited    *bool                          `json:"rateLimited,omitempty"`
}

// AutonomousHeartbeatTickResult 是一次 tick 的结果。
type AutonomousHeartbeatTickResult struct {
	NowMs           int64                            `json:"nowMs"`
	Skipped         *string                          `json:"skipped,omitempty"`
	PromotedGoalIDs []string                         `json:"promotedGoalIds"`
	Outcomes        []AutonomousHeartbeatGoalOutcome `json:"outcomes"`
}

// AutonomousHeartbeatRunnerOptions 是构造运行器的选项。
type AutonomousHeartbeatRunnerOptions struct {
	Store            *AutonomousGoalStore
	RunGoal          func(context.Context, AutonomousHeartbeatContext) (AutonomousRunResult, error)
	Now              func() int64
	IntervalMs       *int64
	TimeZone         string
	MaxRecentReports *int
}

func resolveTimeZone(requested string) string {
	zone := requested
	if zone == "" {
		zone = util.ResolveLocalTimeZone()
	}
	if _, err := time.LoadLocation(zone); err == nil {
		return zone
	}
	return "UTC"
}

func selectRecentReports(reports []AutonomousReport, maxReports *int) []AutonomousReport {
	if len(reports) == 0 {
		return nil
	}
	limit := MAX_WAKE_REPORTS
	if maxReports != nil {
		limit = *maxReports
	}
	if limit < 0 {
		limit = MAX_WAKE_REPORTS
	}
	if limit == 0 {
		return nil
	}
	if len(reports) <= limit {
		return reports
	}
	return reports[len(reports)-limit:]
}

func snapshotGoal(goal *AutonomousGoal) *AutonomousGoal {
	if goal == nil {
		return nil
	}
	copied := *goal
	budget := goal.Budget
	copied.Budget = budget
	copied.Spent = goal.Spent
	if goal.Spent.StartedAt != nil {
		started := *goal.Spent.StartedAt
		copied.Spent.StartedAt = &started
	}
	if goal.NextRunAt != nil {
		next := *goal.NextRunAt
		copied.NextRunAt = &next
	}
	if goal.LastReportAt != nil {
		last := *goal.LastReportAt
		copied.LastReportAt = &last
	}
	if goal.ParentId != nil {
		parent := *goal.ParentId
		copied.ParentId = &parent
	}
	if goal.RunningSince != nil {
		running := *goal.RunningSince
		copied.RunningSince = &running
	}
	copied.Blockers = append([]string{}, goal.Blockers...)
	return &copied
}

func snapshotReport(report AutonomousReport) AutonomousReport {
	copied := report
	copied.Evidence = append([]string{}, report.Evidence...)
	if report.Spent != nil {
		spent := *report.Spent
		if spent.Tokens != nil {
			tokens := *spent.Tokens
			spent.Tokens = &tokens
		}
		if spent.CostUsd != nil {
			cost := *spent.CostUsd
			spent.CostUsd = &cost
		}
		copied.Spent = &spent
	}
	if report.NextStep != nil {
		step := *report.NextStep
		copied.NextStep = &step
	}
	if report.Blockers != nil {
		copied.Blockers = append([]string{}, report.Blockers...)
	}
	if report.Interrupted != nil {
		interrupted := *report.Interrupted
		copied.Interrupted = &interrupted
	}
	return copied
}

func formatReportForPrompt(report AutonomousReport) string {
	progressText := "no progress"
	if report.Progress {
		progressText = "progress"
	}
	evidence := "none"
	if len(report.Evidence) > 0 {
		evidence = strings.Join(report.Evidence, "; ")
	}
	lines := []string{
		fmt.Sprintf("- [%s] %s: %s", report.At, progressText, report.Summary),
		fmt.Sprintf("  Evidence: %s", evidence),
	}
	if report.NextStep != nil && *report.NextStep != "" {
		lines = append(lines, "  Next step: "+*report.NextStep)
	}
	if len(report.Blockers) > 0 {
		lines = append(lines, "  Blockers: "+strings.Join(report.Blockers, "; "))
	}
	if report.Interrupted != nil && *report.Interrupted {
		lines = append(lines, "  Interrupted: yes")
	}
	return strings.Join(lines, "\n")
}

// BuildAutonomousWakePrompt 是纯唤醒提示词构造器。返回的提醒追加在已有提示词之后，
// 不改写前面的文本，从而保持缓存前缀不变。
func BuildAutonomousWakePrompt(input AutonomousWakeContextInput) string {
	goal := input.Goal
	timeZone := resolveTimeZone(input.TimeZone)
	localTime := util.FormatLocalTimestamp(time.UnixMilli(input.NowMs), timeZone)
	recentReports := selectRecentReports(input.RecentReports, input.MaxRecentReports)
	runNumber := 1
	if input.RunNumber != nil {
		runNumber = *input.RunNumber
	} else if goal.Spent.Runs > runNumber {
		runNumber = goal.Spent.Runs
	}
	budgetSummary := RemainingBudgetSummary(goal, input.NowMs)

	lines := []string{
		fmt.Sprintf("Autonomous heartbeat wake-up for goal %q (run %d).", goal.Title, runNumber),
		fmt.Sprintf("Current local time: %s (%s).", localTime, timeZone),
		"",
		"Goal:",
		"- Title: " + goal.Title,
		"- Detail: " + goal.Detail,
		"- Workspace: " + goal.Workspace,
		"- Status: " + string(goal.Status),
		"- Priority: " + formatJSNumber(goal.Priority),
		"",
		"Budget:",
		fmt.Sprintf("- Spent: tokens %s, cost $%.4f, runs %d", formatJSNumber(goal.Spent.Tokens), goal.Spent.CostUsd, goal.Spent.Runs),
		"- Remaining: " + budgetSummary,
		"",
		fmt.Sprintf("Recent reports (last %d of up to %d, oldest first):", len(recentReports), MAX_WAKE_REPORTS),
	}
	if len(recentReports) == 0 {
		lines = append(lines, "- No previous reports.")
	} else {
		for _, report := range recentReports {
			lines = append(lines, formatReportForPrompt(report))
		}
	}
	lines = append(lines,
		"",
		"Safety rules:",
		"- Verify evidence (commands, tests, commits) before claiming progress.",
		"- Do not bypass permissions or safety checks.",
		"- Decisions or actions requiring user input must stay blocked or queued.",
		"- Do not push to main unless the goal explicitly authorizes it.",
		"- Keep output bounded and concise for this goal only.",
	)
	block := strings.Join(lines, "\n")
	if input.ExistingPrompt != "" {
		return input.ExistingPrompt + "\n\n" + block
	}
	return block
}

// BuildAutonomousWakeContext 是完整心跳调用上下文的纯构造器。
func BuildAutonomousWakeContext(input AutonomousWakeContextInput) AutonomousHeartbeatContext {
	goal := snapshotGoal(input.Goal)
	selected := selectRecentReports(input.RecentReports, input.MaxRecentReports)
	recentReports := make([]AutonomousReport, 0, len(selected))
	for _, report := range selected {
		recentReports = append(recentReports, snapshotReport(report))
	}
	runNumber := 1
	if input.RunNumber != nil {
		runNumber = *input.RunNumber
	} else if goal.Spent.Runs > runNumber {
		runNumber = goal.Spent.Runs
	}
	timeZone := resolveTimeZone(input.TimeZone)
	budgetSummary := RemainingBudgetSummary(goal, input.NowMs)
	promptInput := input
	promptInput.Goal = goal
	promptInput.RunNumber = &runNumber
	promptInput.RecentReports = recentReports
	promptInput.TimeZone = timeZone
	wakePrompt := BuildAutonomousWakePrompt(promptInput)
	signal := input.Signal
	if signal == nil {
		signal = context.Background()
	}
	return AutonomousHeartbeatContext{
		Goal:          goal,
		RunNumber:     runNumber,
		Attempt:       runNumber,
		BudgetSummary: budgetSummary,
		RecentReports: recentReports,
		WakePrompt:    wakePrompt,
		NowMs:         input.NowMs,
		TimeZone:      timeZone,
		Signal:        signal,
	}
}

func errorMessage(err error) string {
	if err == nil {
		return "unknown error"
	}
	if msg := err.Error(); msg != "" {
		return msg
	}
	return fmt.Sprintf("%T", err)
}

type statusCodeError interface {
	StatusCode() int
}

type rateLimitFlagError interface {
	IsRateLimited() bool
}

var rateLimitPattern = regexp.MustCompile(`(?i)\b429\b|rate.?limit`)

// IsRateLimitedError 是对供应商限流失败的最佳努力分类。
func IsRateLimitedError(err error) bool {
	if err == nil {
		return false
	}
	var flag rateLimitFlagError
	if errors.As(err, &flag) && flag.IsRateLimited() {
		return true
	}
	var status statusCodeError
	if errors.As(err, &status) && status.StatusCode() == 429 {
		return true
	}
	var codeErr interface{ ErrorCode() string }
	if errors.As(err, &codeErr) && (codeErr.ErrorCode() == "429" || codeErr.ErrorCode() == "rate_limit_exceeded") {
		return true
	}
	return rateLimitPattern.MatchString(err.Error())
}

// AutonomousHeartbeatRunner 是与宿主无关的本地心跳运行器。
type AutonomousHeartbeatRunner struct {
	store            *AutonomousGoalStore
	runGoal          func(context.Context, AutonomousHeartbeatContext) (AutonomousRunResult, error)
	now              func() int64
	intervalMs       int64
	timeZone         string
	maxRecentReports int

	mu             sync.Mutex
	controllers    map[string]context.CancelFunc
	timer          *time.Timer
	stopCh         chan struct{}
	tickInProgress bool
	stopped        bool
	generation     int
}

// NewAutonomousHeartbeatRunner 构造心跳运行器。
func NewAutonomousHeartbeatRunner(options AutonomousHeartbeatRunnerOptions) *AutonomousHeartbeatRunner {
	now := options.Now
	if now == nil {
		now = nowMillis
	}
	interval := DEFAULT_HEARTBEAT_RUNNER_INTERVAL_MS
	if options.IntervalMs != nil && *options.IntervalMs > 0 {
		interval = *options.IntervalMs
	}
	maxReports := MAX_WAKE_REPORTS
	if options.MaxRecentReports != nil {
		maxReports = *options.MaxRecentReports
	}
	return &AutonomousHeartbeatRunner{
		store:            options.Store,
		runGoal:          options.RunGoal,
		now:              now,
		intervalMs:       interval,
		timeZone:         options.TimeZone,
		maxRecentReports: maxReports,
		controllers:      map[string]context.CancelFunc{},
	}
}

// RecoverOnStartup 清理上一个进程留下的中断标记，并记录一次。
func (r *AutonomousHeartbeatRunner) RecoverOnStartup() []AutonomousGoal {
	recovered, err := r.store.RecoverInterrupted(r.now())
	if err != nil {
		return []AutonomousGoal{}
	}
	return recovered
}

// Start 开始按 intervalMs 轮询；第一次 tick 在一个间隔之后触发。
func (r *AutonomousHeartbeatRunner) Start() {
	r.mu.Lock()
	if r.timer != nil {
		r.mu.Unlock()
		return
	}
	r.stopped = false
	r.generation++
	generation := r.generation
	stopCh := make(chan struct{})
	r.stopCh = stopCh
	interval := time.Duration(r.intervalMs) * time.Millisecond
	timer := time.NewTimer(interval)
	r.timer = timer
	r.mu.Unlock()

	go func() {
		for {
			select {
			case <-stopCh:
				return
			case <-timer.C:
				r.mu.Lock()
				active := !r.stopped && generation == r.generation
				r.mu.Unlock()
				if active {
					_, _ = r.RunOnce()
				}
				timer.Reset(interval)
			}
		}
	}()
}

// Stop 停止轮询并中止所有进行中的目标运行。
func (r *AutonomousHeartbeatRunner) Stop() {
	r.mu.Lock()
	r.stopped = true
	r.generation++
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	if r.stopCh != nil {
		close(r.stopCh)
		r.stopCh = nil
	}
	cancels := make([]context.CancelFunc, 0, len(r.controllers))
	for _, cancel := range r.controllers {
		cancels = append(cancels, cancel)
	}
	r.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// Reset 清除 stopped 标志，让拥有自己轮询定时器的宿主可以在 Stop 后重启运行器。
func (r *AutonomousHeartbeatRunner) Reset() {
	r.mu.Lock()
	r.stopped = false
	r.mu.Unlock()
}

// AbortGoal 中止一个进行中的目标运行，返回是否确实中止了。
func (r *AutonomousHeartbeatRunner) AbortGoal(goalID string) bool {
	r.mu.Lock()
	cancel, ok := r.controllers[goalID]
	r.mu.Unlock()
	if !ok {
		return false
	}
	cancel()
	return true
}

// RunOnce 执行一次心跳 tick。并发调用会立即返回 skipped: "already-running"；
// 已停止的运行器返回 "stopped"。
func (r *AutonomousHeartbeatRunner) RunOnce(nowMs ...int64) (AutonomousHeartbeatTickResult, error) {
	effectiveNow := r.now()
	if len(nowMs) > 0 {
		effectiveNow = nowMs[0]
	}
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		skipped := "stopped"
		return AutonomousHeartbeatTickResult{NowMs: effectiveNow, Skipped: &skipped, PromotedGoalIDs: []string{}, Outcomes: []AutonomousHeartbeatGoalOutcome{}}, nil
	}
	if r.tickInProgress {
		r.mu.Unlock()
		skipped := "already-running"
		return AutonomousHeartbeatTickResult{NowMs: effectiveNow, Skipped: &skipped, PromotedGoalIDs: []string{}, Outcomes: []AutonomousHeartbeatGoalOutcome{}}, nil
	}
	r.tickInProgress = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.tickInProgress = false
		r.mu.Unlock()
	}()

	promoted, err := r.store.PromoteQueued(effectiveNow)
	if err != nil {
		return AutonomousHeartbeatTickResult{NowMs: effectiveNow, PromotedGoalIDs: []string{}, Outcomes: []AutonomousHeartbeatGoalOutcome{}}, err
	}
	promotedGoalIDs := make([]string, 0, len(promoted))
	for _, goal := range promoted {
		promotedGoalIDs = append(promotedGoalIDs, goal.ID)
	}
	dueGoals := r.store.DueGoals(effectiveNow)
	outcomes := make([]AutonomousHeartbeatGoalOutcome, 0, len(dueGoals))
	for i := range dueGoals {
		r.mu.Lock()
		stopped := r.stopped
		r.mu.Unlock()
		if stopped {
			break
		}
		outcomes = append(outcomes, r.runSingleGoal(&dueGoals[i], effectiveNow))
	}
	return AutonomousHeartbeatTickResult{NowMs: effectiveNow, PromotedGoalIDs: promotedGoalIDs, Outcomes: outcomes}, nil
}

func (r *AutonomousHeartbeatRunner) runSingleGoal(goal *AutonomousGoal, nowMs int64) AutonomousHeartbeatGoalOutcome {
	claimed, err := r.store.ClaimRun(goal.ID)
	if err != nil {
		return r.handleClaimError(goal, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.mu.Lock()
	r.controllers[claimed.ID] = cancel
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.controllers, claimed.ID)
		r.mu.Unlock()
	}()

	runNumber := claimed.Spent.Runs
	contextInput := AutonomousWakeContextInput{
		Goal:             claimed,
		NowMs:            nowMs,
		RunNumber:        &runNumber,
		RecentReports:    r.store.ListReports(claimed.ID, r.maxRecentReports),
		TimeZone:         r.timeZone,
		Signal:           ctx,
		MaxRecentReports: &r.maxRecentReports,
	}
	wakeContext := BuildAutonomousWakeContext(contextInput)
	result, runErr := r.runGoal(ctx, wakeContext)
	if runErr != nil {
		return r.recordRunFailure(claimed, runErr, ctx.Err() != nil)
	}
	return r.recordRunResult(claimed, result, ctx.Err() != nil)
}

func (r *AutonomousHeartbeatRunner) handleClaimError(goal *AutonomousGoal, err error) AutonomousHeartbeatGoalOutcome {
	var goalErr *AutonomousGoalError
	if errors.As(err, &goalErr) && goalErr.Code == "budgetExhausted" {
		_, reportErr := r.store.RecordReport(goal.ID, RecordReportInput{
			Summary:  "heartbeat skipped: " + goalErr.Message,
			Evidence: []string{},
			Progress: false,
			Blockers: []string{goalErr.Message},
		})
		var updated *AutonomousGoal
		if reportErr == nil {
			updated, reportErr = r.store.PauseGoal(goal.ID)
		}
		if reportErr != nil {
			reason := goalErr.Message
			errorText := errorMessage(reportErr)
			return AutonomousHeartbeatGoalOutcome{
				GoalID:         goal.ID,
				Title:          goal.Title,
				Outcome:        OutcomeError,
				Reason:         &reason,
				Error:          &errorText,
				ReportRecorded: false,
			}
		}
		reason := "budgetExhausted: " + goalErr.Message
		status := updated.Status
		return AutonomousHeartbeatGoalOutcome{
			GoalID:         goal.ID,
			Title:          goal.Title,
			Outcome:        OutcomeSkipped,
			Reason:         &reason,
			Status:         &status,
			NextRunAt:      updated.NextRunAt,
			ReportRecorded: true,
		}
	}
	reason := errorMessage(err)
	if errors.As(err, &goalErr) {
		reason = goalErr.Code + ": " + goalErr.Message
	}
	return AutonomousHeartbeatGoalOutcome{
		GoalID:         goal.ID,
		Title:          goal.Title,
		Outcome:        OutcomeSkipped,
		Reason:         &reason,
		ReportRecorded: false,
	}
}

func (r *AutonomousHeartbeatRunner) recordRunResult(goal *AutonomousGoal, result AutonomousRunResult, aborted bool) AutonomousHeartbeatGoalOutcome {
	summary := "heartbeat completed"
	if strings.TrimSpace(result.Summary) != "" {
		summary = result.Summary
	}
	evidence := result.Evidence
	if evidence == nil {
		evidence = []string{}
	}
	progress := result.Progress
	input := RecordReportInput{
		Summary:  summary,
		Evidence: evidence,
		Progress: progress,
		Tokens:   result.Tokens,
		CostUsd:  result.CostUsd,
		NextStep: result.NextStep,
		Blockers: result.Blockers,
		Failed:   result.Failed,
	}
	updated, err := r.store.RecordReport(goal.ID, input)
	if err != nil {
		errorText := errorMessage(err)
		status := goal.Status
		return AutonomousHeartbeatGoalOutcome{
			GoalID:         goal.ID,
			Title:          goal.Title,
			Outcome:        OutcomeError,
			Error:          &errorText,
			Status:         &status,
			ReportRecorded: false,
		}
	}
	outcome := OutcomeReported
	if aborted {
		outcome = OutcomeAborted
	} else if result.Failed != nil && *result.Failed {
		outcome = OutcomeFailed
	}
	status := updated.Status
	return AutonomousHeartbeatGoalOutcome{
		GoalID:         goal.ID,
		Title:          goal.Title,
		Outcome:        outcome,
		Status:         &status,
		NextRunAt:      updated.NextRunAt,
		ReportRecorded: true,
	}
}

func (r *AutonomousHeartbeatRunner) recordRunFailure(goal *AutonomousGoal, err error, aborted bool) AutonomousHeartbeatGoalOutcome {
	message := errorMessage(err)
	rateLimited := IsRateLimitedError(err)
	updated, recordErr := r.store.RecordFailure(goal.ID, RecordFailureOptions{
		Error:       message,
		RateLimited: rateLimited,
	})
	if recordErr != nil {
		errorText := message
		reason := "could not record failure: " + errorMessage(recordErr)
		status := goal.Status
		return AutonomousHeartbeatGoalOutcome{
			GoalID:         goal.ID,
			Title:          goal.Title,
			Outcome:        OutcomeError,
			Error:          &errorText,
			Reason:         &reason,
			Status:         &status,
			ReportRecorded: false,
		}
	}
	outcome := OutcomeFailed
	if aborted {
		outcome = OutcomeAborted
	}
	status := updated.Status
	errorText := message
	out := AutonomousHeartbeatGoalOutcome{
		GoalID:         goal.ID,
		Title:          goal.Title,
		Outcome:        outcome,
		Error:          &errorText,
		Status:         &status,
		NextRunAt:      updated.NextRunAt,
		ReportRecorded: true,
	}
	if rateLimited {
		flag := true
		out.RateLimited = &flag
	}
	return out
}
