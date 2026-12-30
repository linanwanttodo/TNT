// 剪贴板文本复制的测试：OSC 52 编码/包装、平台命令选择、复制通道与回退文件。
//
// 来源：extensions/cli/src/utils/clipboardText.test.ts
package utils

import (
	"encoding/base64"
	"os"
	"runtime"
	"strings"
	"testing"
)

func osc52(text string) string {
	return "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07"
}

func TestOSC52(t *testing.T) {
	t.Run("encodes the text the way the terminal expects", func(t *testing.T) {
		if got, ok := Osc52Sequence("hello", map[string]string{}); !ok || got != osc52("hello") {
			t.Fatalf("got %q ok=%v, want %q", got, ok, osc52("hello"))
		}
		if got, ok := Osc52Sequence("选择\n复制", map[string]string{}); !ok || got != osc52("选择\n复制") {
			t.Fatalf("got %q ok=%v, want %q", got, ok, osc52("选择\n复制"))
		}
	})

	t.Run("wraps the request for tmux and screen", func(t *testing.T) {
		tmuxWant := "\x1bPtmux;\x1b" + strings.ReplaceAll(osc52("hi"), "\x1b", "\x1b\x1b") + "\x1b\\"
		if got, ok := Osc52Sequence("hi", map[string]string{"TMUX": "/tmp/tmux-0"}); !ok || got != tmuxWant {
			t.Fatalf("tmux got %q ok=%v, want %q", got, ok, tmuxWant)
		}
		styWant := "\x1bP" + osc52("hi") + "\x1b\\"
		if got, ok := Osc52Sequence("hi", map[string]string{"STY": "1234.pts-0"}); !ok || got != styWant {
			t.Fatalf("screen got %q ok=%v, want %q", got, ok, styWant)
		}
	})

	t.Run("refuses text past the size a terminal accepts", func(t *testing.T) {
		fits := strings.Repeat("a", int(float64(OSC52MaxPayload)*0.7))
		if _, ok := Osc52Sequence(fits, map[string]string{}); !ok {
			t.Fatal("expected text near the payload limit to be accepted")
		}
		tooLong := strings.Repeat("a", OSC52MaxPayload)
		if _, ok := Osc52Sequence(tooLong, map[string]string{}); ok {
			t.Fatal("expected text past the payload limit to be refused")
		}
	})
}

func TestNativeClipboardCommands(t *testing.T) {
	t.Run("picks the helper for the platform", func(t *testing.T) {
		darwin := NativeClipboardCommands(map[string]string{}, "darwin")
		if len(darwin) != 1 || darwin[0].Command != "pbcopy" || len(darwin[0].Args) != 0 {
			t.Fatalf("darwin got %+v", darwin)
		}
		win := NativeClipboardCommands(map[string]string{}, "win32")
		if len(win) != 1 || win[0].Command != "clip" || len(win[0].Args) != 0 {
			t.Fatalf("win32 got %+v", win)
		}
	})

	t.Run("prefers the Wayland helper, then X11", func(t *testing.T) {
		both := NativeClipboardCommands(map[string]string{"WAYLAND_DISPLAY": "wayland-0", "DISPLAY": ":0"}, "linux")
		if len(both) == 0 || both[0].Command != "wl-copy" {
			t.Fatalf("both got %+v", both)
		}
		found := false
		for _, entry := range both {
			if entry.Command == "xclip" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected xclip in %+v", both)
		}

		x11 := NativeClipboardCommands(map[string]string{"DISPLAY": ":0"}, "linux")
		if len(x11) == 0 || x11[0].Command != "xclip" || strings.Join(x11[0].Args, " ") != "-selection clipboard" {
			t.Fatalf("x11 got %+v", x11)
		}

		headless := NativeClipboardCommands(map[string]string{}, "linux")
		if len(headless) != 1 || headless[0].Command != "xsel" {
			t.Fatalf("headless got %+v", headless)
		}
	})
}

