// 工具调用分批规划：把一批调用按槽声明切成步骤，保持原始顺序。
// 来源：core/tools/specs/planner.ts
package specs

// PlannedToolCall 是一次已规划的工具调用。
type PlannedToolCall[T any] struct {
	Call  T
	Index int
	// Keys 是运行期间必须持有的槽；为空表示不串行，可与其他无键调用同一步。
	Keys []string
	// ParallelCount 是此调用所在步骤的调用数，供工具按并行度分摊输出预算。
	ParallelCount int
}

// ExecutionStep 是一个并发步骤。
type ExecutionStep[T any] struct {
	// Calls 是步骤内可彼此并发的调用。
	Calls []PlannedToolCall[T]
	// Barrier 为 true 表示步骤必须等前一步全部结束才能开始。
	Barrier bool
}

// ExecutionPlan 是整批调用的规划结果。
type ExecutionPlan[T any] struct {
	Steps []ExecutionStep[T]
	// All 是按原始顺序排列的全部计划调用。
	All []PlannedToolCall[T]
}

// PlanToolCalls 为一批工具调用排序执行。
//
// 保留原始顺序有两个原因：工具结果按索引回填历史；部分模型训练过
// 有顺序语义的调用（如先写后读同一文件）。因此不按桶排序，而是一次遍历
// 产出步骤：无键调用聚入当前步骤直到读上限；占槽调用关闭当前步骤并
// 开启一个等在其后的新步骤。
// name / arguments 适配 TS 泛型的字段约束（Go 不支持字段约束）。
func PlanToolCalls[T any](
	calls []T,
	nameOf func(T) string,
	argumentsOf func(T) map[string]any,
) ExecutionPlan[T] {
	return PlanToolCallsUsing(calls, func(call T) ConcurrencyClaim {
		return ClaimForToolCall(nameOf(call), argumentsOf(call))
	})
}

// PlanToolCallsUsing 与 PlanToolCalls 相同，但由调用方给出每个调用的并发声明
// （例如按工具自身的并发安全标记判定）。
func PlanToolCallsUsing[T any](
	calls []T,
	claimOf func(T) ConcurrencyClaim,
) ExecutionPlan[T] {
	steps := make([]ExecutionStep[T], 0)
	current := make([]PlannedToolCall[T], 0)
	currentHasBarrier := false

	flush := func() {
		if len(current) == 0 {
			return
		}
		steps = append(steps, ExecutionStep[T]{Calls: current, Barrier: currentHasBarrier})
		current = make([]PlannedToolCall[T], 0)
		currentHasBarrier = false
	}

	for index, call := range calls {
		claim := claimOf(call)
		keys := claim.Keys
		if claim.Exclusive {
			keys = []string{GlobalSlot}
		}

		if len(keys) == 0 {
			current = append(current, PlannedToolCall[T]{Call: call, Index: index, Keys: keys, ParallelCount: 1})
			if len(current) >= MAXParallelReads {
				flush()
			}
			continue
		}

		// 占槽调用不能与任何调用共享步骤，因此结束当前步骤并单独成步。
		flush()
		current = append(current, PlannedToolCall[T]{Call: call, Index: index, Keys: keys, ParallelCount: 1})
		currentHasBarrier = true
		flush()
	}

	flush()

	// 并行数是步骤的属性而非调用的属性，分组确定后再回填。
	for stepIndex := range steps {
		size := len(steps[stepIndex].Calls)
		for callIndex := range steps[stepIndex].Calls {
			steps[stepIndex].Calls[callIndex].ParallelCount = size
		}
	}

	all := make([]PlannedToolCall[T], 0)
	for _, step := range steps {
		all = append(all, step.Calls...)
	}
	return ExecutionPlan[T]{Steps: steps, All: all}
}
