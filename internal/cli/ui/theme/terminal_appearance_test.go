// theme/terminalAppearance 的单元测试，逐条对应 TS 的 terminalAppearance.test.ts。
// TS 用 PassThrough 事件流；Go 用 io.Pipe 模拟终端应答与关闭。
//
// 来源：extensions/cli/src/ui/theme/terminalAppearance.test.ts
package theme

import (
	"bytes"
	"io"
	"os"
	"testing"
	"time"
)

func boolPtr(v bool) *bool { return &v }

func TestParseOsc11Color(t *testing.T) {
	rgb, ok := ParseOsc11Color("\x1b]11;rgb:1e1e/2a2a/3131\x1b\\")
	if !ok || rgb != (RGB{R: 0x1e, G: 0x2a, B: 0x31}) {
		t.Fatalf("ST answer = %+v ok=%v", rgb, ok)
	}
	rgb, ok = ParseOsc11Color("\x1b]11;rgb:1e/2a/31\x07")
	if !ok || rgb != (RGB{R: 0x1e, G: 0x2a, B: 0x31}) {
		t.Fatalf("BEL answer = %+v ok=%v", rgb, ok)
	}
	if _, ok := ParseOsc11Color("abc"); ok {
		t.Fatal("keypress noise must not parse")
	}
}

func TestPerceivedBrightness(t *testing.T) {
	if got := PerceivedBrightness(RGB{R: 255, G: 255, B: 255}); got <= 200 {
		t.Fatalf("white brightness = %v", got)
	}
	if got := PerceivedBrightness(RGB{R: 0, G: 0, B: 0}); got >= 30 {
		t.Fatalf("black brightness = %v", got)
	}
}

func TestColorfgbgIsDark(t *testing.T) {
	darkCases := []string{"15;0", "15;8"}
	for _, value := range darkCases {
		if dark, ok := ColorfgbgIsDark(value); !ok || !dark {
			t.Fatalf("ColorfgbgIsDark(%q) = %v,%v", value, dark, ok)
		}
	}
	lightCases := []string{"0;15", "0;7"}
	for _, value := range lightCases {
		if dark, ok := ColorfgbgIsDark(value); !ok || dark {
			t.Fatalf("ColorfgbgIsDark(%q) = %v,%v", value, dark, ok)
		}
	}
	if _, ok := ColorfgbgIsDark(""); ok {
		t.Fatal("empty must be undefined")
	}
	if _, ok := ColorfgbgIsDark("not-a-number"); ok {
		t.Fatal("malformed must be undefined")
	}
}

func resetTerminalAppearance(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		SetDetectedTerminalIsDark(nil)
		os.Unsetenv("COLORFGBG")
	})
	SetDetectedTerminalIsDark(nil)
	os.Unsetenv("COLORFGBG")
}

func TestProbeTerminalIsDarkFromColorfgbg(t *testing.T) {
	resetTerminalAppearance(t)
	t.Setenv("COLORFGBG", "0;15")
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	var out bytes.Buffer
	if dark := ProbeTerminalIsDark(ProbeStreams{Stdin: r, Stdout: &out}, 50); dark {
		t.Fatal("COLORFGBG light slot must be light")
	}
	if out.Len() != 0 {
		t.Fatalf("wrote to terminal: %q", out.String())
	}
}

func TestProbeTerminalIsDarkFromOsc11(t *testing.T) {
	resetTerminalAppearance(t)
	r, w := io.Pipe()
	defer r.Close()
	go func() {
		_, _ = w.Write([]byte("\x1b]11;rgb:ffff/ffff/ffff\x1b\\"))
	}()
	var out bytes.Buffer
	if dark := ProbeTerminalIsDark(ProbeStreams{Stdin: r, Stdout: &out}, 500); dark {
		t.Fatal("white OSC answer must be light")
	}
}

func TestProbeTerminalIsDarkSilentTimeout(t *testing.T) {
	resetTerminalAppearance(t)
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	var out bytes.Buffer
	start := time.Now()
	if dark := ProbeTerminalIsDark(ProbeStreams{Stdin: r, Stdout: &out}, 30); !dark {
		t.Fatal("silent terminal must fall back dark")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("probe did not respect timeout")
	}
}

func TestProbeTerminalIsDarkStdinClosed(t *testing.T) {
	resetTerminalAppearance(t)
	r, w := io.Pipe()
	_ = w.Close()
	defer r.Close()
	var out bytes.Buffer
	if dark := ProbeTerminalIsDark(ProbeStreams{Stdin: r, Stdout: &out}, 500); !dark {
		t.Fatal("closed stdin must fall back dark")
	}
}

func TestProbeTerminalIsDarkRawModeRestored(t *testing.T) {
	resetTerminalAppearance(t)
	r, w := io.Pipe()
	defer r.Close()
	go func() {
		_, _ = w.Write([]byte("\x1b]11;rgb:0000/0000/0000\x1b\\"))
	}()
	var out bytes.Buffer
	modes := []bool{}
	if dark := ProbeTerminalIsDark(ProbeStreams{
		Stdin:  r,
		Stdout: &out,
		IsTTY:  true,
		IsRaw:  false,
		SetRawMode: func(mode bool) error {
			modes = append(modes, mode)
			return nil
		},
	}, 500); !dark {
		t.Fatal("black OSC answer must be dark")
	}
	if len(modes) != 2 || !modes[0] || modes[1] {
		t.Fatalf("raw mode toggles = %v", modes)
	}
}

func TestNormalizeThemeChoice(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "auto"},
		{"AUTO", "auto"},
		{"tencent-light", "tencent-light"},
		{"claude", "claude"},
		{"tencent-dark", "tencent-dark"},
		{"light-colorblind", "light-colorblind"},
		{"dark-daltonized", "dark-colorblind"},
		{"odd", "dark"},
	}
	for _, tc := range cases {
		if got := NormalizeThemeChoice(tc.in); got != tc.want {
			t.Fatalf("NormalizeThemeChoice(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestResolveThemeName(t *testing.T) {
	resetTerminalAppearance(t)
	for _, name := range ThemeNames {
		if got := ResolveThemeName(name); got != name {
			t.Fatalf("%s = %q", name, got)
		}
	}
	if got := ResolveThemeName("tencent-light"); got != "tencent-light" {
		t.Fatalf("tencent-light = %q", got)
	}
	if got := ResolveThemeName("claude"); got != "claude" {
		t.Fatalf("claude = %q", got)
	}
	if got := ResolveThemeName("dark-colorblind"); got != "dark-colorblind" {
		t.Fatalf("dark-colorblind = %q", got)
	}
	if got := ResolveThemeName("light-colorblind"); got != "light-colorblind" {
		t.Fatalf("light-colorblind = %q", got)
	}
	if got := ResolveThemeName("SOMETHING-odd"); got != "dark" {
		t.Fatalf("odd = %q", got)
	}

	SetDetectedTerminalIsDark(boolPtr(false))
	if got := ResolveThemeName("auto"); got != "light" {
		t.Fatalf("auto light probe = %q", got)
	}
	if got := ResolveThemeName(""); got != "light" {
		t.Fatalf("empty light probe = %q", got)
	}

	SetDetectedTerminalIsDark(boolPtr(true))
	if got := ResolveThemeName(""); got != "dark" {
		t.Fatalf("dark probe = %q", got)
	}

	SetDetectedTerminalIsDark(nil)
	if got := ResolveThemeName("auto"); got != "dark" {
		t.Fatalf("undetected = %q", got)
	}
}
