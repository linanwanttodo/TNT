// 拉取请求 diff 的行号索引：GitHub 只允许行内评论挂在 hunk 覆盖的行上，
// 评审报的是文件里的行号，这里把新侧（RIGHT）优先、旧侧（LEFT）兜底地映射回去。
//
// 来源：extensions/cli/src/commands/review/prDiffMap.ts
package review

import (
	"regexp"
	"strings"
)

// DiffLineIndex 是每个文件在 diff 中出现过的旧侧/新侧行号集合。
type DiffLineIndex struct {
	Files map[string]*DiffFileLines
}

// DiffFileLines 是一个文件的左右两侧行号集合。
type DiffFileLines struct {
	Left  map[int]struct{}
	Right map[int]struct{}
}

// InlineLocation 是行内评论可挂的位置。
type InlineLocation struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Side string `json:"side"`
}

var hunkPattern = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

func atoiDigits(text string) int {
	value := 0
	for _, digit := range text {
		value = value*10 + int(digit-'0')
	}
	return value
}

// IndexDiffLines 建立 diff 中每个文件的可评论行号索引。
func IndexDiffLines(diff string) *DiffLineIndex {
	files := map[string]*DiffFileLines{}
	var current *DiffFileLines
	left := 0
	right := 0
	inHunk := false

	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			current = nil
			inHunk = false
			continue
		}
		if !inHunk && strings.HasPrefix(line, "+++ ") {
			path := strings.TrimSpace(line[len("+++ "):])
			current = nil
			if path != "/dev/null" {
				plain := path
				if strings.HasPrefix(path, "b/") {
					plain = path[2:]
				}
				current = &DiffFileLines{Left: map[int]struct{}{}, Right: map[int]struct{}{}}
				files[plain] = current
			}
			continue
		}
		if strings.HasPrefix(line, "@@ ") {
			match := hunkPattern.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			left = atoiDigits(match[1])
			right = atoiDigits(match[3])
			inHunk = true
			continue
		}
		if !inHunk || current == nil {
			continue
		}

		switch {
		case strings.HasPrefix(line, "+"):
			current.Right[right] = struct{}{}
			right++
		case strings.HasPrefix(line, "-"):
			current.Left[left] = struct{}{}
			left++
		case strings.HasPrefix(line, " "):
			current.Right[right] = struct{}{}
			current.Left[left] = struct{}{}
			left++
			right++
		}
	}

	return &DiffLineIndex{Files: files}
}

func plainPath(path string) string {
	if strings.HasPrefix(path, "./") {
		return path[2:]
	}
	return path
}

// LocateFinding 把 finding 映射到 diff 的可评论位置；不在 hunk 内返回 nil。
func LocateFinding(index *DiffLineIndex, finding Finding) *InlineLocation {
	if finding.Line == nil || *finding.Line == 0 {
		return nil
	}
	path := plainPath(finding.File)
	lines := index.Files[path]
	if lines == nil {
		return nil
	}
	if _, ok := lines.Right[*finding.Line]; ok {
		return &InlineLocation{Path: path, Line: *finding.Line, Side: "RIGHT"}
	}
	if _, ok := lines.Left[*finding.Line]; ok {
		return &InlineLocation{Path: path, Line: *finding.Line, Side: "LEFT"}
	}
	return nil
}
