// 原始终端回复测试：一次读取里到达的完整 OSC 11 回复应被丢弃。
// 来源：extensions/cli/src/ui/utils/terminalResponses.raw.test.ts
package utils

import (
	"reflect"
	"testing"
)

func TestRawTerminalReplies(t *testing.T) {
	t.Run("drops a raw VTE OSC 11 reply in one read", func(t *testing.T) {
		got := NewTerminalResponseFilter().Consume("\x1b]11;rgb:0000/0000/0000\x1b\\")
		want := FilteredInput{Kind: FilteredKindDrop}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}
