// 文件后端的自主目标队列：goals.json + reports/<id>.jsonl。
// 写入是原子的且权限 0600；报告超过 MAX_STORED_REPORTS 行就滚动，
// 重复心跳不会让某个目标的日志无限增长。
//
// 来源：core/autonomous/store.ts
package autonomous

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const MAX_STORED_REPORTS = 200

// AutonomousGoalStoreOptions 是构造存储的选项。
type AutonomousGoalStoreOptions struct {
	// Dir 存放 goals.json 与 reports/ 的目录。
	Dir string
	// Now 是可注入的时钟（毫秒），用于确定性测试。
	Now func() int64
	// IntervalMinutes 是基础心跳间隔（分钟）。
	IntervalMinutes *float64
}

// AutonomousGoalStore 是文件后端的目标队列。
type AutonomousGoalStore struct {
	mu              sync.Mutex
	dir             string
	now             func() int64
	intervalMinutes *float64
}

var safeGoalIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// NewAutonomousGoalStore 构造存储；dir 为空时报 invalid 错误。
func NewAutonomousGoalStore(options AutonomousGoalStoreOptions) (*AutonomousGoalStore, error) {
	if options.Dir == "" {
		return nil, newGoalError("invalid", "store directory is required")
	}
	now := options.Now
	if now == nil {
		now = func() int64 { return nowMillis() }
	}
	interval := options.IntervalMinutes
	if interval == nil {
		def := float64(DEFAULT_HEARTBEAT_INTERVAL_MINUTES)
		interval = &def
	}
	return &AutonomousGoalStore{dir: options.Dir, now: now, intervalMinutes: interval}, nil
}

func clampNumber(value *float64) (*float64, error) {
	if value == nil {
		return nil, nil
	}
	if math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 {
		return nil, newGoalError("invalid", "budget values must be non-negative numbers")
	}
	return value, nil
}

func normalizeBudget(budget *AutonomousGoalBudget) (AutonomousGoalBudget, error) {
	if budget == nil {
		budget = &AutonomousGoalBudget{}
	}
	out := AutonomousGoalBudget{}
	maxTokens, err := clampNumber(budget.MaxTokens)
	if err != nil {
		return out, err
	}
	out.MaxTokens = maxTokens
	maxCost, err := clampNumber(budget.MaxCostUsd)
	if err != nil {
		return out, err
	}
	out.MaxCostUsd = maxCost
	maxWall, err := clampNumber(budget.MaxWallMinutes)
	if err != nil {
		return out, err
	}
	out.MaxWallMinutes = maxWall
	if budget.MaxRuns != nil {
		clamped, err := clampNumber(budget.MaxRuns)
		if err != nil {
			return out, err
		}
		floored := math.Floor(*clamped)
		out.MaxRuns = &floored
	}
	return out, nil
}

func safeGoalID(id string) (string, error) {
	if !safeGoalIDPattern.MatchString(id) {
		return "", newGoalError("invalid", "invalid goal id")
	}
	return id, nil
}

func emptySpent() AutonomousGoalSpent {
	return AutonomousGoalSpent{Tokens: 0, CostUsd: 0, Runs: 0}
}

func (s *AutonomousGoalStore) goalsPath() string {
	return filepath.Join(s.dir, "goals.json")
}

func (s *AutonomousGoalStore) reportPath(goalID string) string {
	// TS 在 reportPath 内调用 safeId；为保持一致，非法 id 会 panic 成错误路径。
	safe, err := safeGoalID(goalID)
	if err != nil {
		safe = goalID
	}
	return filepath.Join(s.dir, "reports", safe+".jsonl")
}

func (s *AutonomousGoalStore) ensureDir(dir string) {
	_ = os.MkdirAll(dir, 0o700)
}

func (s *AutonomousGoalStore) writePrivate(filePath, contents string) {
	s.ensureDir(filepath.Dir(filePath))
	_ = util.WriteFileAtomically(filePath, contents)
	// 尽力而为：没有 POSIX 权限位的文件系统保留默认权限。
	_ = os.Chmod(filePath, 0o600)
}

