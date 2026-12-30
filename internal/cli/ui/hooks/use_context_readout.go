// 页脚读数：会话缓存命中率（按 provider 的读/写/未命中三分法）与实测上下文占比。
// 两项都取自 /cost 报告的同一组数字；只有会话账本尚无缓存总量时，才回退到最近一轮的命中率。
//
// 来源：extensions/cli/src/ui/hooks/useContextReadout.ts
package hooks

import (
	clicache "github.com/linanwanttodo/TNT/internal/cli/cache"
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	corecache "github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/stream"
)

// ContextData 是上下文读数的输入。
type ContextData struct {
	TokenCount    *int
	Percentage    *float64
	ContextWindow int
}

// UseContextReadout 计算页脚读数；没有可显示内容时返回 nil（对应 undefined）。
func UseContextReadout(contextData *ContextData) *string {
	sessionPercent := clicache.GetCacheHitRatio(session.GetSessionUsage())
	last := corecache.GetLastRequestCacheState(nil)
	var rate *float64
	if sessionPercent == nil {
		if last != nil {
			value := last.HitRate
			rate = &value
		} else {
			rate = stream.LastRoundCacheRate()
		}
	} else {
		value := *sessionPercent / 100
		rate = &value
	}
	context := ""
	if contextData != nil {
		context = utils.FormatContextUsage(utils.ContextUsage{
			Tokens:        contextData.TokenCount,
			ContextWindow: contextData.ContextWindow,
			Percent:       contextData.Percentage,
		})
	}
	readout := utils.FormatStatusReadout(utils.StatusReadoutInput{
		Rate:       rate,
		Context:    context,
		CacheLabel: i18n.T("status.cache", nil),
	})
	if readout == "" {
		return nil
	}
	return &readout
}
