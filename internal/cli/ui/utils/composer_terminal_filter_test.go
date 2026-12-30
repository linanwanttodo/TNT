// 输入框终端应答过滤测试：暂存的 `]` 不吞掉后续键入，整条 OSC 应答被丢弃。
// 来源：extensions/cli/src/ui/utils/composerTerminalFilter.test.ts
package utils

import "testing"

func TestComposerTerminalFilterReturnsReplacedText(t *testing.T) {
	filter := NewComposerTerminalFilter(nil, nil)
	if got := filter.Consume("]", false); got != nil {
		t.Fatalf("consume(\"]\") = %v, want nil", *got)
	}
	got := filter.Consume("abc", false)
	if got == nil || *got != "abc" {
		t.Fatalf("consume(\"abc\") = %v, want abc", got)
	}
	filter.Reset()
}

func TestComposerTerminalFilterDropsRawOSCReply(t *testing.T) {
	filter := NewComposerTerminalFilter(nil, nil)
	if got := filter.Consume("\x1b]11;rgb:0000/0000/0000\x1b\\", false); got != nil {
		t.Fatalf("consume(OSC) = %v, want nil", *got)
	}
}
