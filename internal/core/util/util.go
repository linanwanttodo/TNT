// 通用字符串/数组小工具（对应 core/util/index.ts 桶文件）。
//
// 来源：core/util/index.ts
package util

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// TODO 对应 TS 的 `export type TODO = any`。
type TODO = any

// RemoveQuotesAndEscapes 去掉首尾引号（含智能引号、反引号）并还原常见转义。
func RemoveQuotesAndEscapes(input string) string {
	output := strings.TrimSpace(input)

	output = strings.ReplaceAll(output, "“", `"`)
	output = strings.ReplaceAll(output, "”", `"`)
	output = strings.ReplaceAll(output, "‘", "'")
	output = strings.ReplaceAll(output, "’", "'")

	output = strings.ReplaceAll(output, `\"`, `"`)
	output = strings.ReplaceAll(output, `\'`, "'")
	output = strings.ReplaceAll(output, `\n`, "\n")
	output = strings.ReplaceAll(output, `\t`, "\t")
	output = strings.ReplaceAll(output, `\\`, `\`)

	for len(output) >= 2 &&
		((strings.HasPrefix(output, `"`) && strings.HasSuffix(output, `"`)) ||
			(strings.HasPrefix(output, "'") && strings.HasSuffix(output, "'"))) {
		output = output[1 : len(output)-1]
	}
	for len(output) >= 2 && strings.HasPrefix(output, "`") && strings.HasSuffix(output, "`") {
		output = output[1 : len(output)-1]
	}
	return output
}

// DedentAndGetCommonWhitespace 去掉所有行共同的缩进前缀，返回 (去缩进文本, 前缀)。
func DedentAndGetCommonWhitespace(s string) (string, string) {
	lines := strings.Split(s, "\n")
	if len(lines) == 0 || (strings.TrimSpace(lines[0]) == "" && len(lines) == 1) {
		return "", ""
	}

	// 第一行的公共空白前缀；全空白行（或空串）时没有前缀（对应 TS 的 undefined）。
	lcp := ""
	hasLcp := false
	if trimmed := strings.TrimSpace(lines[0]); trimmed != "" {
		if idx := strings.Index(lines[0], trimmed); idx >= 0 {
			lcp = lines[0][:idx]
			hasLcp = true
		}
	}

	for i := 1; i < len(lines); i++ {
		// 空行不参与公共前缀计算。
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		if !hasLcp {
			if trimmed := strings.TrimSpace(lines[i]); trimmed != "" {
				if idx := strings.Index(lines[i], trimmed); idx >= 0 {
					lcp = lines[i][:idx]
					hasLcp = true
				}
			}
		}
		for j := 0; j < len(lcp); j++ {
			if j >= len(lines[i]) || lcp[j] != lines[i][j] {
				lcp = lcp[:j]
				if lcp == "" {
					return s, ""
				}
				break
			}
		}
	}

	if !hasLcp {
		return s, ""
	}

	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = strings.Replace(line, lcp, "", 1)
	}
	return strings.Join(out, "\n"), lcp
}

var extToLangMap = map[string]string{
	"py":    "python",
	"js":    "javascript",
	"jsx":   "jsx",
	"tsx":   "tsx",
	"ts":    "typescript",
	"java":  "java",
	"class": "java",
	"go":    "go",
	"rb":    "ruby",
	"rs":    "rust",
	"c":     "c",
	"cpp":   "cpp",
	"cs":    "csharp",
	"php":   "php",
	"scala": "scala",
	"swift": "swift",
	"kt":    "kotlin",
	"md":    "markdown",
	"json":  "json",
	"html":  "html",
	"css":   "css",
	"sh":    "shell",
	"yaml":  "yaml",
	"toml":  "toml",
	"tex":   "latex",
	"sql":   "sql",
	"ps1":   "powershell",
}

var extensionPattern = regexp.MustCompile(`^(\S+)\s*(\(.*\))?$`)

// GetMarkdownLanguageTagForFile 根据文件扩展名返回 Markdown 代码块语言标签。
func GetMarkdownLanguageTagForFile(filepath string) string {
	parts := strings.Split(filepath, ".")
	ext := sanitizeExtension(parts[len(parts)-1])
	if ext == "" {
		return ""
	}
	if lang, ok := extToLangMap[ext]; ok {
		return lang
	}
	return ext
}

// sanitizeExtension 去掉扩展名里附带的版本范围，如 "java (11-23)"。
func sanitizeExtension(ext string) string {
	if ext == "" {
		return ""
	}
	if match := extensionPattern.FindStringSubmatch(ext); match != nil {
		return match[1]
	}
	return ext
}

// CopyOf 通过 JSON 往返做深拷贝（与 TS 的 JSON.parse(JSON.stringify(obj)) 一致）。
func CopyOf[T any](obj T) T {
	encoded, err := json.Marshal(obj)
	if err != nil {
		panic(err)
	}
	var copied T
	if err := json.Unmarshal(encoded, &copied); err != nil {
		panic(err)
	}
	return copied
}

// DeduplicateArray 按提供的相等函数保序去重。
func DeduplicateArray[T any](array []T, equal func(a, b T) bool) []T {
	result := make([]T, 0, len(array))
	for _, item := range array {
		duplicate := false
		for _, existing := range result {
			if equal(existing, item) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			result = append(result, item)
		}
	}
	return result
}

// Dedent 去掉多行字符串的共同缩进、首尾空行。
func Dedent(raw string) string {
	return DedentSegments([]string{raw})
}

// DedentSegments 对应 TS 的 dedent 模板标签：segments/values 交替拼接，
// 多行插值会按占位符所在缩进补齐后续行，然后统一去掉最小缩进。
func DedentSegments(segments []string, values ...any) string {
	var raw strings.Builder
	for i, segment := range segments {
		raw.WriteString(segment)
		if i < len(values) {
			value := fmt.Sprint(values[i])
			if strings.Contains(value, "\n") {
				lines := strings.Split(segment, "\n")
				indent := trailingWhitespace(lines[len(lines)-1])
				valueLines := strings.Split(value, "\n")
				for index := 1; index < len(valueLines); index++ {
					valueLines[index] = indent + valueLines[index]
				}
				value = strings.Join(valueLines, "\n")
			}
			raw.WriteString(value)
		}
	}

	result := strings.TrimPrefix(raw.String(), "\n")
	result = trailingWhitespaceSuffix(result)
	lines := strings.Split(result, "\n")

	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}

	minIndent := -1
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if minIndent == -1 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent > 0 {
		for i, line := range lines {
			runes := []rune(line)
			if minIndent >= len(runes) {
				lines[i] = ""
			} else {
				lines[i] = string(runes[minIndent:])
			}
		}
	}
	return strings.Join(lines, "\n")
}

// trailingWhitespace 返回字符串末尾的空格/制表符。
func trailingWhitespace(line string) string {
	end := len(line)
	start := end
	for start > 0 && (line[start-1] == ' ' || line[start-1] == '\t') {
		start--
	}
	return line[start:end]
}

// trailingWhitespaceSuffix 去掉尾部空白（对应 TS 的 replace(/\n\s*$/, "")）。
func trailingWhitespaceSuffix(text string) string {
	return strings.TrimRight(text, " \t\r\n")
}

var (
	codeBlockPattern  = regexp.MustCompile("(?s)```.*?```")
	thinkBlockPattern = regexp.MustCompile(`(?s)<think>.*?</think>`)
)

// RemoveCodeBlocksAndTrim 去掉代码块与 <think> 块并 trim。
func RemoveCodeBlocksAndTrim(text string) string {
	processed := codeBlockPattern.ReplaceAllString(text, "")
	processed = thinkBlockPattern.ReplaceAllString(processed, "")
	return strings.TrimSpace(processed)
}

// SplitCamelCaseAndNonAlphaNumeric 按 camelCase 边界和非字母数字切分并转小写。
func SplitCamelCaseAndNonAlphaNumeric(value string) []string {
	var tokens []string
	var current []rune
	var previous rune
	flush := func() {
		if len(current) > 0 {
			tokens = append(tokens, strings.ToLower(string(current)))
			current = current[:0]
		}
	}
	for _, r := range value {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isAlphaNum {
			flush()
			previous = 0
			continue
		}
		if r >= 'A' && r <= 'Z' && ((previous >= 'a' && previous <= 'z') || (previous >= '0' && previous <= '9')) {
			flush()
		}
		current = append(current, r)
		previous = r
	}
	flush()
	if tokens == nil {
		return []string{}
	}
	return tokens
}

// 确保 path 包被使用时的兼容占位（保留 JS 语义里扩展名提取与 path 无关）。
var _ = path.Ext
