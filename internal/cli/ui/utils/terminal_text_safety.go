// 去掉会让终端“执行动作”的控制序列，保留只改变外观的 SGR 颜色。
//
// 工具输出、文件内容与抓取的网页都是外部数据，其中的转义会被终端执行：
// OSC 能改标题或剪贴板，CSI 能切换备用缓冲区或打开括号粘贴，ESC c 直接重置终端。
// 颜色是唯一值得保留的一类——测试运行器和编译器的彩色输出正是这样到达的。
// 来源：extensions/cli/src/ui/utils/terminalTextSafety.ts
package utils

import "strings"

const (
	codeEscape  = 0x1b
	codeBell    = 0x07
	codeNewline = 0x0a
	codeTab     = 0x09
	codeDelete  = 0x7f
)

// isCsiParameter 判断字节是否落在 CSI 参数字节范围（含 ? < = > 等私有前缀）。
func isCsiParameter(code byte) bool { return code >= 0x30 && code <= 0x3f }

// isCsiIntermediate 判断字节是否落在 CSI 中间字节范围。
func isCsiIntermediate(code byte) bool { return code >= 0x20 && code <= 0x2f }

// consumeEscape 消费从 start 开始的转义序列，返回其后文本的起始下标；
// 需要保留的序列通过 emit 输出。序列被截断时返回字符串末尾，因为无法判断其边界。
func consumeEscape(text string, start int, emit func(kept string)) int {
	length := len(text)
	if start+1 >= length {
		return length
	}

	kind := text[start+1]

	if kind == '[' {
		index := start + 2
		for index < length && isCsiParameter(text[index]) {
			index++
		}
		for index < length && isCsiIntermediate(text[index]) {
			index++
		}
		if index >= length {
			return length
		}
		// 只有 SGR（m）改变外观；其他终结字节都在命令终端。
		if text[index] == 'm' {
			emit(text[start : index+1])
		}
		return index + 1
	}

	if kind == ']' || kind == 'P' || kind == '_' || kind == '^' || kind == 'X' {
		// 字符串序列以 BEL 或 ST 结束。出现既非 ST 的 ESC 说明终止符没来，
		// 此时连剩余内容一起丢弃，而不是把参数当文本显示出来。
		index := start + 2
		for index < length {
			if text[index] == codeBell {
				return index + 1
			}
			if text[index] == codeEscape {
				if index+1 < length && text[index+1] == '\\' {
					return index + 2
				}
				return length
			}
			index++
		}
		return length
	}

	if kind == '(' || kind == ')' || kind == '#' || kind == '%' {
		// 字符集指定在 ESC 之后还要占一个字节。
		return min(start+3, length)
	}

	// 单字符 Fe 转义（c 重置、7/8 保存恢复光标、=/ > 小键盘模式）：后面的文本属于调用方。
	return start + 2
}

// SanitizeTerminalText 剥离会命令终端的控制序列，保留 SGR 颜色与布局所需的空白。
func SanitizeTerminalText(text string) string {
	var out strings.Builder
	index := 0

	for index < len(text) {
		code := text[index]

		if code == codeEscape {
			index = consumeEscape(text, index, func(kept string) {
				out.WriteString(kept)
			})
			continue
		}

		if code == codeNewline || code == codeTab {
			out.WriteByte(code)
			index++
			continue
		}

		// 其他 C0 控制符与 DEL：退格或回车会改写读者所见，不是工具想展示的数据。
		if code < 0x20 || code == codeDelete {
			index++
			continue
		}

		out.WriteByte(code)
		index++
	}

	return out.String()
}
