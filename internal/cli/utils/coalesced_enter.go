// 拆分“文本 + 末尾换行”合并到达的 stdin 片段。
// 部分终端把一次 Enter 和前面的文本放在同一个读里，调用方据此把正文直接提交；
// 含多个换行的片段是粘贴，原样交回调用方处理。
//
// 来源：extensions/cli/src/utils/coalescedEnter.ts
package utils

import "strings"

// CoalescedEnter 是合并到达的文本与其末尾换行的拆分结果。
type CoalescedEnter struct {
	// Body 是末尾换行之前的输入文本。
	Body string
}

// SplitTrailingEnter 识别以 \r\n、\r 或 \n 结尾且正文不含其他换行的输入。
// 不满足时返回 nil。
func SplitTrailingEnter(input string) *CoalescedEnter {
	ending := ""
	switch {
	case strings.HasSuffix(input, "\r\n"):
		ending = "\r\n"
	case strings.HasSuffix(input, "\r"):
		ending = "\r"
	case strings.HasSuffix(input, "\n"):
		ending = "\n"
	default:
		return nil
	}
	body := input[:len(input)-len(ending)]
	if strings.ContainsAny(body, "\r\n") {
		return nil
	}
	return &CoalescedEnter{Body: body}
}