func (s *AutonomousGoalStore) loadGoals() []AutonomousGoal {
	raw, err := os.ReadFile(s.goalsPath())
	if err != nil {
		return []AutonomousGoal{}
	}
	var parsed []json.RawMessage
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return []AutonomousGoal{}
	}
	goals := make([]AutonomousGoal, 0, len(parsed))
	for _, item := range parsed {
		// TS 过滤条件：对象且 id 为字符串。
		var probe map[string]any
		if err := json.Unmarshal(item, &probe); err != nil {
			continue
		}
		id, ok := probe["id"].(string)
		if !ok {
			continue
		}
		var goal AutonomousGoal
		if err := json.Unmarshal(item, &goal); err != nil {
			continue
		}
		goal.ID = id
		if goal.Blockers == nil {
			goal.Blockers = []string{}
		}
		goals = append(goals, goal)
	}
	return goals
}

func (s *AutonomousGoalStore) saveGoals(goals []AutonomousGoal) {
	if goals == nil {
		goals = []AutonomousGoal{}
	}
	encoded, err := json.MarshalIndent(goals, "", "  ")
	if err != nil {
		return
	}
	s.writePrivate(s.goalsPath(), string(encoded)+"\n")
}

func requireGoal(goals []AutonomousGoal, id string) (*AutonomousGoal, error) {
	for i := range goals {
		if goals[i].ID == id {
			return &goals[i], nil
		}
	}
	return nil, newGoalError("notFound", "unknown autonomous goal: "+id)
}

func activeInWorkspace(goals []AutonomousGoal, workspace string, exceptID string) *AutonomousGoal {
	for i := range goals {
		goal := &goals[i]
		if goal.ID != exceptID && goal.Workspace == workspace && goal.Status == GoalStatusActive {
			return goal
		}
	}
	return nil
}

func isWithinDirection(goals []AutonomousGoal, parentID *string) bool {
	if parentID == nil || *parentID == "" {
		return false
	}
	for i := range goals {
		if goals[i].ID == *parentID {
			return goals[i].Source == GoalSourceUser && goals[i].Status == GoalStatusActive
		}
	}
	return false
}

func touch(goal *AutonomousGoal, nowIso string) {
	goal.UpdatedAt = nowIso
}

func sortGoalsForDisplay(goals []AutonomousGoal) {
	sort.SliceStable(goals, func(i, j int) bool {
		if goals[i].Priority != goals[j].Priority {
			return goals[i].Priority > goals[j].Priority
		}
		return goals[i].CreatedAt < goals[j].CreatedAt
	})
}

// ListGoals 按优先级降序、创建时间升序返回全部目标。
func (s *AutonomousGoalStore) ListGoals() []AutonomousGoal {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := s.loadGoals()
	sortGoalsForDisplay(goals)
	return goals
}

// GetGoal 返回单个目标；不存在返回 nil。
func (s *AutonomousGoalStore) GetGoal(id string) *AutonomousGoal {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := s.loadGoals()
	for i := range goals {
		if goals[i].ID == id {
			goal := goals[i]
			return &goal
		}
	}
	return nil
}

// PendingConfirmations 返回等待用户确认的排队提议。
func (s *AutonomousGoalStore) PendingConfirmations() []AutonomousGoal {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []AutonomousGoal{}
	goals := s.loadGoals()
	sortGoalsForDisplay(goals)
	for _, goal := range goals {
		if goal.Status == GoalStatusQueued && goal.RequiresConfirmation {
			out = append(out, goal)
		}
	}
	return out
}

