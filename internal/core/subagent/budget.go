// 委派运行的预算记账，供团队与工作流宿主共用。
// 记账器只累计每次完成的委派报告并说明是否越过上限；越限的含义由拥有预算的宿主决定。
//
// 来源：core/subagent/budget.ts
package subagent

import (
	"fmt"
	"sync"
)

// SubagentUsageReport 是一次完成的委派消耗（来自其结果）。
type SubagentUsageReport struct {
	PromptTokens     float64 `json:"promptTokens"`
	CompletionTokens float64 `json:"completionTokens"`
	CostUsd          float64 `json:"costUsd"`
	// SessionID 是消耗所属的子会话。存在时数据按该会话累计总量读取，
	// 恢复并报告新的累计值时只累加差值，避免重复计费。
	SessionID string `json:"sessionId,omitempty"`
}

// BudgetTrackerOptions 是预算上限选项。
type BudgetTrackerOptions struct {
	// BudgetUsd 是美元上限；nil 表示不限制。
	BudgetUsd *float64
	// BudgetTokens 是 prompt+completion token 上限；nil 表示不限制。
	BudgetTokens *float64
}

// BudgetStatus 是当前预算状态。
type BudgetStatus struct {
	Exceeded         bool     `json:"exceeded"`
	Reason           *string  `json:"reason,omitempty"` // budget_usd | budget_tokens
	CostUsd          float64  `json:"costUsd"`
	PromptTokens     float64  `json:"promptTokens"`
	CompletionTokens float64  `json:"completionTokens"`
	Tokens           float64  `json:"tokens"`
	BudgetUsd        *float64 `json:"budgetUsd,omitempty"`
	BudgetTokens     *float64 `json:"budgetTokens,omitempty"`
	RemainingUsd     *float64 `json:"remainingUsd,omitempty"`
	RemainingTokens  *float64 `json:"remainingTokens,omitempty"`
}

// BudgetExceededError 在预算越限时由 AssertWithinBudget 抛出。
type BudgetExceededError struct {
	Status BudgetStatus
}

func (e *BudgetExceededError) Error() string {
	if e.Status.Reason != nil && *e.Status.Reason == "budget_tokens" {
		budget := 0.0
		if e.Status.BudgetTokens != nil {
			budget = *e.Status.BudgetTokens
		}
		return fmt.Sprintf("Subagent token budget exceeded: %s of %s tokens used.", formatBudgetNumber(e.Status.Tokens), formatBudgetNumber(budget))
	}
	budget := 0.0
	if e.Status.BudgetUsd != nil {
		budget = *e.Status.BudgetUsd
	}
	return fmt.Sprintf("Subagent budget exceeded: $%.4f of $%s used.", e.Status.CostUsd, formatBudgetNumber(budget))
}

func formatBudgetNumber(value float64) string {
	if value == float64(int64(value)) {
		return fmt.Sprintf("%d", int64(value))
	}
	return fmt.Sprintf("%g", value)
}

// BudgetTracker 累计每次委派的用量并判断是否越限。
type BudgetTracker interface {
	// Record 加入一次委派的用量并返回结果状态。超额时不抛错：钱已经花掉，必须留在总数里。
	Record(usage SubagentUsageReport) BudgetStatus
	// Status 返回当前总数与是否越限。
	Status() BudgetStatus
	// AssertWithinBudget 在越限时返回 BudgetExceededError。
	AssertWithinBudget() error
}

type budgetTracker struct {
	mu               sync.Mutex
	budgetUsd        *float64
	budgetTokens     *float64
	costUsd          float64
	promptTokens     float64
	completionTokens float64
	lastBySession    map[string]sessionUsage
}

type sessionUsage struct {
	promptTokens     float64
	completionTokens float64
	costUsd          float64
}

func validateBudget(name string, value *float64) error {
	if value != nil && (*value <= 0 || *value != *value) {
		return fmt.Errorf("%s must be a positive number when set.", name)
	}
	return nil
}

func nonNegative(value float64) float64 {
	if value > 0 && value == value {
		return value
	}
	return 0
}

// CreateBudgetTracker 构造预算记账器；非法上限返回 RangeError 等价错误。
func CreateBudgetTracker(options BudgetTrackerOptions) (BudgetTracker, error) {
	if err := validateBudget("budgetUsd", options.BudgetUsd); err != nil {
		return nil, err
	}
	if err := validateBudget("budgetTokens", options.BudgetTokens); err != nil {
		return nil, err
	}
	return &budgetTracker{
		budgetUsd:     options.BudgetUsd,
		budgetTokens:  options.BudgetTokens,
		lastBySession: map[string]sessionUsage{},
	}, nil
}

