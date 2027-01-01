// terminalStatusLight 的单元测试，逐条对应 TS 的 terminalStatusLight.test.ts。
// TS 用 ink-testing-library 挂载 Hook 并 spy stdout/计时器；Go 版注入输出钩子并驱动控制器。
//
// 来源：extensions/cli/src/ui/terminalStatusLight.test.ts
package ui

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

var oldStatusEmoji = regexp.MustCompile(`[\x{1F7E2}\x{1F7E1}\x{1F534}]`)

func TestSessionTitle(t *testing.T) {
	cases := []struct {
		status SessionStatus
		name   string
		want   string
	}{
		{SessionStatusIdle, "myproject", "myproject — TNT"},
		{SessionStatusWorking, "myproject", TitleWorkingFrames[0] + " myproject — TNT"},
		{SessionStatusWaiting, "myproject", "myproject — TNT"},
		{SessionStatusIdle, "", "TNT"},
		{SessionStatusWorking, "  ", TitleWorkingFrames[0] + " TNT"},
	}
	for _, tc := range cases {
		if got := SessionTitle(tc.status, tc.name); got != tc.want {
			t.Fatalf("SessionTitle(%s,%q) = %q, want %q", tc.status, tc.name, got, tc.want)
		}
	}

	if got := SessionTitle(SessionStatusIdle, "tnt", 960); got != "tnt — TNT" {
		t.Fatalf("idle elapsed = %q", got)
	}
	if got := SessionTitle(SessionStatusWaiting, "tnt", 960); got != "tnt — TNT" {
		t.Fatalf("waiting elapsed = %q", got)
	}
	if got := SessionTitle(SessionStatusWorking, "tnt", 0); got != TitleWorkingFrames[0]+" tnt — TNT" {
		t.Fatalf("working 0 = %q", got)
	}
	if got := SessionTitle(SessionStatusWorking, "tnt", 480); got != TitleWorkingFrames[1]+" tnt — TNT" {
		t.Fatalf("working 480 = %q", got)
	}

	for _, status := range []SessionStatus{SessionStatusIdle, SessionStatusWorking, SessionStatusWaiting} {
		if oldStatusEmoji.MatchString(SessionTitle(status, "tnt")) {
			t.Fatalf("%s title carries emoji", status)
		}
	}
}

func withFakeStdout(t *testing.T, isTTY bool) *[]string {
	t.Helper()
	var written []string
	prevIsTTY := stdoutIsTTY
	prevWrite := stdoutWrite
	stdoutIsTTY = func() bool { return isTTY }
	stdoutWrite = func(text string) { written = append(written, text) }
	t.Cleanup(func() {
		stdoutIsTTY = prevIsTTY
		stdoutWrite = prevWrite
	})
	return &written
}

func TestWriteTerminalTitleTTY(t *testing.T) {
	written := withFakeStdout(t, true)
	WriteTerminalTitle("tnt — TNT")
	if len(*written) != 1 || (*written)[0] != "\x1b]0;tnt — TNT\x07" {
		t.Fatalf("written = %q", *written)
	}
}

func TestWriteTerminalTitleNoTTY(t *testing.T) {
	written := withFakeStdout(t, false)
	WriteTerminalTitle("tnt — TNT")
	if len(*written) != 0 {
		t.Fatalf("written = %q", *written)
	}
}

func TestWriteTerminalTitleStripsControlChars(t *testing.T) {
	written := withFakeStdout(t, true)
	WriteTerminalTitle("TNT ok\u0007\u001b]0;pwned\u0007")
	if (*written)[0] != "\x1b]0;TNT ok]0;pwned\x07" {
		t.Fatalf("payload = %q", (*written)[0])
	}
	WriteTerminalTitle("TNT a\u0009b\u000ac")
	if (*written)[1] != "\x1b]0;TNT abc\x07" {
		t.Fatalf("payload = %q", (*written)[1])
	}
}

func TestWriteTerminalTitleBoundsLength(t *testing.T) {
	written := withFakeStdout(t, true)
	WriteTerminalTitle(strings.Repeat("x", TitleMaxLength+50))
	want := "\x1b]0;" + strings.Repeat("x", TitleMaxLength) + "\x07"
	if (*written)[0] != want {
		t.Fatalf("payload len = %d", len((*written)[0]))
	}
}

func TestTerminalStatusLightSourceHasNoEmoji(t *testing.T) {
	source, err := os.ReadFile("terminal_status_light.go")
	if err != nil {
		t.Fatalf("read source: %v", err)
	}
	if oldStatusEmoji.Match(source) {
		t.Fatal("terminal_status_light.go carries an emoji glyph")
	}
}

func TestTerminalStatusLightAnimatesWorking(t *testing.T) {
	written := withFakeStdout(t, true)
	light := NewTerminalStatusLight()
	light.Update(SessionStatusWorking, "tnt")
	if len(*written) == 0 || (*written)[0] != "\x1b]0;"+TitleWorkingFrames[0]+" tnt — TNT\x07" {
		t.Fatalf("written = %q", *written)
	}
	if !light.Animating() {
		t.Fatal("expected animation while working")
	}
	light.Stop()
}

func TestTerminalStatusLightIdleOnTurnEnd(t *testing.T) {
	written := withFakeStdout(t, true)
	light := NewTerminalStatusLight()
	light.Update(SessionStatusWorking, "tnt")
	light.Update(SessionStatusIdle, "tnt")
	last := (*written)[len(*written)-1]
	if last != "\x1b]0;tnt — TNT\x07" {
		t.Fatalf("last = %q", last)
	}
	if light.Animating() {
		t.Fatal("animation must stop when turn ends")
	}
	light.Stop()
}

func TestTerminalStatusLightNoAnimationWhenIdle(t *testing.T) {
	written := withFakeStdout(t, true)
	light := NewTerminalStatusLight()
	light.Update(SessionStatusIdle, "tnt")
	if light.Animating() {
		t.Fatal("idle must not animate")
	}
	if len(*written) != 1 || (*written)[0] != "\x1b]0;tnt — TNT\x07" {
		t.Fatalf("written = %q", *written)
	}
}

func TestTerminalStatusLightRestoresIdleOnStop(t *testing.T) {
	written := withFakeStdout(t, true)
	light := NewTerminalStatusLight()
	light.Update(SessionStatusWorking, "tnt")
	light.Stop()
	last := (*written)[len(*written)-1]
	if last != "\x1b]0;tnt — TNT\x07" {
		t.Fatalf("last = %q", last)
	}
}
