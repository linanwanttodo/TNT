// 系统消息工具的小工具：闭合标签、按代码块与换行切分文本、生成工具调用 ID 与增量。
// 来源：core/tools/systemMessageTools/systemToolUtils.ts
package systemmessagetools

import (
	"crypto/rand"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// CloseTag 把开标签转为闭标签：`<div>` → `</div>`。
func CloseTag(openingTag string) string {
	if len(openingTag) < 1 {
		return "</"
	}
	return "</" + openingTag[1:]
}

// SplitAtCodeblocksAndNewLines 在 ``` 与换行处切分并保留分隔符，丢弃空串。
func SplitAtCodeblocksAndNewLines(content string) []string {
	tokens := make([]string, 0)
	start := 0
	for index := 0; index < len(content); {
		if strings.HasPrefix(content[index:], "```") {
			if index > start {
				tokens = append(tokens, content[start:index])
			}
			tokens = append(tokens, "```")
			index += 3
			start = index
			continue
		}
		if content[index] == '\n' {
			if index > start {
				tokens = append(tokens, content[start:index])
			}
			tokens = append(tokens, "\n")
			index++
			start = index
			continue
		}
		index++
	}
	if start < len(content) {
		tokens = append(tokens, content[start:])
	}
	return filterNonEmpty(tokens)
}

func filterNonEmpty(tokens []string) []string {
	out := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if token != "" {
			out = append(out, token)
		}
	}
	return out
}

const idAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// randomLettersAndNumbers 生成随机字母数字串；拒绝采样避免取模偏差。
func randomLettersAndNumbers(length int) string {
	var b strings.Builder
	b.Grow(length)
	buf := make([]byte, length)
	for filled := 0; filled < length; {
		if _, err := rand.Read(buf); err != nil {
			// 极端情况下熵源不可用，用零字节继续，保证长度不变。
			for i := range buf {
				buf[i] = 0
			}
		}
		for _, value := range buf {
			if filled >= length {
				break
			}
			if value >= 248 {
				continue
			}
			b.WriteByte(idAlphabet[int(value)%len(idAlphabet)])
			filled++
		}
	}
	return b.String()
}

// GenerateOpenAIToolCallID 生成 `call_` 前缀的 24 位随机工具调用 ID。
func GenerateOpenAIToolCallID() string {
	return "call_" + randomLettersAndNumbers(24)
}

// CreateDelta 构造一个函数型工具调用增量。
func CreateDelta(name, args, id string) core.ToolCallDelta {
	return core.ToolCallDelta{
		Type: "function",
		Function: &core.ToolCallFunction{
			Name:      name,
			Arguments: args,
		},
		ID: id,
	}
}
