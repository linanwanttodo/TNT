// 每轮对话的预算：默认没有轮数上限，回合随模型持续请求工具而继续，
// 只在真正结束时停下（模型不再调工具、用户中止或以下保护触发）。
// 调用方仍可显式指定上限（CLI 的 --max-steps）。
// 保护：重复输出（loopDetector）、压缩连续失败、上下文不可恢复、墙钟时限。
// 相同参数重复调用工具不是边界：repeatCallGuard 只给建议。
//
// 来源：core/loop/turnBudget.ts
package loop

// TurnBudgetLimits 是轮次预算的限制。
type TurnBudgetLimits struct {
	// MaxSteps 可选上限；未设置时循环随模型继续。
	MaxSteps *int
	// MaxConsecutiveCompactionFailures 自动压缩连续失败次数上限。
	MaxConsecutiveCompactionFailures int
	// CompactionMinReductionRatio 压缩缩减比例低于该值算白花一次模型调用。
	CompactionMinReductionRatio float64
}

// DefaultTurnBudgetLimits 与 TS 默认值一致。
var DefaultTurnBudgetLimits = TurnBudgetLimits{
	MaxConsecutiveCompactionFailures: 3,
	CompactionMinReductionRatio:      0.01,
}

// TurnBudgetState 是记录一轮后的状态。
type TurnBudgetState string

const (
	TurnBudgetOK             TurnBudgetState = "ok"
	TurnBudgetStepsExhausted TurnBudgetState = "steps_exhausted"
)

// TurnBudget 是一个用户轮次的可变计数。
type TurnBudget struct {
	Limits TurnBudgetLimits

	// StepsDone 是已完成的模型轮数（包括只做了压缩的轮次）。
	StepsDone int

	consecutiveCompactionFailures int
}

// NewTurnBudget 创建预算；limits 为 nil 时使用默认值。
func NewTurnBudget(limits *TurnBudgetLimits) *TurnBudget {
	effective := DefaultTurnBudgetLimits
	if limits != nil {
		if limits.MaxSteps != nil {
			v := *limits.MaxSteps
			effective.MaxSteps = &v
		}
		if limits.MaxConsecutiveCompactionFailures != 0 {
			effective.MaxConsecutiveCompactionFailures = limits.MaxConsecutiveCompactionFailures
		}
		if limits.CompactionMinReductionRatio != 0 {
			effective.CompactionMinReductionRatio = limits.CompactionMinReductionRatio
		}
	}
	return &TurnBudget{Limits: effective}
}

// StepsExhausted 报告显式配置的轮数上限是否已到。
func (b *TurnBudget) StepsExhausted() bool {
	return b.Limits.MaxSteps != nil && b.StepsDone >= *b.Limits.MaxSteps
}

// CompactionCircuitOpen 报告自动压缩是否已连续失败太多次。
func (b *TurnBudget) CompactionCircuitOpen() bool {
	return b.consecutiveCompactionFailures >= b.Limits.MaxConsecutiveCompactionFailures
}

// RecordStep 记录完成一轮：一轮即进展（循环只在模型请求工具时继续）。
func (b *TurnBudget) RecordStep() TurnBudgetState {
	b.StepsDone++
	if b.StepsExhausted() {
		return TurnBudgetStepsExhausted
	}
	return TurnBudgetOK
}

// RecordCompaction 记录一次压缩结果并报告它是否值得：几乎没缩短历史的压缩
// 按失败计，因为下一轮成本不变。
func (b *TurnBudget) RecordCompaction(reductionRatio *float64) bool {
	worthwhile := reductionRatio != nil && *reductionRatio >= b.Limits.CompactionMinReductionRatio
	if worthwhile {
		b.consecutiveCompactionFailures = 0
	} else {
		b.consecutiveCompactionFailures++
	}
	return worthwhile
}

// ResetForNewTurn 重置每个用户轮次的计数。
func (b *TurnBudget) ResetForNewTurn() {
	b.StepsDone = 0
	b.consecutiveCompactionFailures = 0
}
