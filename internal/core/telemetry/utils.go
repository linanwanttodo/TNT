// 遥测与工具指标用到的小工具：行级变更计数、语言识别、命令类型提取等。
// 这些函数是纯函数，CLI 与 IDE 宿主可以直接复用。
//
// 来源：core/telemetry/utils.ts
package telemetry

import (
	"strings"
)

// CalculateLinesOfCodeDiff 计算文件 diff 增加/删除的行数（等价于 diff 包的 diffLines）。
func CalculateLinesOfCodeDiff(oldContent, newContent string) (added, removed int) {
	oldLines := splitDiffLines(oldContent)
	newLines := splitDiffLines(newContent)
	n, m := len(oldLines), len(newLines)
	if n == 0 {
		return m, 0
	}
	if m == 0 {
		return 0, n
	}
	// Myers O((N+M)D)：最短编辑距离 D 与两侧长度差唯一确定插入/删除行数。
	maxDistance := n + m
	offset := maxDistance
	v := make([]int, 2*maxDistance+2)
	for d := 0; d <= maxDistance; d++ {
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[k-1+offset] < v[k+1+offset]) {
				x = v[k+1+offset]
			} else {
				x = v[k-1+offset] + 1
			}
			y := x - k
			for x < n && y < m && oldLines[x] == newLines[y] {
				x++
				y++
			}
			v[k+offset] = x
			if x >= n && y >= m {
				return (d + m - n) / 2, (d + n - m) / 2
			}
		}
	}
	return m, n
}

// splitDiffLines 按行切分并保留行尾换行符，与 diff 包的 diffLines 输入一致。
func splitDiffLines(content string) []string {
	if content == "" {
		return nil
	}
	var lines []string
	start := 0
	for i := 0; i < len(content); i++ {
		if content[i] == '\n' {
			lines = append(lines, content[start:i+1])
			start = i + 1
		}
	}
	if start < len(content) {
		lines = append(lines, content[start:])
	}
	return lines
}

var languageByExtension = map[string]string{
	".js":         "JavaScript",
	".jsx":        "JavaScript",
	".ts":         "TypeScript",
	".tsx":        "TypeScript",
	".py":         "Python",
	".java":       "Java",
	".cpp":        "C++",
	".c":          "C",
	".cs":         "C#",
	".php":        "PHP",
	".rb":         "Ruby",
	".go":         "Go",
	".rs":         "Rust",
	".swift":      "Swift",
	".kt":         "Kotlin",
	".scala":      "Scala",
	".clj":        "Clojure",
	".hs":         "Haskell",
	".ml":         "OCaml",
	".elm":        "Elm",
	".dart":       "Dart",
	".lua":        "Lua",
	".r":          "R",
	".m":          "Objective-C",
	".mm":         "Objective-C++",
	".sh":         "Shell",
	".bash":       "Bash",
	".zsh":        "Zsh",
	".fish":       "Fish",
	".ps1":        "PowerShell",
	".html":       "HTML",
	".css":        "CSS",
	".scss":       "SCSS",
	".sass":       "Sass",
	".less":       "Less",
	".vue":        "Vue",
	".svelte":     "Svelte",
	".md":         "Markdown",
	".json":       "JSON",
	".xml":        "XML",
	".yaml":       "YAML",
	".yml":        "YAML",
	".toml":       "TOML",
	".ini":        "INI",
	".cfg":        "Config",
	".conf":       "Config",
	".sql":        "SQL",
	".dockerfile": "Dockerfile",
}

// jsExtname 复现 Node path.extname 的边界：`.gitignore` 没有扩展名，`file.` 的扩展名是 "."。
func jsExtname(filePath string) string {
	base := filePath
	if idx := strings.LastIndexAny(filePath, `/\`); idx >= 0 {
		base = filePath[idx+1:]
	}
	if base == "" {
		return ""
	}
	startDot := -1
	preDotState := 0
	for i := len(base) - 1; i >= 0; i-- {
		if base[i] == '.' {
			if startDot == -1 {
				startDot = i
			} else if preDotState != 1 {
				preDotState = 1
			}
		} else if startDot != -1 {
			preDotState = -1
		}
	}
	if startDot == -1 || preDotState == 0 ||
		(preDotState == 1 && startDot == len(base)-1 && startDot == 1) {
		return ""
	}
	return base[startDot:]
}

// GetLanguageFromFilePath 从文件路径扩展名识别编程语言。
func GetLanguageFromFilePath(filePath string) string {
	ext := strings.ToLower(jsExtname(filePath))
	if language, ok := languageByExtension[ext]; ok {
		return language
	}
	return "unknown"
}

// ExtractCommandType 提取 shell 命令的第一个词（命令类型）。
func ExtractCommandType(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "unknown"
	}
	return fields[0]
}

// IsGitCommitCommand 判断命令是否是 git commit。
func IsGitCommitCommand(command string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(command))
	return strings.HasPrefix(trimmed, "git commit") || strings.HasPrefix(trimmed, "git-commit")
}

// IsPullRequestCommand 判断命令是否是创建拉取请求的命令。
func IsPullRequestCommand(command string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(command))
	return strings.Contains(trimmed, "gh pr create") ||
		(strings.Contains(trimmed, "git push") && strings.Contains(trimmed, "pull-request")) ||
		strings.Contains(trimmed, "hub pull-request") ||
		strings.Contains(trimmed, "gitlab mr create")
}

// GetFileTypeFromPath 返回用于指标的文件类型（扩展名去掉点）。
func GetFileTypeFromPath(filePath string) string {
	ext := strings.ToLower(jsExtname(filePath))
	if strings.HasPrefix(ext, ".") {
		return ext[1:]
	}
	return "unknown"
}