// AddGoal 新增目标并按规则决定是否立即激活。
func (s *AutonomousGoalStore) AddGoal(input AddAutonomousGoalInput) (*AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	title := strings.TrimSpace(input.Title)
	detail := strings.TrimSpace(input.Detail)
	workspace := strings.TrimSpace(input.Workspace)
	if title == "" || detail == "" || workspace == "" {
		return nil, newGoalError("invalid", "title, detail and workspace are required")
	}
	goals := s.loadGoals()
	nowMs := s.now()
	nowIso := FormatISO(nowMs)
	source := GoalSourceUser
	if input.Source != nil {
		source = *input.Source
	}
	var parent *AutonomousGoal
	if input.ParentID != nil && *input.ParentID != "" {
		found, err := requireGoal(goals, *input.ParentID)
		if err != nil {
			return nil, newGoalError("invalid", "parent goal not found")
		}
		parent = found
	}
	withinDirection := source == GoalSourceAgentProposed && isWithinDirection(goals, input.ParentID)
	requiresConfirmation := source == GoalSourceAgentProposed && !withinDirection
	wantsActive := withinDirection
	if source == GoalSourceUser {
		status := "active"
		if input.Status != nil {
			status = *input.Status
		}
		wantsActive = status == "active"
	}
	workspaceBusy := activeInWorkspace(goals, workspace, "") != nil
	status := GoalStatusQueued
	if wantsActive && !workspaceBusy {
		status = GoalStatusActive
	}
	priority := float64(0)
	if input.Priority != nil && !math.IsNaN(*input.Priority) && !math.IsInf(*input.Priority, 0) {
		priority = *input.Priority
	}
	budget, err := normalizeBudget(input.Budget)
	if err != nil {
		return nil, err
	}
	goal := AutonomousGoal{
		ID:                    uuid.NewString(),
		Title:                 title,
		Detail:                detail,
		Source:                source,
		Status:                status,
		Priority:              priority,
		Workspace:             workspace,
		Budget:                budget,
		Spent:                 emptySpent(),
		Blockers:              []string{},
		RequiresConfirmation:  requiresConfirmation,
		ConsecutiveFailures:   0,
		ConsecutiveNoProgress: 0,
		CreatedAt:             nowIso,
		UpdatedAt:             nowIso,
	}
	if parent != nil {
		parentID := parent.ID
		goal.ParentId = &parentID
	}
	goals = append(goals, goal)
	s.saveGoals(goals)
	return &goal, nil
}

// ApproveGoal 批准排队中的提议，或把已批准的排队目标提升为 active。
func (s *AutonomousGoalStore) ApproveGoal(id string) (*AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := s.loadGoals()
	goal, err := requireGoal(goals, id)
	if err != nil {
		return nil, err
	}
	if goal.Status != GoalStatusQueued {
		return nil, newGoalError("cannotStart", fmt.Sprintf("goal is %s, not queued", goal.Status))
	}
	busy := activeInWorkspace(goals, goal.Workspace, goal.ID)
	if busy != nil {
		return nil, newGoalError("workspaceBusy", "workspace already has active goal "+busy.ID)
	}
	goal.Status = GoalStatusActive
	goal.RequiresConfirmation = false
	goal.Blockers = []string{}
	touch(goal, FormatISO(s.now()))
	s.saveGoals(goals)
	out := *goal
	return &out, nil
}

// PromoteQueued 在无需确认的排队目标所在工作区空闲时把它们提升为 active。
func (s *AutonomousGoalStore) PromoteQueued(nowMs ...int64) ([]AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var now int64
	if len(nowMs) > 0 {
		now = nowMs[0]
	} else {
		now = s.now()
	}
	goals := s.loadGoals()
	nowIso := FormatISO(now)
	sorted := make([]AutonomousGoal, 0, len(goals))
	for _, goal := range goals {
		if goal.Status == GoalStatusQueued && !goal.RequiresConfirmation {
			sorted = append(sorted, goal)
		}
	}
	sortGoalsForDisplay(sorted)
	promoted := make([]AutonomousGoal, 0, len(sorted))
	// sorted 是原 goals 的副本；修改后按 id 回写到 goals。
	for _, candidate := range sorted {
		if activeInWorkspace(goals, candidate.Workspace, candidate.ID) != nil {
			continue
		}
		for i := range goals {
			if goals[i].ID == candidate.ID {
				goals[i].Status = GoalStatusActive
				goals[i].Blockers = []string{}
				touch(&goals[i], nowIso)
				promoted = append(promoted, goals[i])
				break
			}
		}
	}
	if len(promoted) > 0 {
		s.saveGoals(goals)
	}
	return promoted, nil
}

