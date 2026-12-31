// 上下文预算提示：当本轮可用窗口快满时，在最新的用户消息里放一句提醒，
// 静默阈值以下是噪声，并且只在便宜的 provider 测量值已经逼近阈值时才精确计数。
//
// 来源：extensions/cli/src/compaction/contextBudget.ts
package compaction

import (
	"fmt"
	"math"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

const speakAt = 0.75

// BudgetInput 是预算提示所需的数据。
type BudgetInput struct {
	// Measured 是 provider 对上一轮同前缀请求上报的输入 token。
	Measured *int
	// Count 是精确本地计数，只在便宜的检查判断可能需要时才调用。
	Count func() int
	// Limit 是模型上下文窗口。
	Limit int
	// Reserve 是本轮回复保留的空间，避免提示反而招来拒答。
	Reserve int
}

// BudgetNoteFrom 在可用窗口超过四分之三已使用时返回提示文本；否则返回 nil。
func BudgetNoteFrom(input BudgetInput) *string {
	usable := max(0, input.Limit-input.Reserve)
	if usable == 0 {
		return nil
	}
	threshold := float64(usable) * speakAt
	if input.Measured != nil && float64(*input.Measured) < threshold {
		return nil
	}
	used := input.Count()
	if float64(used) < threshold {
		return nil
	}
	left := max(0, usable-used)
	note := fmt.Sprintf(
		"Context budget: about %d of %d usable tokens are already in this conversation, leaving %d. "+
			"Prefer working from what you have read and summarising it over reading more.",
		roundToHundred(used), roundToHundred(usable), roundToHundred(left),
	)
	return &note
}

// roundToHundred 四舍五入到百位，因为数字本身就是估算。
func roundToHundred(tokens int) int {
	return max(0, int(math.Round(float64(tokens)/100.0))*100)
}

// DescribeContextBudget 返回真实历史与模型对应的预算提示。
func DescribeContextBudget(history []core.ChatHistoryItem, model utils.ModelConfig) *string {
	var measured *int
	if key := cache.CurrentPromptCacheKey(); key != nil {
		if record := corecompaction.MeasuredRequestFor(*key); record != nil {
			value := record.PromptTokens
			measured = &value
		}
	}
	limit := utils.GetModelContextLimit(model, nil)
	maxOutput := float64(utils.GetModelMaxTokens(model, nil))
	budget, _ := coreutil.ResolveDynamicCompactionBudget(float64(limit), coreutil.DynamicCompactionOverrides{MaxOutputTokens: &maxOutput})
	return BudgetNoteFrom(BudgetInput{
		Measured: measured,
		Count:    func() int { return utils.CountChatHistoryTokens(history, model) },
		Limit:    limit,
		// 使用动态保留值而非模型完整输出上限：384k 是单次回复的天花板，不是每轮预留的空间。
		Reserve: budget.ReserveTokens,
	})
}