func (t *budgetTracker) statusLocked() BudgetStatus {
	tokens := t.promptTokens + t.completionTokens
	usdExceeded := t.budgetUsd != nil && t.costUsd > *t.budgetUsd
	tokensExceeded := t.budgetTokens != nil && tokens > *t.budgetTokens
	status := BudgetStatus{
		Exceeded:         usdExceeded || tokensExceeded,
		CostUsd:          t.costUsd,
		PromptTokens:     t.promptTokens,
		CompletionTokens: t.completionTokens,
		Tokens:           tokens,
	}
	if usdExceeded {
		reason := "budget_usd"
		status.Reason = &reason
	} else if tokensExceeded {
		reason := "budget_tokens"
		status.Reason = &reason
	}
	if t.budgetUsd != nil {
		budget := *t.budgetUsd
		remaining := budget - t.costUsd
		if remaining < 0 {
			remaining = 0
		}
		status.BudgetUsd = &budget
		status.RemainingUsd = &remaining
	}
	if t.budgetTokens != nil {
		budget := *t.budgetTokens
		remaining := budget - tokens
		if remaining < 0 {
			remaining = 0
		}
		status.BudgetTokens = &budget
		status.RemainingTokens = &remaining
	}
	return status
}

func (t *budgetTracker) Record(usage SubagentUsageReport) BudgetStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	report := sessionUsage{
		promptTokens:     nonNegative(usage.PromptTokens),
		completionTokens: nonNegative(usage.CompletionTokens),
		costUsd:          nonNegative(usage.CostUsd),
	}
	delta := report
	if usage.SessionID != "" {
		if previous, ok := t.lastBySession[usage.SessionID]; ok {
			delta = sessionUsage{
				promptTokens:     maxZero(report.promptTokens - previous.promptTokens),
				completionTokens: maxZero(report.completionTokens - previous.completionTokens),
				costUsd:          maxZero(report.costUsd - previous.costUsd),
			}
		}
		t.lastBySession[usage.SessionID] = report
	}
	t.promptTokens += delta.promptTokens
	t.completionTokens += delta.completionTokens
	t.costUsd += delta.costUsd
	return t.statusLocked()
}

func maxZero(value float64) float64 {
	if value < 0 {
		return 0
	}
	return value
}

func (t *budgetTracker) Status() BudgetStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.statusLocked()
}

func (t *budgetTracker) AssertWithinBudget() error {
	status := t.Status()
	if status.Exceeded {
		return &BudgetExceededError{Status: status}
	}
	return nil
}

const MAX_TRACKED_SESSIONS = 100

var (
	sessionBudgetMu sync.Mutex
	sessionTrackers = map[string]BudgetTracker{}
	sessionOrder    []string
)

// RecordSessionSubagentUsage 把一次完成的委派记到派生它的会话账本上。
func RecordSessionSubagentUsage(parentSessionID string, usage SubagentUsageReport) BudgetStatus {
	sessionBudgetMu.Lock()
	defer sessionBudgetMu.Unlock()
	tracker, ok := sessionTrackers[parentSessionID]
	if !ok {
		tracker, _ = CreateBudgetTracker(BudgetTrackerOptions{})
		sessionTrackers[parentSessionID] = tracker
		sessionOrder = append(sessionOrder, parentSessionID)
		if len(sessionTrackers) > MAX_TRACKED_SESSIONS {
			oldest := sessionOrder[0]
			sessionOrder = sessionOrder[1:]
			if oldest != parentSessionID {
				delete(sessionTrackers, oldest)
			}
		}
	}
	return tracker.Record(usage)
}

// GetSessionSubagentBudget 返回该会话累计的委派消耗，没有记录返回 nil。
func GetSessionSubagentBudget(parentSessionID string) *BudgetStatus {
	sessionBudgetMu.Lock()
	defer sessionBudgetMu.Unlock()
	tracker, ok := sessionTrackers[parentSessionID]
	if !ok {
		return nil
	}
	status := tracker.Status()
	return &status
}

// ResetSessionSubagentBudgets 是测试缝：清空所有会话账本。
func ResetSessionSubagentBudgets() {
	sessionBudgetMu.Lock()
	defer sessionBudgetMu.Unlock()
	sessionTrackers = map[string]BudgetTracker{}
	sessionOrder = nil
}