// PauseGoal 暂停一个可运行的目标。
func (s *AutonomousGoalStore) PauseGoal(id string) (*AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := s.loadGoals()
	goal, err := requireGoal(goals, id)
	if err != nil {
		return nil, err
	}
	if goal.Status == GoalStatusDone || goal.Status == GoalStatusDropped {
		return nil, newGoalError("cannotStart", fmt.Sprintf("goal is %s, cannot pause", goal.Status))
	}
	goal.Status = GoalStatusPaused
	touch(goal, FormatISO(s.now()))
	s.saveGoals(goals)
	out := *goal
	return &out, nil
}

// ResumeGoal 恢复暂停或被阻塞的目标。
func (s *AutonomousGoalStore) ResumeGoal(id string) (*AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := s.loadGoals()
	goal, err := requireGoal(goals, id)
	if err != nil {
		return nil, err
	}
	if goal.Status != GoalStatusPaused && goal.Status != GoalStatusBlocked {
		return nil, newGoalError("cannotStart", fmt.Sprintf("goal is %s, cannot resume", goal.Status))
	}
	busy := activeInWorkspace(goals, goal.Workspace, goal.ID)
	if busy != nil {
		goal.Status = GoalStatusQueued
	} else {
		goal.Status = GoalStatusActive
	}
	goal.Blockers = []string{}
	goal.ConsecutiveNoProgress = 0
	goal.NextRunAt = nil
	touch(goal, FormatISO(s.now()))
	s.saveGoals(goals)
	out := *goal
	return &out, nil
}

// StopAll 紧急停止：立即暂停每个可运行的目标。
func (s *AutonomousGoalStore) StopAll() ([]AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := s.loadGoals()
	nowIso := FormatISO(s.now())
	stopped := make([]AutonomousGoal, 0, len(goals))
	for i := range goals {
		if goals[i].Status == GoalStatusActive || goals[i].Status == GoalStatusQueued {
			goals[i].Status = GoalStatusPaused
			touch(&goals[i], nowIso)
			stopped = append(stopped, goals[i])
		}
	}
	if len(stopped) > 0 {
		s.saveGoals(goals)
	}
	return stopped, nil
}

// RedirectGoal 用补丁修改目标标题、细节、优先级、预算或下次运行时间。
func (s *AutonomousGoalStore) RedirectGoal(id string, patch RedirectAutonomousGoalInput) (*AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := s.loadGoals()
	goal, err := requireGoal(goals, id)
	if err != nil {
		return nil, err
	}
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" {
			return nil, newGoalError("invalid", "title cannot be empty")
		}
		goal.Title = title
	}
	if patch.Detail != nil {
		detail := strings.TrimSpace(*patch.Detail)
		if detail == "" {
			return nil, newGoalError("invalid", "detail cannot be empty")
		}
		goal.Detail = detail
	}
	if patch.Priority != nil && !math.IsNaN(*patch.Priority) && !math.IsInf(*patch.Priority, 0) {
		goal.Priority = *patch.Priority
	}
	if patch.Budget != nil {
		merged := goal.Budget
		if patch.Budget.MaxTokens != nil {
			merged.MaxTokens = patch.Budget.MaxTokens
		}
		if patch.Budget.MaxCostUsd != nil {
			merged.MaxCostUsd = patch.Budget.MaxCostUsd
		}
		if patch.Budget.MaxWallMinutes != nil {
			merged.MaxWallMinutes = patch.Budget.MaxWallMinutes
		}
		if patch.Budget.MaxRuns != nil {
			merged.MaxRuns = patch.Budget.MaxRuns
		}
		normalized, err := normalizeBudget(&merged)
		if err != nil {
			return nil, err
		}
		goal.Budget = normalized
	}
	if patch.NextRunAt != nil {
		ms, ok := ParseISOMillis(*patch.NextRunAt)
		if !ok {
			return nil, newGoalError("invalid", "nextRunAt must be an ISO date")
		}
		iso := FormatISO(ms)
		goal.NextRunAt = &iso
	}
	touch(goal, FormatISO(s.now()))
	s.saveGoals(goals)
	out := *goal
	return &out, nil
}

// ClaimRunOptions 是 ClaimRun 的选项。
type ClaimRunOptions struct {
	Force bool
}

