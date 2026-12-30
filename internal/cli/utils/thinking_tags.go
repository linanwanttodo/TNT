// 旧格式思考标签（<think>/<thinking>）的统一解析。
// 转录投影、消息渲染和无头输出共用这一份正则，避免三处各自实现导致大小写或闭合判断不一致。
//
// 来源：extensions/cli/src/utils/thinkingTags.ts
package utils

import (
	"regexp"
	"strings"
)

// Go 的 regexp 无状态，编译一次并发共享安全；TS 每次返回新实例只是为了不共享 lastIndex。
var (
	thinkPattern       = regexp.MustCompile(`(?is)<(?:think|thinking)>(.*?)(?:</(?:think|thinking)>|$)`)
	closedThinkPattern = regexp.MustCompile(`(?is)<(?:think|thinking)>(.*?)</(?:think|thinking)>`)
	blankRunPattern    = regexp.MustCompile(`\n\s*\n\s*\n`)
)

// ThinkBlockPattern 返回任意 think 块的正则：第一个捕获组是思考内容，未闭合的标签延伸到文本末尾。
func ThinkBlockPattern() *regexp.Regexp { return thinkPattern }

// ClosedThinkBlockPattern 只匹配已闭合的 think 块，用于已经定稿的文本。
func ClosedThinkBlockPattern() *regexp.Regexp { return closedThinkPattern }

// ThinkingContent 是拆分结果；Thinking 为空表示原文没有 think 块（对应 TS 的 undefined）。
type ThinkingContent struct {
	Thinking    string
	CleanedText string
}

// ExtractThinkingContent 把第一段 think 块拆成思考内容，并从正文里移除所有块。
// 未闭合标签之后的文字都算思考内容，因为流停在那里时模型还在思考。
func ExtractThinkingContent(rawText string) ThinkingContent {
	if rawText == "" {
		return ThinkingContent{}
	}
	indices := thinkPattern.FindAllStringSubmatchIndex(rawText, -1)
	if len(indices) == 0 {
		return ThinkingContent{CleanedText: rawText}
	}
	thinking := strings.TrimSpace(rawText[indices[0][2]:indices[0][3]])

	// 按匹配区间一次性拼出正文，避免 TS 那样逐块 replace 字符串带来的重复扫描。
	var body strings.Builder
	last := 0
	for _, idx := range indices {
		body.WriteString(rawText[last:idx[0]])
		last = idx[1]
	}
	body.WriteString(rawText[last:])

	return ThinkingContent{Thinking: thinking, CleanedText: strings.TrimSpace(body.String())}
}

// StripThinkTags 移除已闭合的 think 块以及它们留下的空行，用于已经完成的输出。
func StripThinkTags(rawText string) string {
	cleaned := closedThinkPattern.ReplaceAllString(rawText, "")
	cleaned = blankRunPattern.ReplaceAllString(cleaned, "\n\n")
	return strings.TrimSpace(cleaned)
}
