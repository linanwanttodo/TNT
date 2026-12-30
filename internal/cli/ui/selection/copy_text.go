// 把高亮选区变成读者期望的剪贴板文本。
//
// Ink 会把子树摊平成字符串：行边界是换行，而对齐行的布局间隙（transcript 的
// 左侧留白、消息框的内边距）会表现为行首空格。原样复制会在每行前加一列缩进，
// 因此去掉除首行外所有行的公共缩进：留白属于布局，块自身增加的缩进作为差值保留。
//
// 来源：extensions/cli/src/ui/selection/copyText.ts
package selection

import "strings"

func leadingSpaces(line string) int {
	count := 0
	for count < len(line) && line[count] == ' ' {
		count++
	}
	return count
}

func trimTrailingBlank(line string) string {
	return strings.TrimRight(line, " \t")
}

// NormalizeCopiedText 只去掉布局添加的内容：每行尾部空白、两端空行与公共缩进。
// 首行不参与缩进测量，因为选区常常从行中间开始，那时留白本就不属于读到的内容。
func NormalizeCopiedText(text string) string {
	raw := strings.Split(text, "\n")
	lines := make([]string, len(raw))
	for i, line := range raw {
		lines[i] = trimTrailingBlank(line)
	}

	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return ""
	}

	gutter := -1
	for _, line := range lines[1:] {
		if line == "" {
			continue
		}
		spaces := leadingSpaces(line)
		if gutter == -1 || spaces < gutter {
			gutter = spaces
		}
	}
	if gutter <= 0 {
		return strings.Join(lines, "\n")
	}

	for i, line := range lines {
		strip := leadingSpaces(line)
		if gutter < strip {
			strip = gutter
		}
		lines[i] = line[strip:]
	}
	return strings.Join(lines, "\n")
}

// CountCopiedLines 返回复制文本的行数，用于确认提示（“copied 12 lines”）。
func CountCopiedLines(text string) int {
	if text == "" {
		return 0
	}
	return len(strings.Split(text, "\n"))
}
