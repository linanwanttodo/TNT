// 识别未声明为 diff 的文本里的 unified diff，并给出每行应着的样式。
// 判定故意收窄：前 40 行里出现 hunk/git 头，或出现一对 ---/+++ 文件头，
// 避免把 shell 输出里的 `-rf` 之类当成补丁。
//
// 来源：extensions/cli/src/export/diff.ts
package export

import (
	"regexp"
	"strings"
)

var (
	hunkPattern      = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+\d+(?:,\d+)? @@`)
	gitHeaderPattern = regexp.MustCompile(`^diff --git `)
	indexLinePattern = regexp.MustCompile(`^index [0-9a-f]{7,}\.\.[0-9a-f]{7,}`)
)

// LooksLikeDiff 判断文本是否具有 unified diff 的形状。
func LooksLikeDiff(text string) bool {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) > 40 {
		lines = lines[:40]
	}
	markers := 0
	for _, line := range lines {
		if hunkPattern.MatchString(line) || gitHeaderPattern.MatchString(line) || indexLinePattern.MatchString(line) {
			return true
		}
		if strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "--- ") {
			markers++
		}
	}
	return markers >= 2
}

// DiffLineClass 返回单行 diff 的样式类，上下文行返回空串。
// +++/--- 是文件头而不是新增/删除行，所以与普通内容分开。
func DiffLineClass(line string) string {
	if strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "--- ") {
		return "diff-meta"
	}
	if strings.HasPrefix(line, "@@") {
		return "diff-hunk"
	}
	if strings.HasPrefix(line, "diff ") || strings.HasPrefix(line, "index ") {
		return "diff-meta"
	}
	if strings.HasPrefix(line, "+") {
		return "diff-add"
	}
	if strings.HasPrefix(line, "-") {
		return "diff-del"
	}
	return ""
}
