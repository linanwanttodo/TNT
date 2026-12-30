// 剪贴板与拖放路径解析：`@` 引用转义与拖放文本拆分。
//
// 来源：extensions/cli/src/ui/utils/clipboardUtils.ts（移植自 gemini-cli）
package utils

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

var pathPrefixPattern = regexp.MustCompile(`^([/~.]|[a-zA-Z]:|\\\\)`)

// IMAGE_EXTENSIONS 是识别为图片的扩展名。
var IMAGE_EXTENSIONS = []string{
	".png",
	".jpg",
	".jpeg",
	".webp",
	".heic",
	".heif",
}

// EscapePath 转义可在输入框 `@` 后引用的路径；含空白时按平台加引号。
func EscapePath(p string) string {
	if runtime.GOOS == "windows" {
		if strings.Contains(p, " ") {
			return `"` + p + `"`
		}
		return p
	}
	if strings.ContainsAny(p, " \t\n\r'\"\\") {
		return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	}
	return p
}

// SplitDragAndDropPaths 按 shell 的引号与转义规则拆分拖放文本。
func SplitDragAndDropPaths(text string) []string {
	current := strings.Builder{}
	mode := "NORMAL"
	isWindows := runtime.GOOS == "windows"
	var paths []string

	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		char := runes[i]
		switch mode {
		case "NORMAL":
			switch {
			case char == ' ':
				if current.Len() > 0 {
					paths = append(paths, current.String())
					current.Reset()
				}
			case char == '"':
				mode = "DOUBLE"
			case char == '\'':
				mode = "SINGLE"
			case char == '\\' && !isWindows:
				if i+1 < len(runes) {
					current.WriteRune(runes[i+1])
					i++
				}
			default:
				current.WriteRune(char)
			}
		case "DOUBLE":
			if char == '"' {
				mode = "NORMAL"
			} else {
				current.WriteRune(char)
			}
		case "SINGLE":
			if char == '\'' {
				mode = "NORMAL"
			} else {
				current.WriteRune(char)
			}
		}
	}
	if current.Len() > 0 {
		paths = append(paths, current.String())
	}
	return paths
}

func isValidFilePath(p string) bool {
	if !pathPrefixPattern.MatchString(p) {
		return false
	}
	info, err := os.Stat(p)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}

// ParsePastedPaths 处理粘贴文本中的文件路径：为有效路径加 `@` 前缀并转义。
// 只要有一段不是有效路径就返回空。
func ParsePastedPaths(text string) (string, bool) {
	if isValidFilePath(text) {
		return "@" + EscapePath(text) + " ", true
	}

	segments := SplitDragAndDropPaths(text)
	validPaths := make([]string, 0, len(segments))
	for _, segment := range segments {
		if !isValidFilePath(segment) {
			return "", false
		}
		validPaths = append(validPaths, "@"+EscapePath(segment))
	}
	if len(validPaths) == 0 {
		return "", false
	}
	return strings.Join(validPaths, " ") + " ", true
}

// filepathSeparator 保留以匹配 TS 的 path 语义（仅用于调试）。
var _ = filepath.Separator
