// ANSI 转 HTML 测试：颜色/样式/链接/控制符处理与去转义。
// 来源：extensions/cli/src/export/ansi.test.ts
package export

import "testing"

func TestAnsiToHTMLTruthTable(t *testing.T) {
	cases := []struct {
		name, input, want string
	}{
		{"escapes text that carries no escape sequence", `a<b>&"`, "a&lt;b&gt;&amp;&quot;"},
		{"drops a reset with nothing open", "\x1b[0mtext", "text"},
		{"drops an empty parameter SGR", "\x1b[mtext", "text"},
		{"renders the base foreground colours", "\x1b[31mred\x1b[0m", `<span style="color:#cd3131">red</span>`},
		{"renders a bright foreground colour", "\x1b[91mhi\x1b[0m", `<span style="color:#f14c4c">hi</span>`},
		{"renders a background colour", "\x1b[44mblue\x1b[0m", `<span style="background-color:#2472c8">blue</span>`},
		{"renders a bright background colour", "\x1b[101mbg\x1b[0m", `<span style="background-color:#f14c4c">bg</span>`},
		{"renders bold and closes it", "\x1b[1mbold\x1b[22mplain", `<span style="font-weight:600">bold</span>plain`},
		{"renders dim", "\x1b[2mfaint\x1b[0m", `<span style="opacity:0.65">faint</span>`},
		{"renders italic and underline", "\x1b[3;4mboth\x1b[0m", `<span style="font-style:italic;text-decoration:underline">both</span>`},
		{"keeps declaration order for stacked styles", "\x1b[1;2;3;4mall\x1b[0m", `<span style="font-weight:600;opacity:0.65;font-style:italic;text-decoration:underline">all</span>`},
		{"swaps the defaults for reverse video", "\x1b[7minv\x1b[27m", `<span style="color:var(--surface);background-color:var(--text)">inv</span>`},
		{"swaps an explicit colour for reverse video", "\x1b[31;7minv\x1b[0m", `<span style="color:var(--surface);background-color:#cd3131">inv</span>`},
		{"resolves a 256-colour cube entry", "\x1b[38;5;196mcube\x1b[0m", `<span style="color:#ff0000">cube</span>`},
		{"resolves a 256-colour grey", "\x1b[48;5;255mgrey\x1b[0m", `<span style="background-color:#eeeeee">grey</span>`},
		{"resolves true colour", "\x1b[38;2;1;2;3mrgb\x1b[0m", `<span style="color:rgb(1,2,3)">rgb</span>`},
		{"clamps true colour components", "\x1b[38;2;300;-5;0mrgb\x1b[0m", `<span style="color:rgb(255,0,0)">rgb</span>`},
		{"drops a cursor movement", "before\x1b[2Kafter", "beforeafter"},
		{"drops a private mode set", "\x1b[?25lhidden\x1b[?25h", "hidden"},
		{"drops a window title", "\x1b]0;title\a" + "text", "text"},
		{"drops a carriage return", "one\rtwo", "onetwo"},
		{"keeps tabs and newlines", "a\tb\nc", "a\tb\nc"},
		{"renders an OSC 8 link", "\x1b]8;;https://example.com\a" + "here" + "\x1b]8;;\a", `<a href="https://example.com" rel="noreferrer noopener">here</a>`},
		{"refuses a javascript OSC 8 link", "\x1b]8;;javascript:alert(1)\a" + "x\x1b]8;;\a", "x"},
		{"refuses a command OSC 8 link", "\x1b]8;;command:tnt.openAgent\a" + "x\x1b]8;;\a", "x"},
		{"renders a mailto OSC 8 link", "\x1b]8;;mailto:someone@example.com\a" + "mail\x1b]8;;\a", `<a href="mailto:someone@example.com" rel="noreferrer noopener">mail</a>`},
		{"escapes text inside a styled span", "\x1b[32m<x>\x1b[0m", `<span style="color:#0dbc79">&lt;x&gt;</span>`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := AnsiToHTML(c.input); got != c.want {
				t.Errorf("AnsiToHTML(%q) = %q, want %q", c.input, got, c.want)
			}
		})
	}
	if got := AnsiToHTML(""); got != "" {
		t.Errorf("empty = %q", got)
	}
	if got := Color256ToHex(-1); got != "#000000" {
		t.Errorf("color256(-1) = %q", got)
	}
	if got := Color256ToHex(300); got != "#ffffff" {
		t.Errorf("color256(300) = %q", got)
	}
}

func TestStripAnsiRemovesSequences(t *testing.T) {
	if got := StripAnsi("\x1b[31mred\x1b[0m \x1b[2Kdone"); got != "red done" {
		t.Fatalf("StripAnsi = %q", got)
	}
}