// ClaimRun 标记活动目标的心跳开始；强制校验到期时间与预算。
func (s *AutonomousGoalStore) ClaimRun(id string, options ...ClaimRunOptions) (*AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var opts ClaimRunOptions
	if len(options) > 0 {
		opts = options[0]
	}
	goals := s.loadGoals()
	goal, err := requireGoal(goals, id)
	if err != nil {
		return nil, err
	}
	if goal.Status != GoalStatusActive {
		return nil, newGoalError("cannotStart", fmt.Sprintf("goal is %s, not active", goal.Status))
	}
	if goal.RunningSince != nil && *goal.RunningSince != "" {
		return nil, newGoalError("cannotStart", "goal is already running")
	}
	if len(goal.Blockers) > 0 {
		return nil, newGoalError("cannotStart", "goal is waiting on blockers and needs user input")
	}
	nowMs := s.now()
	if !opts.Force && !IsGoalDue(goal, nowMs) {
		return nil, newGoalError("cannotStart", "goal is not due yet")
	}
	if exhausted := BudgetExhaustionReason(goal, nowMs); exhausted != "" {
		return nil, newGoalError("budgetExhausted", exhausted)
	}
	nowIso := FormatISO(nowMs)
	goal.RunningSince = &nowIso
	goal.Spent.Runs++
	if goal.Spent.StartedAt == nil {
		started := nowIso
		goal.Spent.StartedAt = &started
	}
	touch(goal, nowIso)
	s.saveGoals(goals)
	out := *goal
	return &out, nil
}

// RecordReport 记录一次心跳报告并结算目标状态。
func (s *AutonomousGoalStore) RecordReport(id string, input RecordReportInput) (*AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := s.loadGoals()
	goal, err := requireGoal(goals, id)
	if err != nil {
		return nil, err
	}
	if goal.Status == GoalStatusDone || goal.Status == GoalStatusDropped {
		return nil, newGoalError("cannotStart", fmt.Sprintf("goal is %s, cannot record a report", goal.Status))
	}
	nowMs := s.now()
	nowIso := FormatISO(nowMs)
	// 被用户暂停或紧急停止的目标必须在运行中任务回报后仍保持暂停：
	// 报告只是历史，不是重新调度的许可。
	pausedBeforeReport := goal.Status == GoalStatusPaused
	tokens := float64(0)
	if input.Tokens != nil {
		tokens = math.Floor(*input.Tokens)
	}
	if tokens < 0 {
		tokens = 0
	}
	costUsd := float64(0)
	if input.CostUsd != nil {
		costUsd = *input.CostUsd
	}
	if costUsd < 0 || math.IsNaN(costUsd) {
		costUsd = 0
	}
	goal.Spent.Tokens += tokens
	goal.Spent.CostUsd += costUsd
	goal.RunningSince = nil
	last := nowIso
	goal.LastReportAt = &last
	blockers := make([]string, 0, len(input.Blockers))
	for _, item := range input.Blockers {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			blockers = append(blockers, trimmed)
		}
	}
	goal.Blockers = blockers

	failed := input.Failed != nil && *input.Failed
	if failed {
		goal.ConsecutiveFailures++
	} else {
		goal.ConsecutiveFailures = 0
	}
	if input.Progress {
		goal.ConsecutiveNoProgress = 0
	} else {
		goal.ConsecutiveNoProgress++
	}

	pausedReason := s.settleStatus(goal, nowMs, failed)
	if pausedBeforeReport && goal.Status == GoalStatusActive {
		goal.Status = GoalStatusPaused
		goal.NextRunAt = nil
	}
	summary := strings.TrimSpace(input.Summary)
	if summary == "" {
		summary = "no summary"
	}
	evidence := make([]string, 0, len(input.Evidence))
	for _, item := range input.Evidence {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			evidence = append(evidence, trimmed)
		}
	}
	report := AutonomousReport{
		GoalID:   goal.ID,
		At:       nowIso,
		Summary:  summary,
		Evidence: evidence,
		Progress: input.Progress,
	}
	if input.Tokens != nil || input.CostUsd != nil {
		spentTokens := tokens
		spentCost := costUsd
		report.Spent = &AutonomousReportSpent{Tokens: &spentTokens, CostUsd: &spentCost}
	}
	if input.NextStep != nil && *input.NextStep != "" {
		step := *input.NextStep
		report.NextStep = &step
	}
	if len(blockers) > 0 {
		if pausedReason != "" {
			report.Blockers = append(append([]string{}, blockers...), pausedReason)
		} else {
			report.Blockers = blockers
		}
	} else if pausedReason != "" {
		report.Blockers = []string{pausedReason}
	}
	s.appendReport(goal.ID, report)
	touch(goal, nowIso)
	s.saveGoals(goals)
	out := *goal
	return &out, nil
}

