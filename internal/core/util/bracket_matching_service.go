// 括号匹配服务：自动补全时只在“我们自己开启的括号对”内补全闭合括号。
// 有时括号对是在上一条补全建议里开启的，因此跨补全记住未闭合的开括号。
//
// 来源：core/util/BracketMatchingService.ts
package util

import (
	"iter"
	"strings"
)

// Brackets 是开括号到闭括号的映射。
var Brackets = map[rune]rune{
	'(': ')',
	'{': '}',
	'[': ']',
}

// BracketsReverse 是闭括号到开括号的映射。
var BracketsReverse = map[rune]rune{
	')': '(',
	'}': '{',
	']': '[',
}

// BracketMatchingService 保存上次补全遗留的未闭合开括号。
type BracketMatchingService struct {
	openingBracketsFromLastCompletion []rune
	lastCompletionFile                string
	hasLastCompletionFile             bool
}

// HandleAcceptedCompletion 扫描被接受的补全，记录未闭合的开括号与文件。
func (s *BracketMatchingService) HandleAcceptedCompletion(completion, filepath string) {
	s.openingBracketsFromLastCompletion = nil
	stack := s.scanBracketStack(completion, nil)
	s.openingBracketsFromLastCompletion = stack
	s.lastCompletionFile = filepath
	s.hasLastCompletionFile = true
}

// scanBracketStack 在 text 上维护括号栈；遇到不匹配的闭括号即停止。
func (s *BracketMatchingService) scanBracketStack(text string, stack []rune) []rune {
	for _, char := range text {
		if _, ok := Brackets[char]; ok {
			stack = append(stack, char)
			continue
		}
		if _, ok := BracketsReverse[char]; ok {
			if len(stack) == 0 {
				break
			}
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if Brackets[open] != char {
				break
			}
		}
	}
	return stack
}

// StopOnUnmatchedClosingBracket 过滤补全流：遇到没有匹配开括号的闭括号时，
// 产出其之前的部分并停止；流开头允许先出现空白与闭括号。
func (s *BracketMatchingService) StopOnUnmatchedClosingBracket(
	stream iter.Seq[string],
	prefix, suffix, filepath string,
	multiline bool,
) iter.Seq[string] {
	return func(yield func(string) bool) {
		var stack []rune
		if multiline {
			// 多行补全接续上一轮同文件补全遗留的开括号。
			if s.hasLastCompletionFile && s.lastCompletionFile == filepath {
				stack = append(stack, s.openingBracketsFromLastCompletion...)
			} else {
				s.lastCompletionFile = ""
				s.hasLastCompletionFile = false
			}
		} else {
			// 单行补全允许闭合当前行开启但当前行未闭合的括号对。
			currentLine := lastLine(prefix) + firstLine(suffix)
			stack = s.scanBracketStack(currentLine, stack)
		}

		// 后缀里已有的闭括号对应的开括号压到栈底，这样覆盖后仍能继续编辑。
		var suffixOpens []rune
		for _, char := range suffix {
			if char == ' ' {
				continue
			}
			openBracket, ok := BracketsReverse[char]
			if !ok {
				break
			}
			suffixOpens = append(suffixOpens, openBracket)
		}
		if len(suffixOpens) > 0 {
			reversed := make([]rune, 0, len(suffixOpens)+len(stack))
			for i := len(suffixOpens) - 1; i >= 0; i-- {
				reversed = append(reversed, suffixOpens[i])
			}
			stack = append(reversed, stack...)
		}

		seenNonWhitespaceOrClosingBracket := false
		for chunk := range stream {
			// 开头允许空白与闭括号先通过。
			if !seenNonWhitespaceOrClosingBracket {
				if index := firstNonWhitespaceOrClosingBracketIndex(chunk); index != -1 {
					if !yield(chunk[:index]) {
						return
					}
					chunk = chunk[index:]
					seenNonWhitespaceOrClosingBracket = true
				} else {
					if !yield(chunk) {
						return
					}
					continue
				}
			}

			for i, char := range chunk {
				if _, ok := BracketsReverse[char]; ok {
					if len(stack) == 0 {
						yield(chunk[:i])
						return
					}
					open := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					if Brackets[open] != char {
						// 栈顶与当前闭括号不匹配：截断到闭括号之前并停止。
						yield(chunk[:i])
						return
					}
				} else if _, ok := Brackets[char]; ok {
					stack = append(stack, char)
				}
			}
			if !yield(chunk) {
				return
			}
		}
	}
}

// firstNonWhitespaceOrClosingBracketIndex 返回首个既非空白也非 ) } ] 的字节位置；没有则 -1。
func firstNonWhitespaceOrClosingBracketIndex(chunk string) int {
	for i, char := range chunk {
		if char != ')' && char != '}' && char != ']' && !isSpaceRune(char) {
			return i
		}
	}
	return -1
}

func isSpaceRune(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\v', '\f', 0x85, 0xA0:
		return true
	}
	return false
}

func lastLine(text string) string {
	if idx := strings.LastIndexByte(text, '\n'); idx >= 0 {
		return text[idx+1:]
	}
	return text
}

func firstLine(text string) string {
	if idx := strings.IndexByte(text, '\n'); idx >= 0 {
		return text[:idx]
	}
	return text
}
