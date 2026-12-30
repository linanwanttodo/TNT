// 上下文读数：按 pi 的测量口径，用 provider 对最近一次请求上报的
// prompt-token 数除以模型上下文窗口。本地重数历史既非实测也不便宜，
// 而它正是触发压缩的判据，所以界面与触发器必须一致。
// 会话首次请求前没有实测数字，读数如实显示未知，不编造数值。
//
// 来源：extensions/cli/src/ui/hooks/useContextPercentage.ts
package hooks

import (
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// ContextPercentage 是上下文占比读数。
type ContextPercentage struct {
	TokenCount    *int
	Percentage    *float64
	ContextWindow int
}

// UseContextPercentage 计算当前请求的上下文占比；model 为 nil 返回 nil。
// chatHistory 是重读信号：测量值随回复到达，而回复到达时历史会变化。
func UseContextPercentage(chatHistory []core.ChatHistoryItem, model *coreutils.ModelConfig) *ContextPercentage {
	if model == nil {
		return nil
	}

	var measured *int
	if key := cache.CurrentPromptCacheKey(); key != nil {
		if request := compaction.MeasuredRequestFor(*key); request != nil {
			tokens := request.PromptTokens
			measured = &tokens
		}
	}

	limit := coreutils.GetModelContextLimit(*model, nil)
	usage := utils.ContextUsageFrom(measured, limit)
	return &ContextPercentage{
		TokenCount:    usage.Tokens,
		Percentage:    usage.Percent,
		ContextWindow: usage.ContextWindow,
	}
}
