// 回合级的“读过的文件已变化”提醒：写工具会拒绝改动磁盘上已变化的文件，
// 提前说出变化的路径和有界行级 diff，让模型先重新读一遍。
//
// 来源：extensions/cli/src/agent/changedFiles.ts
package agent

import (
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// 一条提示最多点名的路径数：重点是警告而不是清单，长路径列表每轮都在花 token。
const maxNamedPaths = 8

const (
	maxDiffLines    = 30
	maxLinesPerFile = 12
	maxCurrentBytes = 64 * 1024
)

func currentText(filePath string) (string, bool) {
	stat, err := os.Stat(filePath)
	if err != nil {
		return "", false
	}
	if stat.Size() > maxCurrentBytes {
		return "", false
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", false
	}
	content := string(data)
	if strings.ContainsRune(content, '\x00') {
		return "", false
	}
	return content, true
}

// diffLines 返回一个有界的行级 diff：匹配公共前后缀后的中间部分就是变化，
// 超过预算就截断，因为重点在展示移动了什么而不是替代重新读取。
func diffLines(previous, current *string, budget int) []string {
	if previous == nil || current == nil {
		return nil
	}
	before := strings.Split(*previous, "\n")
	after := strings.Split(*current, "\n")
	prefix := 0
	for prefix < len(before) && prefix < len(after) && before[prefix] == after[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(before)-prefix && suffix < len(after)-prefix &&
		before[len(before)-1-suffix] == after[len(after)-1-suffix] {
		suffix++
	}
	removed := before[prefix : len(before)-suffix]
	added := after[prefix : len(after)-suffix]
	half := budget / 2
	if half < 1 {
		half = 1
	}
	shown := make([]string, 0, 2*half+1)
	for _, line := range removed[:minInt(half, len(removed))] {
		shown = append(shown, "- "+line)
	}
	for _, line := range added[:minInt(half, len(added))] {
		shown = append(shown, "+ "+line)
	}
	if len(removed)+len(added) > len(shown) {
		shown = append(shown, "  …")
	}
	return shown
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// DescribeChangedFiles 生成“读过的文件已变化”提醒；没有变化时返回空串与 false。
// 每次变化只说一次，模型重新读取后重置。
func DescribeChangedFiles() (string, bool) {
	changed := tools.ChangedFilesSinceSeen()
	if len(changed) == 0 {
		return "", false
	}

	named := changed[:minInt(maxNamedPaths, len(changed))]
	rest := len(changed) - len(named)
	paths := make([]string, len(named))
	for index, file := range named {
		if file.Deleted {
			paths[index] = file.Path + " (deleted)"
		} else {
			paths[index] = file.Path
		}
	}

	diff := []string{}
	for _, file := range named {
		if file.Deleted || len(diff) >= maxDiffLines {
			continue
		}
		current, ok := currentText(file.Path)
		var currentPtr *string
		if ok {
			currentPtr = &current
		}
		budget := maxLinesPerFile
		if remaining := maxDiffLines - len(diff); remaining < budget {
			budget = remaining
		}
		lines := diffLines(file.Previous, currentPtr, budget)
		if len(lines) == 0 {
			continue
		}
		diff = append(diff, file.Path+":")
		diff = append(diff, lines...)
	}

	lines := []string{
		"<system-reminder>",
		"Files you read earlier changed on disk since you read them: " + strings.Join(paths, ", ") +
			func() string {
				if rest > 0 {
					return " (and " + itoa(rest) + " more)"
				}
				return ""
			}() + ".",
	}
	if len(diff) > 0 {
		lines = append(lines, "")
		lines = append(lines, diff...)
	}
	lines = append(lines,
		"Read a file again before editing it: the write tools refuse a change to a file that moved since it was read.",
		"</system-reminder>",
	)
	return strings.Join(lines, "\n"), true
}

func itoa(value int) string {
	// 只用于很小的计数，避免在热点路径引入额外的格式化开销。
	if value == 0 {
		return "0"
	}
	digits := [20]byte{}
	position := len(digits)
	for value > 0 {
		position--
		digits[position] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[position:])
}
