// 用量数字的紧凑格式化：token 数量（1.5k、150.8m）与美元花费（$0.31、$0.0042）。
// 供用量报告与设置卡片复用，保证各界面显示一致。
//
// 来源：core/usage/usageFormat.ts
package usage

import (
	"math"
	"strconv"
)

// FormatUsageTokens 把 token 数格式化为紧凑字符串：1.5k、150.8m、1.2b。
func FormatUsageTokens(count float64) string {
	if math.IsNaN(count) || math.IsInf(count, 0) || count <= 0 {
		return "0"
	}
	if count < 1000 {
		return strconv.FormatFloat(math.Round(count), 'f', -1, 64)
	}
	units := []struct {
		value  float64
		suffix string
	}{
		{1_000_000_000, "b"},
		{1_000_000, "m"},
		{1_000, "k"},
	}
	for _, unit := range units {
		if count >= unit.value {
			scaled := count / unit.value
			var rounded float64
			if scaled >= 10000 {
				rounded = math.Round(scaled)
			} else {
				rounded = math.Round(scaled*10) / 10
			}
			return strconv.FormatFloat(rounded, 'f', -1, 64) + unit.suffix
		}
	}
	return strconv.FormatFloat(math.Round(count), 'f', -1, 64)
}

// FormatUsageCost 格式化花费：达到 1 美分时保留两位，低于则保留四位。
func FormatUsageCost(cost float64) string {
	if math.IsNaN(cost) || math.IsInf(cost, 0) || cost <= 0 {
		return "$0.00"
	}
	if cost >= 0.01 {
		return "$" + strconv.FormatFloat(cost, 'f', 2, 64)
	}
	return "$" + strconv.FormatFloat(cost, 'f', 4, 64)
}
