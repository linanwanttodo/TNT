// 委派深度记账。
// 只存在内存里的深度限制会被恢复会话重置（恢复后的 agent 看起来像新的顶层 agent），
// 所以深度随会话持久化，并与运行时深度取最大值：运行时可以加深计数，但永远不能降低。
//
// 来源：core/subagent/depth.ts
package subagent

import (
	"fmt"
	"math"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const DEFAULT_MAX_SUBAGENT_DEPTH = 1

// TEAM_RUN_MAX_SUBAGENT_DEPTH 是召集团队运行时的深度上限：lead 在深度 1，
// 能委派深度 2 的成员；成员不能再委派，所以团队是两层树。
const TEAM_RUN_MAX_SUBAGENT_DEPTH = 2

// DelegationDepthHeader 是会话创建时记录的深度头。
type DelegationDepthHeader struct {
	DelegationDepth *int
}

// DelegationContext 是判断能否继续委派的上下文。
type DelegationContext struct {
	DelegationDepth    int
	MaxDelegationDepth int
}

// SubagentDepthError 表示委派深度超过上限。
type SubagentDepthError struct {
	AttemptedDepth     int
	MaxDelegationDepth int
}

func (e *SubagentDepthError) Error() string {
	return fmt.Sprintf("Cannot delegate any deeper: this agent is already at depth %d, which is the configured maximum of %d.", e.AttemptedDepth-1, e.MaxDelegationDepth)
}

// DelegationDepthOf 合并持久化深度与运行时深度，取较大值。
func DelegationDepthOf(header *DelegationDepthHeader, runtimeDepth *int) int {
	fromHeader := 0
	if header != nil && header.DelegationDepth != nil {
		fromHeader = *header.DelegationDepth
	}
	fromRuntime := 0
	if runtimeDepth != nil {
		fromRuntime = *runtimeDepth
	}
	if fromHeader > fromRuntime {
		return fromHeader
	}
	return fromRuntime
}

var maxSafeInteger = int64(1<<53 - 1)

// ResolveChildDepth 计算子级委派深度。
func ResolveChildDepth(parent DelegationContext, header *DelegationDepthHeader) (int, error) {
	parentDepth := parent.DelegationDepth
	if header != nil && header.DelegationDepth != nil && *header.DelegationDepth > parentDepth {
		parentDepth = *header.DelegationDepth
	}
	childDepth := parentDepth + 1
	if int64(childDepth) > maxSafeInteger || int64(childDepth) < math.MinInt32 {
		return 0, fmt.Errorf("%s", i18n.T("subagent.depthOverflow", map[string]any{"depth": parentDepth}))
	}
	if childDepth > parent.MaxDelegationDepth {
		return 0, &SubagentDepthError{AttemptedDepth: childDepth, MaxDelegationDepth: parent.MaxDelegationDepth}
	}
	return childDepth, nil
}

// CanDelegate 判断上下文是否还能继续委派。
func CanDelegate(context DelegationContext) bool {
	limit := context.MaxDelegationDepth
	if limit < 1 {
		limit = 1
	}
	return context.DelegationDepth+1 <= limit
}