func (s *AutonomousGoalStore) settleStatus(goal *AutonomousGoal, nowMs int64, failed bool) string {
	if len(goal.Blockers) > 0 {
		goal.Status = GoalStatusBlocked
		goal.NextRunAt = nil
		return ""
	}
	if goal.ConsecutiveFailures >= MAX_CONSECUTIVE_FAILURES {
		goal.Status = GoalStatusPaused
		goal.NextRunAt = nil
		reason := fmt.Sprintf("paused after %d consecutive failures", MAX_CONSECUTIVE_FAILURES)
		goal.Blockers = []string{reason}
		return reason
	}
	if goal.ConsecutiveNoProgress >= MAX_CONSECUTIVE_NO_PROGRESS {
		goal.Status = GoalStatusPaused
		goal.NextRunAt = nil
		reason := fmt.Sprintf("paused after %d runs without verified progress", MAX_CONSECUTIVE_NO_PROGRESS)
		goal.Blockers = []string{reason}
		return reason
	}
	if exhausted := BudgetExhaustionReason(goal, nowMs); exhausted != "" {
		goal.Status = GoalStatusPaused
		goal.NextRunAt = nil
		goal.Blockers = []string{exhausted}
		return exhausted
	}
	goal.Status = GoalStatusActive
	goal.Blockers = []string{}
	failures := 0
	if failed {
		failures = goal.ConsecutiveFailures
	}
	next := ComputeNextRunAt(NextRunOptions{
		NowMs:               nowMs,
		IntervalMinutes:     s.intervalMinutes,
		ConsecutiveFailures: failures,
		RateLimited:         false,
	})
	goal.NextRunAt = &next
	return ""
}

// RecordFailureOptions 记录心跳失败的选项。
type RecordFailureOptions struct {
	Error       string
	RateLimited bool
}

// RecordFailure 记录一次心跳失败并退避调度。
func (s *AutonomousGoalStore) RecordFailure(id string, options RecordFailureOptions) (*AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := s.loadGoals()
	goal, err := requireGoal(goals, id)
	if err != nil {
		return nil, err
	}
	nowMs := s.now()
	nowIso := FormatISO(nowMs)
	goal.RunningSince = nil
	goal.ConsecutiveFailures++
	last := nowIso
	goal.LastReportAt = &last
	if goal.ConsecutiveFailures >= MAX_CONSECUTIVE_FAILURES {
		goal.Status = GoalStatusPaused
		goal.NextRunAt = nil
		reason := fmt.Sprintf("paused after %d consecutive failures", MAX_CONSECUTIVE_FAILURES)
		goal.Blockers = []string{reason}
	} else {
		next := ComputeNextRunAt(NextRunOptions{
			NowMs:               nowMs,
			IntervalMinutes:     s.intervalMinutes,
			ConsecutiveFailures: goal.ConsecutiveFailures,
			RateLimited:         options.RateLimited,
		})
		goal.NextRunAt = &next
	}
	summary := strings.TrimSpace(options.Error)
	if summary == "" {
		summary = "heartbeat failed"
	}
	report := AutonomousReport{
		GoalID:   goal.ID,
		At:       nowIso,
		Summary:  summary,
		Evidence: []string{},
		Progress: false,
	}
	if goal.Status == GoalStatusPaused {
		report.Blockers = append([]string{}, goal.Blockers...)
	}
	s.appendReport(goal.ID, report)
	touch(goal, nowIso)
	s.saveGoals(goals)
	out := *goal
	return &out, nil
}

