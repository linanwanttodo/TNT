// 上下文与用量读数：按 pi 的口径计算，百分比来自 provider 实测的 prompt tokens。
//
// 来源：extensions/cli/src/ui/utils/contextReadout.ts
package utils

import (
	"fmt"
	"math"
	"strings"
)

// FormatTokens 按紧凑单位格式化 token 数：1234、12.3k、1.2M。
func FormatTokens(count float64) string {
	if count < 1000 {
		return formatJSNumber(count)
	}
	if count < 10000 {
		return jsToFixed(count/1000, 1) + "k"
	}
	if count < 1000000 {
		return fmt.Sprintf("%dk", int(math.Round(count/1000)))
	}
	if count < 10000000 {
		return jsToFixed(count/1000000, 1) + "M"
	}
	return fmt.Sprintf("%dM", int(math.Round(count/1000000)))
}

// ContextUsage 是上下文占用读数。
type ContextUsage struct {
	Tokens        *int
	ContextWindow int
	Percent       *float64
}

// ContextUsageFrom 计算上下文占比；未声明窗口或未实测时返回空值。
func ContextUsageFrom(measuredPromptTokens *int, contextWindow int) ContextUsage {
	if contextWindow <= 0 {
		return ContextUsage{Tokens: nil, ContextWindow: 0, Percent: nil}
	}
	if measuredPromptTokens == nil || *measuredPromptTokens <= 0 {
		return ContextUsage{Tokens: nil, ContextWindow: contextWindow, Percent: nil}
	}
	percent := float64(*measuredPromptTokens) / float64(contextWindow) * 100
	tokens := *measuredPromptTokens
	return ContextUsage{
		Tokens:        &tokens,
		ContextWindow: contextWindow,
		Percent:       &percent,
	}
}

// FormatContextUsage 输出 `42.1%/200k`，未知时为 `?/200k`。
func FormatContextUsage(usage ContextUsage) string {
	window := FormatTokens(float64(usage.ContextWindow))
	if usage.Percent == nil || usage.Tokens == nil {
		return "?/" + window
	}
	return jsToFixed(*usage.Percent, 1) + "%/" + window
}

// UsageTotals 是单轮用量汇总。
type UsageTotals struct {
	Input      float64
	Output     float64
	CacheRead  float64
	CacheWrite float64
	Cost       float64
}

// EmptyUsageTotals 返回全零用量。
func EmptyUsageTotals() UsageTotals {
	return UsageTotals{}
}

// StatusReadoutInput 是底部状态读数输入。
type StatusReadoutInput struct {
	Rate       *float64
	Context    string
	CacheLabel string
}

// FormatStatusReadout 只保留缓存命中率与实测上下文占比。
func FormatStatusReadout(input StatusReadoutInput) string {
	parts := make([]string, 0, 2)
	if input.Rate != nil && *input.Rate > 0 {
		parts = append(parts, input.CacheLabel+" "+jsToFixed(*input.Rate*100, 1)+"%")
	}
	if input.Context != "" {
		parts = append(parts, input.Context)
	}
	return strings.Join(parts, " ")
}

// FormatTurnUsage 输出本轮用量分段：读、写、缓存命中、缓存存储、命中率、成本。
func FormatTurnUsage(totals UsageTotals, latestPromptTokens float64) []string {
	parts := make([]string, 0, 6)
	if totals.Input > 0 {
		parts = append(parts, "↑"+FormatTokens(totals.Input))
	}
	if totals.Output > 0 {
		parts = append(parts, "↓"+FormatTokens(totals.Output))
	}
	if totals.CacheRead > 0 {
		parts = append(parts, "R"+FormatTokens(totals.CacheRead))
	}
	if totals.CacheWrite > 0 {
		parts = append(parts, "W"+FormatTokens(totals.CacheWrite))
	}
	if totals.CacheRead > 0 && latestPromptTokens > 0 {
		rate := totals.CacheRead / latestPromptTokens * 100
		parts = append(parts, "CH"+jsToFixed(rate, 1)+"%")
	}
	if totals.Cost > 0 {
		parts = append(parts, "$"+jsToFixed(totals.Cost, 3))
	}
	return parts
}

// formatJSNumber 输出整数或保留最短小数（TS Number#toString 的常用形态）。
func formatJSNumber(value float64) string {
	if value == math.Trunc(value) {
		return fmt.Sprintf("%d", int64(value))
	}
	return fmt.Sprintf("%g", value)
}

// jsToFixed 复刻 JS Number#toFixed（四舍五入远离零），Go 的 fmt 是银行家舍入。
func jsToFixed(value float64, digits int) string {
	scale := math.Pow10(digits)
	rounded := math.Round(value*scale) / scale
	return fmt.Sprintf("%.*f", digits, rounded)
}
