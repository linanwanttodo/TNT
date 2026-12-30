// 输入框上下边框：顶部边框把模式标签嵌在首格之后，底部边框是一条普通横线。
//
// 来源：extensions/cli/src/ui/utils/borderLine.ts
package utils

import "strings"

// ComposerBorder 是顶部边框的拆分结果。
type ComposerBorder struct {
	Prefix string
	Label  string
	Suffix string
	Width  int
}

// ComposeTopBorder 生成带标签的顶部横向边框。
// 标签过长时扩展总宽度而不是丢弃标签（最小 2 列）。
func ComposeTopBorder(width int, label string) ComposerBorder {
	labelLen := len([]rune(label))
	total := width
	if labelLen+1 > total {
		total = labelLen + 1
	}
	if total < 2 {
		total = 2
	}
	prefix := "─"

	if labelLen+1 >= total {
		keep := total - 1
		if keep < 0 {
			keep = 0
		}
		runes := []rune(label)
		if keep > len(runes) {
			keep = len(runes)
		}
		return ComposerBorder{
			Prefix: prefix,
			Label:  string(runes[:keep]),
			Suffix: "",
			Width:  total,
		}
	}

	return ComposerBorder{
		Prefix: prefix,
		Label:  label,
		Suffix: strings.Repeat("─", total-1-labelLen),
		Width:  total,
	}
}

// ComposeRule 生成输入框下方的普通横向边框线。
func ComposeRule(width int) string {
	if width < 1 {
		width = 1
	}
	return strings.Repeat("─", width)
}