func TestCopyText(t *testing.T) {
	t.Run("writes OSC 52 and reports the native helper that took the text", func(t *testing.T) {
		var written []string
		outcome, err := CopyText("hello", CopyOptions{
			Env:               map[string]string{},
			Platform:          "linux",
			Write:             func(data string) { written = append(written, data) },
			Run:               func(command ClipboardCommand, _ string) bool { return command.Command == "xsel" },
			FallbackDirectory: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(written) != 1 || written[0] != osc52("hello") {
			t.Fatalf("written %v", written)
		}
		if len(outcome.Channels) != 2 || outcome.Channels[0] != CopyChannelOSC52 || outcome.Channels[1] != CopyChannelNative {
			t.Fatalf("channels %v", outcome.Channels)
		}
	})

	t.Run("still copies on a machine with no clipboard helper at all", func(t *testing.T) {
		var written []string
		outcome, err := CopyText("hello", CopyOptions{
			Env:               map[string]string{},
			Platform:          "linux",
			Write:             func(data string) { written = append(written, data) },
			Run:               func(ClipboardCommand, string) bool { return false },
			FallbackDirectory: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(written) != 1 || written[0] != osc52("hello") {
			t.Fatalf("written %v", written)
		}
		if len(outcome.Channels) != 1 || outcome.Channels[0] != CopyChannelOSC52 {
			t.Fatalf("channels %v", outcome.Channels)
		}
	})

	t.Run("honours TNT_OSC_CLIPBOARD=0 and falls back to the platform clipboard", func(t *testing.T) {
		var written []string
		outcome, err := CopyText("hello", CopyOptions{
			Env:               map[string]string{"TNT_OSC_CLIPBOARD": "0", "DISPLAY": ":0"},
			Platform:          "linux",
			Write:             func(data string) { written = append(written, data) },
			Run:               func(ClipboardCommand, string) bool { return true },
			FallbackDirectory: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(written) != 0 {
			t.Fatalf("written %v, want none", written)
		}
		if len(outcome.Channels) != 1 || outcome.Channels[0] != CopyChannelNative {
			t.Fatalf("channels %v", outcome.Channels)
		}
	})

	t.Run("writes a file when neither channel answers", func(t *testing.T) {
		directory := t.TempDir()
		outcome, err := CopyText("line one\nline two", CopyOptions{
			Env:               map[string]string{"TNT_OSC_CLIPBOARD": "0"},
			Platform:          "linux",
			Write:             func(string) {},
			Run:               func(ClipboardCommand, string) bool { return false },
			FallbackDirectory: directory,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(outcome.Channels) != 1 || outcome.Channels[0] != CopyChannelFile {
			t.Fatalf("channels %v", outcome.Channels)
		}
		if !strings.HasPrefix(outcome.File, directory) {
			t.Fatalf("file %q not under %q", outcome.File, directory)
		}
		content, err := os.ReadFile(outcome.File)
		if err != nil {
			t.Fatal(err)
		}
		if string(content) != "line one\nline two" {
			t.Fatalf("content %q", content)
		}
	})

	t.Run("writes the fallback file private and with unique names", func(t *testing.T) {
		outcome, err := CopyText("secret", CopyOptions{
			Env:               map[string]string{"TNT_OSC_CLIPBOARD": "0"},
			Platform:          "linux",
			Write:             func(string) {},
			Run:               func(ClipboardCommand, string) bool { return false },
			FallbackDirectory: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		second, err := CopyText("secret", CopyOptions{
			Env:               map[string]string{"TNT_OSC_CLIPBOARD": "0"},
			Platform:          "linux",
			Write:             func(string) {},
			Run:               func(ClipboardCommand, string) bool { return false },
			FallbackDirectory: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}

		if runtime.GOOS != "windows" {
			info, err := os.Stat(outcome.File)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Fatalf("mode %o, want 600", info.Mode().Perm())
			}
		}
		if outcome.File == second.File {
			t.Fatalf("fallback files share the name %q", outcome.File)
		}
	})

	t.Run("skips OSC 52 for text it cannot carry and reports the file", func(t *testing.T) {
		var written []string
		huge := strings.Repeat("a", OSC52MaxPayload)
		outcome, err := CopyText(huge, CopyOptions{
			Env:               map[string]string{},
			Platform:          "linux",
			Write:             func(data string) { written = append(written, data) },
			Run:               func(ClipboardCommand, string) bool { return false },
			FallbackDirectory: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(written) != 0 {
			t.Fatalf("written %v, want none", written)
		}
		if len(outcome.Channels) != 1 || outcome.Channels[0] != CopyChannelFile {
			t.Fatalf("channels %v", outcome.Channels)
		}
	})
}

func TestNativeClipboardReads(t *testing.T) {
	t.Run("picks the reader for each platform", func(t *testing.T) {
		darwin := NativeClipboardReadCommands(map[string]string{}, "darwin")
		if len(darwin) == 0 || darwin[0].Command != "pbpaste" || len(darwin[0].Args) != 0 {
			t.Fatalf("darwin got %+v", darwin)
		}
		win := NativeClipboardReadCommands(map[string]string{}, "win32")
		if len(win) == 0 || win[0].Command != "powershell" {
			t.Fatalf("win32 got %+v", win)
		}
		linux := NativeClipboardReadCommands(map[string]string{"WAYLAND_DISPLAY": "wayland-0", "DISPLAY": ":0"}, "linux")
		names := make([]string, 0, len(linux))
		for _, entry := range linux {
			names = append(names, entry.Command)
		}
		if strings.Join(names, ",") != "wl-paste,xclip,xsel" {
			t.Fatalf("linux got %v", names)
		}
	})

	t.Run("returns the first non-empty clipboard answer", func(t *testing.T) {
		var seen []string
		text, ok := ReadClipboardText(ReadClipboardOptions{
			Env:      map[string]string{"WAYLAND_DISPLAY": "wayland-0"},
			Platform: "linux",
			Run: func(command ClipboardCommand) (string, bool) {
				seen = append(seen, command.Command)
				if command.Command == "wl-paste" {
					return "", false
				}
				return "pasted text", true
			},
		})
		if !ok || text != "pasted text" {
			t.Fatalf("got %q ok=%v", text, ok)
		}
		if strings.Join(seen, ",") != "wl-paste,xsel" {
			t.Fatalf("seen %v", seen)
		}
	})

	t.Run("reports null when no helper answers", func(t *testing.T) {
		_, ok := ReadClipboardText(ReadClipboardOptions{
			Env:      map[string]string{},
			Platform: "linux",
			Run:      func(ClipboardCommand) (string, bool) { return "", false },
		})
		if ok {
			t.Fatal("want no answer")
		}
	})
}
