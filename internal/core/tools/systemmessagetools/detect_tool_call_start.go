// 检测缓冲区是否（部分）匹配框架接受的工具调用起始标记。
// 来源：core/tools/systemMessageTools/detectToolCallStart.ts
package systemmessagetools

import (
	"regexp"
	"strings"
)

// DetectToolCallStartResult 是检测结果。
type DetectToolCallStartResult struct {
	IsInToolCall     bool
	IsInPartialStart bool
	ModifiedBuffer   string
}

// DetectToolCallStart 匹配框架的 acceptedToolCallStarts；
// 非标准起始（如没有 ```tool 代码块）命中时按小写不敏感替换为规范起始。
func DetectToolCallStart(buffer string, toolCallFramework SystemMessageToolsFramework) DetectToolCallStartResult {
	starts := toolCallFramework.AcceptedToolCallStarts()
	modifiedBuffer := buffer
	isInToolCall := false
	isInPartialStart := false
	lowerCaseBuffer := strings.ToLower(buffer)
	for i, start := range starts {
		if strings.HasPrefix(lowerCaseBuffer, start[0]) {
			if i != 0 {
				regex, err := regexp.Compile("(?i)" + start[0])
				if err == nil {
					modifiedBuffer = regex.ReplaceAllString(buffer, start[1])
				} else {
					modifiedBuffer = strings.Replace(buffer, start[0], start[1], 1)
				}
			}
			isInToolCall = true
			break
		} else if strings.HasPrefix(start[0], lowerCaseBuffer) {
			isInPartialStart = true
		}
	}
	return DetectToolCallStartResult{
		IsInToolCall:     isInToolCall,
		IsInPartialStart: isInPartialStart,
		ModifiedBuffer:   modifiedBuffer,
	}
}
