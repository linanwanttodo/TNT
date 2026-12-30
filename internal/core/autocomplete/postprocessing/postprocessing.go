// 补全结果后处理：过滤空/重复补全，并清理各模型的已知产物（多余空格、思考标记、代码围栏等）。
// 来源：core/autocomplete/postprocessing/index.ts
package postprocessing

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils/streamtransforms"
)

var (
	backtickOnlyRe  = regexp.MustCompile("^`+$")
	thinkBlockRe    = regexp.MustCompile(`(?s)<think>.*?</think>`)
	whitespaceSplit = regexp.MustCompile(`\s+`)
)

func rewritesLineAbove(completion string, prefix string) bool {
	prefixLines := strings.Split(prefix, "\n")
	lineAbove := ""
	for i := len(prefixLines) - 1; i >= 0; i-- {
		if strings.TrimSpace(prefixLines[i]) != "" {
			lineAbove = prefixLines[i]
			break
		}
	}
	if lineAbove == "" {
		return false
	}

	firstLineOfCompletion := ""
	for _, line := range strings.Split(completion, "\n") {
		if strings.TrimSpace(line) != "" {
			firstLineOfCompletion = line
			break
		}
	}
	if firstLineOfCompletion == "" {
		return false
	}
	return streamtransforms.LineIsRepeated(lineAbove, firstLineOfCompletion)
}

const maxRepetitionFreqToCheck = 3

func isExtremeRepetition(completion string) bool {
	lines := strings.Split(completion, "\n")
	if len(lines) < 6 {
		return false
	}
	firstLen := utf8.RuneCountInString(lines[0])
	for freq := 1; freq < maxRepetitionFreqToCheck; freq++ {
		lcs := util.LongestCommonSubsequence(lines[0], lines[freq])
		lcsLen := utf8.RuneCountInString(lcs)
		if lcsLen > 5 || float64(lcsLen) > float64(firstLen)*0.5 {
			matchCount := 0
			for i := 0; i < len(lines); i += freq {
				if strings.Contains(lines[i], lcs) {
					matchCount++
				}
			}
			if matchCount*freq > 8 || float64(matchCount*freq)/float64(len(lines)) > 0.8 {
				return true
			}
		}
	}
	return false
}

func isOnlyWhitespace(completion string) bool {
	return completion != "" && strings.TrimSpace(completion) == ""
}

func isBlank(completion string) bool {
	return strings.TrimSpace(completion) == ""
}

// removeBackticks 去掉 markdown 代码块围栏：首行以 ``` 开头（可带语言名）则去掉，
// 末行只含反引号则去掉。
func removeBackticks(completion string) string {
	lines := strings.Split(completion, "\n")
	if len(lines) == 0 {
		return completion
	}

	startIdx := 0
	endIdx := len(lines)

	firstLineTrimmed := strings.TrimSpace(lines[0])
	if strings.HasPrefix(firstLineTrimmed, "```") {
		startIdx = 1
	}

	if len(lines) > startIdx {
		lastLineTrimmed := strings.TrimSpace(lines[len(lines)-1])
		if len(lastLineTrimmed) > 0 && backtickOnlyRe.MatchString(lastLineTrimmed) {
			endIdx = len(lines) - 1
		}
	}

	if startIdx > 0 || endIdx < len(lines) {
		return strings.Join(lines[startIdx:endIdx], "\n")
	}
	return completion
}

// PostprocessCompletionParams 是 PostprocessCompletion 的入参；
// Model 对应 TS 里 llm.model。
type PostprocessCompletionParams struct {
	Completion string
	Model      string
	Prefix     string
	Suffix     string
}

// PostprocessCompletion 返回处理后的补全；ok=false 表示应丢弃（对应 TS 返回 undefined）。
func PostprocessCompletion(params PostprocessCompletionParams) (string, bool) {
	completion := params.Completion
	model := params.Model
	prefix := params.Prefix
	suffix := params.Suffix

	if isBlank(completion) {
		return "", false
	}
	if isOnlyWhitespace(completion) {
		return "", false
	}
	if rewritesLineAbove(completion, prefix) {
		return "", false
	}
	if isExtremeRepetition(completion) {
		return "", false
	}

	if strings.Contains(model, "codestral") {
		// Codestral 有时以多余空格开头
		if len(completion) > 0 && completion[0] == ' ' && (len(completion) < 2 || completion[1] != ' ') {
			if strings.HasSuffix(prefix, " ") && strings.HasPrefix(suffix, "\n") {
				completion = completion[1:]
			}
		}
		// 没有 suffix 时 Codestral 往往以换行开头，避免双换行
		if len(suffix) == 0 && strings.HasSuffix(prefix, "\n\n") && strings.HasPrefix(completion, "\n") {
			completion = completion[1:]
		}
	}

	if strings.Contains(model, "qwen3") {
		// Qwen3 会先输出思考标记，不想要这些内容
		if loc := thinkBlockRe.FindStringIndex(completion); loc != nil {
			completion = completion[:loc[0]] + completion[loc[1]:]
		}
		completion = strings.Replace(completion, "</think>", "", 1)
		completion = strings.Trim(completion, "\n")
	}

	if strings.Contains(model, "granite") {
		// Granite 往往会重复补全输出开头的那一行
		prefixLines := strings.Split(prefix, "\n")
		prefixEnd := prefixLines[len(prefixLines)-1]
		if prefixEnd != "" {
			if strings.HasPrefix(completion, prefixEnd) {
				completion = completion[len(prefixEnd):]
			} else {
				trimmedPrefix := strings.TrimSpace(prefixEnd)
				parts := whitespaceSplit.Split(trimmedPrefix, -1)
				lastWord := parts[len(parts)-1]
				if lastWord != "" && strings.HasPrefix(completion, lastWord) {
					completion = completion[len(lastWord):]
				} else if strings.HasPrefix(completion, trimmedPrefix) {
					completion = completion[len(trimmedPrefix):]
				}
			}
		}
	}

	// 光标在行尾且补全以多个空格/Tab 开头时，应另起一行
	if strings.Contains(model, "mercury") &&
		(strings.HasPrefix(completion, "  ") || strings.HasPrefix(completion, "\t")) &&
		!strings.HasSuffix(prefix, "\n") &&
		(strings.HasPrefix(suffix, "\n") || strings.TrimSpace(suffix) == "") {
		completion = "\n" + completion
	}

	if (strings.Contains(model, "gemini") || strings.Contains(model, "gemma")) &&
		strings.HasSuffix(completion, "<|file_separator|>") {
		// "<|file_separator|>" 共 18 个字符
		completion = completion[:len(completion)-18]
	}

	// 前缀以空格结尾且补全也以空格开头时，去掉补全开头的空格
	if strings.HasSuffix(prefix, " ") && strings.HasPrefix(completion, " ") {
		completion = completion[1:]
	}

	completion = removeBackticks(completion)
	return completion, true
}
