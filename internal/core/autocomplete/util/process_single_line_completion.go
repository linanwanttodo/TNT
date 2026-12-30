// 文件用途：把模型返回的单行补全文本按词级差异裁成单行插入结果（决定是否需要替换光标后的已有文本）。
// 来源：core/autocomplete/util/processSingleLineCompletion.ts
package util

import (
	"unicode"
	"unicode/utf8"
)

// SingleLineCompletionRange 是替换范围（相对当前行）。
type SingleLineCompletionRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// SingleLineCompletionResult 是单行补全的处理结果；Range 为空表示纯插入。
type SingleLineCompletionResult struct {
	CompletionText string                     `json:"completionText"`
	Range          *SingleLineCompletionRange `json:"range,omitempty"`
}

// wordDiffPart 对应 jsdiff 的一个变更片段。
type wordDiffPart struct {
	added   bool
	removed bool
	value   string
}

// diffPartType 返回片段类型："+" 新增、"-" 删除、"+" 以外且非删除为 "="。
func (p wordDiffPart) diffPartType() string {
	if !p.added && !p.removed {
		return "="
	}
	if p.added {
		return "+"
	}
	return "-"
}

// isWordRune 判断字符是否属于 JS 正则里的 \w（字母、数字、下划线）或 $。
func isWordRune(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// tokenizeWords 按 jsdiff diffWords 的粒度切词：连续单词字符为一词、连续空白为一词，
// 其余标点逐字符成词（`);` 拆成两个 token，末尾对齐才能区分“重复行尾”与“行尾后追加”）。
func tokenizeWords(value string) []string {
	tokens := make([]string, 0, len(value)/2+1)
	for i := 0; i < len(value); {
		r, size := utf8.DecodeRuneInString(value[i:])
		switch {
		case unicode.IsSpace(r):
			j := i + size
			for j < len(value) {
				next, nextSize := utf8.DecodeRuneInString(value[j:])
				if !unicode.IsSpace(next) {
					break
				}
				j += nextSize
			}
			tokens = append(tokens, value[i:j])
			i = j
		case isWordRune(r):
			j := i + size
			for j < len(value) {
				next, nextSize := utf8.DecodeRuneInString(value[j:])
				if !isWordRune(next) {
					break
				}
				j += nextSize
			}
			tokens = append(tokens, value[i:j])
			i = j
		default:
			tokens = append(tokens, value[i:i+size])
			i += size
		}
	}
	return tokens
}

// diffTokenOps 在去掉公共前后缀的中段上做 LCS 对齐，差异段内先删除后新增（与 jsdiff 顺序一致）。
func diffTokenOps(oldTokens, newTokens []string) []wordDiffPart {
	prefix := 0
	for prefix < len(oldTokens) && prefix < len(newTokens) && oldTokens[prefix] == newTokens[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(oldTokens)-prefix && suffix < len(newTokens)-prefix &&
		oldTokens[len(oldTokens)-1-suffix] == newTokens[len(newTokens)-1-suffix] {
		suffix++
	}

	oldMid := oldTokens[prefix : len(oldTokens)-suffix]
	newMid := newTokens[prefix : len(newTokens)-suffix]
	n, m := len(oldMid), len(newMid)

	// lcs[i][j] 是 oldMid[i:] 与 newMid[j:] 的 LCS 长度。
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldMid[i] == newMid[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}

	parts := make([]wordDiffPart, 0, len(oldTokens)+len(newTokens))
	appendPart := func(added, removed bool, value string) {
		if count := len(parts); count > 0 {
			last := &parts[count-1]
			if last.added == added && last.removed == removed {
				last.value += value
				return
			}
		}
		parts = append(parts, wordDiffPart{added: added, removed: removed, value: value})
	}

	for i := 0; i < prefix; i++ {
		appendPart(false, false, oldTokens[i])
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case oldMid[i] == newMid[j]:
			appendPart(false, false, oldMid[i])
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			appendPart(false, true, oldMid[i])
			i++
		default:
			appendPart(true, false, newMid[j])
			j++
		}
	}
	for ; i < n; i++ {
		appendPart(false, true, oldMid[i])
	}
	for ; j < m; j++ {
		appendPart(true, false, newMid[j])
	}
	for k := len(oldTokens) - suffix; k < len(oldTokens); k++ {
		appendPart(false, false, oldTokens[k])
	}
	return parts
}

// diffWords 对应 jsdiff 的 Diff.diffWords(currentText, lastLineOfCompletionText)。
func diffWords(oldStr, newStr string) []wordDiffPart {
	return diffTokenOps(tokenizeWords(oldStr), tokenizeWords(newStr))
}

// diffPatternMatches 判断差异片段类型序列是否与 pattern 完全一致。
func diffPatternMatches(diffs []wordDiffPart, pattern []string) bool {
	if len(diffs) != len(pattern) {
		return false
	}
	for i, d := range diffs {
		if d.diffPartType() != pattern[i] {
			return false
		}
	}
	return true
}

// ProcessSingleLineCompletion 处理模型给出的单行补全：识别纯插入、重复行尾（需要覆盖）与行中插入。
func ProcessSingleLineCompletion(
	lastLineOfCompletionText string,
	currentText string,
	cursorPosition int,
) SingleLineCompletionResult {
	diffs := diffWords(currentText, lastLineOfCompletionText)

	if diffPatternMatches(diffs, []string{"+"}) {
		// 光标已经在行尾，只做插入。
		return SingleLineCompletionResult{CompletionText: lastLineOfCompletionText}
	}

	if diffPatternMatches(diffs, []string{"+", "="}) ||
		diffPatternMatches(diffs, []string{"+", "=", "+"}) {
		// 模型把光标后到行尾的文本重复了一遍，需要覆盖掉重复部分。
		return SingleLineCompletionResult{
			CompletionText: lastLineOfCompletionText,
			Range: &SingleLineCompletionRange{
				Start: cursorPosition,
				End:   cursorPosition + len(currentText),
			},
		}
	}

	if diffPatternMatches(diffs, []string{"+", "-"}) ||
		diffPatternMatches(diffs, []string{"-", "+"}) {
		// 光标在行中，模型只插入了内容而没有重复到行尾。
		return SingleLineCompletionResult{CompletionText: lastLineOfCompletionText}
	}

	// 其他差异模式：有首个新增片段就用它。
	if len(diffs) > 0 && diffs[0].added {
		return SingleLineCompletionResult{CompletionText: diffs[0].value}
	}

	// 默认按简单插入处理。
	return SingleLineCompletionResult{CompletionText: lastLineOfCompletionText}
}