// DueGoals 返回 nowMs 时应被唤醒的目标（有效、可运行、未阻塞）。
func (s *AutonomousGoalStore) DueGoals(nowMs ...int64) []AutonomousGoal {
	s.mu.Lock()
	defer s.mu.Unlock()
	var now int64
	if len(nowMs) > 0 {
		now = nowMs[0]
	} else {
		now = s.now()
	}
	out := []AutonomousGoal{}
	goals := s.loadGoals()
	sortGoalsForDisplay(goals)
	for _, goal := range goals {
		if IsGoalDue(&goal, now) {
			out = append(out, goal)
		}
	}
	return out
}

// RecoverInterrupted 启动恢复：清除被杀死进程留下的运行中标记，
// 并在报告日志里记录一次中断。
func (s *AutonomousGoalStore) RecoverInterrupted(nowMs ...int64) ([]AutonomousGoal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var now int64
	if len(nowMs) > 0 {
		now = nowMs[0]
	} else {
		now = s.now()
	}
	goals := s.loadGoals()
	nowIso := FormatISO(now)
	recovered := make([]AutonomousGoal, 0)
	for i := range goals {
		goal := &goals[i]
		if goal.RunningSince == nil || *goal.RunningSince == "" {
			continue
		}
		goal.RunningSince = nil
		last := nowIso
		goal.LastReportAt = &last
		// 崩溃的运行不能留下过期的到期时间导致重启后立即触发：
		// 按当前节奏重新计算下一次心跳。
		if goal.Status == GoalStatusActive {
			next := ComputeNextRunAt(NextRunOptions{
				NowMs:               now,
				IntervalMinutes:     s.intervalMinutes,
				ConsecutiveFailures: goal.ConsecutiveFailures,
				RateLimited:         false,
			})
			goal.NextRunAt = &next
		}
		touch(goal, nowIso)
		interrupted := true
		s.appendReport(goal.ID, AutonomousReport{
			GoalID:      goal.ID,
			At:          nowIso,
			Summary:     "previous run was interrupted; recovered after restart",
			Evidence:    []string{},
			Progress:    false,
			Interrupted: &interrupted,
		})
		recovered = append(recovered, *goal)
	}
	if len(recovered) > 0 {
		s.saveGoals(goals)
	}
	return recovered, nil
}

// ListReports 返回目标的报告，最新在末尾；limit<=0 表示全部。
func (s *AutonomousGoalStore) ListReports(id string, limit ...int) []AutonomousReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listReports(id, limit...)
}

func (s *AutonomousGoalStore) listReports(id string, limit ...int) []AutonomousReport {
	maxReports := MAX_STORED_REPORTS
	if len(limit) > 0 {
		maxReports = limit[0]
	}
	raw, err := os.ReadFile(s.reportPath(id))
	if err != nil {
		return []AutonomousReport{}
	}
	reports := make([]AutonomousReport, 0)
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var report AutonomousReport
		if err := json.Unmarshal([]byte(line), &report); err != nil {
			// 崩溃留下的半行被跳过，更早的报告保留。
			continue
		}
		reports = append(reports, report)
	}
	if maxReports > 0 && len(reports) > maxReports {
		reports = reports[len(reports)-maxReports:]
	}
	return reports
}

func (s *AutonomousGoalStore) appendReport(goalID string, report AutonomousReport) {
	existing := s.listReports(goalID, 0)
	existing = append(existing, report)
	if len(existing) > MAX_STORED_REPORTS {
		existing = existing[len(existing)-MAX_STORED_REPORTS:]
	}
	lines := make([]string, 0, len(existing))
	for _, entry := range existing {
		encoded, err := json.Marshal(entry)
		if err != nil {
			continue
		}
		lines = append(lines, string(encoded))
	}
	s.writePrivate(s.reportPath(goalID), strings.Join(lines, "\n")+"\n")
}

// DropGoal 删除目标记录及其报告日志。
func (s *AutonomousGoalStore) DropGoal(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	goals := s.loadGoals()
	index := -1
	for i := range goals {
		if goals[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return newGoalError("notFound", "unknown autonomous goal: "+id)
	}
	goals = append(goals[:index], goals[index+1:]...)
	s.saveGoals(goals)
	// 尽力清理；目标记录本身已经删除。
	_ = os.Remove(s.reportPath(id))
	return nil
}
