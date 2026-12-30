// notify 的单元测试，逐条对应 TS 的 notify.test.ts。
//
// 来源：extensions/cli/src/ui/notify.test.ts
package ui

import (
	"reflect"
	"testing"
)

func TestTerminalNotification(t *testing.T) {
	t.Run("is off unless a mode is asked for", func(t *testing.T) {
		cases := []struct {
			env  map[string]string
			want NotifyMode
		}{
			{map[string]string{}, NotifyOff},
			{map[string]string{"TNT_NOTIFY": "yes"}, NotifyOff},
			{map[string]string{"TNT_NOTIFY": "bell"}, NotifyBell},
			{map[string]string{"TNT_NOTIFY": "1"}, NotifyOSC9},
			{map[string]string{"TNT_NOTIFY": "OSC9"}, NotifyOSC9},
		}
		for _, tc := range cases {
			if got := NotifyModeFor(tc.env); got != tc.want {
				t.Fatalf("env %v: got %q want %q", tc.env, got, tc.want)
			}
		}
	})

	t.Run("uses the sequence each mode names", func(t *testing.T) {
		if _, ok := NotifySequence(NotifyOff, "x"); ok {
			t.Fatal("off should produce no sequence")
		}
		if seq, ok := NotifySequence(NotifyBell, "x"); !ok || seq != "\a" {
			t.Fatalf("bell: got %q ok=%v", seq, ok)
		}
		if seq, _ := NotifySequence(NotifyOSC9, "done"); seq != "\x1b]9;done\a" {
			t.Fatalf("osc9: got %q", seq)
		}
		// 文本里的标题变更会提前结束 OSC，把余下内容交给终端；整个序列连同载荷一起剥离。
		if seq, _ := NotifySequence(NotifyOSC9, "done\a\x1b]0;pwned\a"); seq != "\x1b]9;done\a" {
			t.Fatalf("osc9 sanitized: got %q", seq)
		}
	})

	t.Run("stays quiet for a turn short enough that nobody looked away", func(t *testing.T) {
		written := []string{}
		sent := NotifyTurnComplete(NotifyTurnOptions{
			Mode:      NotifyOSC9,
			ElapsedMs: NotifyMinMS - 1,
			Text:      "done",
			Write:     func(value string) { written = append(written, value) },
		})
		if sent || len(written) != 0 {
			t.Fatalf("sent=%v written=%v", sent, written)
		}
	})

	t.Run("writes once for a long turn", func(t *testing.T) {
		written := []string{}
		sent := NotifyTurnComplete(NotifyTurnOptions{
			Mode:      NotifyOSC9,
			ElapsedMs: NotifyMinMS,
			Text:      "done",
			Write:     func(value string) { written = append(written, value) },
		})
		if !sent || !reflect.DeepEqual(written, []string{"\x1b]9;done\a"}) {
			t.Fatalf("sent=%v written=%v", sent, written)
		}
	})
}
