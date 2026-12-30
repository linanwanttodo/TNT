// 备用缓冲区开关测试。
// 来源：extensions/cli/src/ui/utils/terminalScreen.test.ts
package utils

import (
	"strings"
	"testing"
)

func stubStdout(t *testing.T, isTTY bool) *[]string {
	t.Helper()
	writes := []string{}
	origIsTTY := stdoutIsTTY
	origWrite := writeStdoutRaw
	stdoutIsTTY = func() bool { return isTTY }
	writeStdoutRaw = func(data string) { writes = append(writes, data) }
	t.Cleanup(func() {
		// TS 的 afterEach 会先离开备用缓冲区再恢复桩函数。
		LeaveAlternateScreen()
		stdoutIsTTY = origIsTTY
		writeStdoutRaw = origWrite
	})
	return &writes
}

func TestAlternateScreen(t *testing.T) {
	t.Run("enters once and leaves when the app tears down", func(t *testing.T) {
		LeaveAlternateScreen()
		writes := stubStdout(t, true)

		EnterAlternateScreen()
		EnterAlternateScreen()
		enterCount := 0
		for _, chunk := range *writes {
			if strings.Contains(chunk, "\x1b[?1049h") {
				enterCount++
			}
		}
		if enterCount != 1 {
			t.Fatalf("enter writes = %d, want 1", enterCount)
		}

		LeaveAlternateScreen()
		LeaveAlternateScreen()
		leaveCount := 0
		for _, chunk := range *writes {
			if chunk == "\x1b[?1049l" {
				leaveCount++
			}
		}
		if leaveCount != 1 {
			t.Fatalf("leave writes = %d, want 1", leaveCount)
		}
	})

	t.Run("writes nothing when stdout is not a terminal", func(t *testing.T) {
		LeaveAlternateScreen()
		writes := stubStdout(t, false)

		EnterAlternateScreen()
		LeaveAlternateScreen()
		if len(*writes) != 0 {
			t.Fatalf("writes = %v, want none", *writes)
		}
	})
}

func TestAlternateScreenEnabled(t *testing.T) {
	t.Run("defaults to the alternate buffer and honours the off spellings", func(t *testing.T) {
		if !AlternateScreenEnabled(map[string]string{}) {
			t.Fatal("default should be enabled")
		}
		for _, value := range []string{"1", "true", "on", " ON "} {
			if !AlternateScreenEnabled(map[string]string{"TNT_ALT_SCREEN": value}) {
				t.Fatalf("%q should be enabled", value)
			}
		}
		for _, value := range []string{"0", "false", "off", " OFF "} {
			if AlternateScreenEnabled(map[string]string{"TNT_ALT_SCREEN": value}) {
				t.Fatalf("%q should be disabled", value)
			}
		}
	})
}
