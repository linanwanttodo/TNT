// 补全字符流过滤器：按“行尾后仅剩空白/首个换行/停止词/后缀开头”截断模型输出。
//
// 来源：core/autocomplete/filtering/streamTransforms/charStream.ts
package streamtransforms

import (
	"iter"
	"strings"
	"unicode"
)

// OnlyWhitespaceAfterEndOfLine 产出字符直到遇到“行尾符 + 非空白字符”；
// 行尾符先挂起，下一块到来时才决定是否停止。停止时调用 fullStop。
func OnlyWhitespaceAfterEndOfLine(stream iter.Seq[string], endOfLine []string, fullStop func()) iter.Seq[string] {
	return func(yield func(string) bool) {
		pending := ""
		for chunk := range stream {
			chunk = pending + chunk
			pending = ""

			for i := 0; i < len(chunk)-1; i++ {
				if containsToken(endOfLine, chunk[i:i+1]) && !isWhitespaceRune(rune(chunk[i+1])) {
					yield(chunk[:i+1])
					fullStop()
					return
				}
			}

			if len(chunk) == 0 {
				continue
			}
			last := chunk[len(chunk)-1:]
			if containsToken(endOfLine, last) {
				pending = last
				if len(chunk) > 1 {
					if !yield(chunk[:len(chunk)-1]) {
						return
					}
				}
			} else {
				if !yield(chunk) {
					return
				}
			}
		}
		if pending != "" {
			yield(pending)
		}
	}
}

// NoFirstCharNewline 若流的第一块以换行开头则直接结束，否则原样透传。
func NoFirstCharNewline(stream iter.Seq[string]) iter.Seq[string] {
	return func(yield func(string) bool) {
		first := true
		for char := range stream {
			if first {
				first = false
				if strings.HasPrefix(char, "\n") || strings.HasPrefix(char, "\r") {
					return
				}
			}
			if !yield(char) {
				return
			}
		}
	}
}

// StopAtStopTokens 逐字符产出输入流，遇到任一停止词时立即停止。
// 缓冲区始终保留 maxStopTokenLength 个字符以处理跨块拆分的停止词；
// 流结束后会从剩余缓冲里剔除已遇到的停止词，再输出其余字符。
func StopAtStopTokens(stream iter.Seq[string], stopTokens []string) iter.Seq[string] {
	return func(yield func(string) bool) {
		if len(stopTokens) == 0 {
			for char := range stream {
				if !yield(char) {
					return
				}
			}
			return
		}

		maxStopTokenLength := 0
		for _, token := range stopTokens {
			if len(token) > maxStopTokenLength {
				maxStopTokenLength = len(token)
			}
		}
		buffer := ""

		for chunk := range stream {
			buffer += chunk
			for len(buffer) >= maxStopTokenLength {
				// 用 rune 计数避免多字节字符被切坏；真实 token 一般全为 ASCII。
				if hasAnyPrefix(buffer, stopTokens) {
					return
				}
				_, size := firstRune(buffer)
				if !yield(buffer[:size]) {
					return
				}
				buffer = buffer[size:]
			}
		}
		// 剔除可能残留的停止词（JS 的 String.replace 只替换第一处）。
		for _, token := range stopTokens {
			buffer = strings.Replace(buffer, token, "", 1)
		}
		for _, char := range buffer {
			if !yield(string(char)) {
				return
			}
		}
	}
}

// StopAtStartOf 在流中检测到后缀开头时停止；sequenceLength 为检测窗口长度（TS 默认 20）。
func StopAtStartOf(stream iter.Seq[string], suffix string, sequenceLength int) iter.Seq[string] {
	return func(yield func(string) bool) {
		if len([]rune(suffix)) < sequenceLength {
			for chunk := range stream {
				if !yield(chunk) {
					return
				}
			}
			return
		}
		// sequenceLength * 1.5 的启发式窗口，容忍缩进/空白的小差异。
		targetRunes := []rune(strings.TrimLeftFunc(suffix, unicode.IsSpace))
		targetLen := sequenceLength * 3 / 2
		if targetLen > len(targetRunes) {
			targetLen = len(targetRunes)
		}
		targetPart := string(targetRunes[:targetLen])

		var buffer []rune

		for chunk := range stream {
			buffer = append(buffer, []rune(chunk)...)
			if len(buffer) >= sequenceLength && strings.Contains(targetPart, string(buffer)) {
				return
			}
			for len(buffer) > sequenceLength {
				if !yield(string(buffer[0])) {
					return
				}
				buffer = buffer[1:]
			}
		}
		if len(buffer) > 0 {
			yield(string(buffer))
		}
	}
}

func containsToken(tokens []string, value string) bool {
	for _, token := range tokens {
		if token == value {
			return true
		}
	}
	return false
}

func hasAnyPrefix(buffer string, tokens []string) bool {
	for _, token := range tokens {
		if strings.HasPrefix(buffer, token) {
			return true
		}
	}
	return false
}

func firstRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 1
}

func isWhitespaceRune(r rune) bool {
	// JS trim 视作空白的字符（比 unicode.IsSpace 略窄，对代码流足够）。
	switch r {
	case ' ', '\t', '\n', '\r', '\v', '\f', 0x00A0, 0xFEFF:
		return true
	}
	return false
}
