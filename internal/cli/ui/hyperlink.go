// Package ui 是 TUI 运行时核心：启动入口、超链接/通知控制序列与渲染辅助。
//
// A label that opens the URL it names, where the terminal supports it.
//
// OSC 8 is a terminal-side hint: the text stays exactly the text, and a terminal
// that does not know the sequence ignores it. That is why it can be on by
// default - and why `TNT_HYPERLINKS=0` exists for the terminal that renders the
// escape codes literally instead of swallowing them.
//
// Only http, https and mailto targets become links: a `command:` or
// `javascript:` target from model output or a file renders as its label.
//
// 来源：extensions/cli/src/ui/hyperlink.ts
package ui

import (
	"os"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// HyperlinksEnabled 报告是否输出 OSC 8 超链接（TNT_HYPERLINKS=0 关闭）。
func HyperlinksEnabled() bool {
	return os.Getenv("TNT_HYPERLINKS") != "0"
}

// Hyperlink 用 OSC 8 把 label 包成指向 url 的可点击文本；
// enabled 省略时读取 HyperlinksEnabled()；协议不被允许时原样返回 label。
func Hyperlink(label, url string, enabled ...bool) string {
	on := HyperlinksEnabled()
	if len(enabled) > 0 {
		on = enabled[0]
	}
	href := ""
	ok := false
	if on {
		href, ok = util.SafeLinkHref(url)
	}
	if !ok {
		return label
	}
	return "\x1b]8;;" + href + "\x1b\\" + label + "\x1b]8;;\x1b\\"
}
