// 单行用量读数：上下文占用、缓存命中率、输出数、成本，无数字的组直接省略。
//
// 来源：extensions/cli/src/ui/utils/contextUsageLine.ts
package utils

import (
	"fmt"
	"math"
	"strings"
)

const usageLineSeparator = " · "

// UsageLineLabels 是各段的本地化标签。
type UsageLineLabels struct {
	Ctx   string
	Cache string
	Out   string
	Cost  string
}

// UsageCoverage 说明缓存命中率覆盖的轮次数。
type UsageCoverage struct {
	Reported int
	Sent     int
}

// UsageLineInput 是单行用量读数的输入。
type UsageLineInput struct {
	UsedTokens        *int
	LimitTokens       *int
	ContextPercentage *float64
	CacheHitRatio     *float64
	UsageCoverage     *UsageCoverage
	OutputTokens      *int
	Cost              *float64
	CostGroup         string
	Labels            UsageLineLabels
}

// CompactTokenCount 把 18200 输出为 18.2k、200000 输出为 200k。
func CompactTokenCount(count int) string {
	if count < 1000 {
		return fmt.Sprintf("%d", count)
	}
	thousands := float64(count) / 1000
	var text string
	if thousands >= 100 {
		text = fmt.Sprintf("%d", int(math.Round(thousands)))
	} else {
		text = formatTruncatedFloat(math.Round(thousands*10) / 10)
	}
	return text + "k"
}

// FormatCostAmount 输出 `$0.31` 或在更小时 `$0.0042`。
func FormatCostAmount(cost float64) string {
	if cost >= 0.01 {
		return fmt.Sprintf("$%.2f", cost)
	}
	return fmt.Sprintf("$%.4f", cost)
}

func percentText(value float64, fractionDigits ...int) string {
	digits := 0
	if len(fractionDigits) > 0 {
		digits = fractionDigits[0]
	}
	clamped := math.Min(100, math.Max(0, value))
	return fmt.Sprintf("%.*f%%", digits, clamped)
}

// ContextUsageLine 组装单行用量；没有任何分组时 ok 为 false。
func ContextUsageLine(input UsageLineInput) (string, bool) {
	groups := make([]string, 0, 4)
	labels := input.Labels

	if input.UsedTokens != nil && input.LimitTokens != nil && *input.LimitTokens > 0 {
		groups = append(groups, fmt.Sprintf("%s %s/%s (%s)",
			labels.Ctx,
			CompactTokenCount(*input.UsedTokens),
			CompactTokenCount(*input.LimitTokens),
			percentText(float64(*input.UsedTokens)/float64(*input.LimitTokens)*100),
		))
	} else if input.ContextPercentage != nil {
		groups = append(groups, fmt.Sprintf("%s %s", labels.Ctx, percentText(*input.ContextPercentage)))
	}

	if input.CacheHitRatio != nil && labels.Cache != "" {
		shown := ""
		if coverage := input.UsageCoverage; coverage != nil && coverage.Sent > coverage.Reported {
			shown = fmt.Sprintf(" (%d/%d)", coverage.Reported, coverage.Sent)
		}
		groups = append(groups, fmt.Sprintf("%s %s%s", labels.Cache, percentText(*input.CacheHitRatio, 2), shown))
	}
	if input.OutputTokens != nil && labels.Out != "" {
		groups = append(groups, fmt.Sprintf("%s %s", labels.Out, CompactTokenCount(*input.OutputTokens)))
	}
	if input.CostGroup != "" {
		groups = append(groups, input.CostGroup)
	} else if input.Cost != nil && *input.Cost > 0 && labels.Cost != "" {
		groups = append(groups, fmt.Sprintf("%s %s", labels.Cost, FormatCostAmount(*input.Cost)))
	}

	if len(groups) == 0 {
		return "", false
	}
	return strings.Join(groups, usageLineSeparator), true
}

// formatTruncatedFloat 输出 JS `${number}` 风格的最短小数（去掉尾随 .0）。
func formatTruncatedFloat(value float64) string {
	if value == math.Trunc(value) {
		return fmt.Sprintf("%d", int64(value))
	}
	return fmt.Sprintf("%g", value)
}
