// 终端文本清洗测试。
// 来源：extensions/cli/src/ui/utils/terminalTextSafety.test.ts
package utils

import "testing"

func TestSanitizeTerminalText(t *testing.T) {
	const (
		esc = "\u001b"
		bel = "\u0007"
		st  = esc + "\\"
	)

	red := esc + "[31mfailed" + esc + "[39m"
	styled := esc + "[1;38;5;208mwarn" + esc + "[0m"
	plain := "npm test\n  ✓ 12 passed — 中文 also survives"
	hostile := "a" + esc + "]0;x" + bel + esc + "[31mb" + esc + "[?1049hc"
	once := SanitizeTerminalText(hostile)

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "keeps SGR colour, which is how tool output arrives coloured",
			input: "a " + red + " b",
			want:  "a " + red + " b",
		},
		{
			name:  "keeps private-parameter SGR such as style resets",
			input: styled,
			want:  styled,
		},
		{
			name:  "keeps layout whitespace",
			input: "a\nb\tc",
			want:  "a\nb\tc",
		},
		{
			name:  "drops an OSC title change without leaking its payload",
			input: "ok " + esc + "]0;pwned" + bel + "done",
			want:  "ok done",
		},
		{
			name:  "drops an OSC terminated by ST",
			input: "a" + esc + "]52;c;AAAA" + st + "b",
			want:  "ab",
		},
		{
			// 链接以 OSC 开头，标签是 x，末尾 ST 是控制序列不是文本。
			name:  "drops a hyperlink OSC rather than rendering a foreign target",
			input: esc + "]8;id=1;https://evil" + st + "x" + st,
			want:  "x",
		},
		{
			// 没有终止符就无从判断序列边界，把参数当文本打印正是要避免的泄漏。
			name:  "drops the rest of an unterminated OSC",
			input: "a" + esc + "]0;pwned",
			want:  "a",
		},
		{
			name:  "drops non-SGR CSI sequences (1049h)",
			input: "a" + esc + "[?1049hb",
			want:  "ab",
		},
		{
			name:  "drops non-SGR CSI sequences (2J)",
			input: "a" + esc + "[2Jb",
			want:  "ab",
		},
		{
			name:  "drops non-SGR CSI sequences (6n)",
			input: "a" + esc + "[6nb",
			want:  "ab",
		},
		{
			name:  "drops non-SGR CSI sequences (2004h)",
			input: "a" + esc + "[?2004hb",
			want:  "ab",
		},
		{
			name:  "drops device control and application strings",
			input: "a" + esc + "P0;1|ZZZ" + st + "b",
			want:  "ab",
		},
		{
			name:  "drops application strings (_g123)",
			input: "a" + esc + "_g123" + st + "b",
			want:  "ab",
		},
		{
			name:  "drops two-character escapes that reset or move the cursor (c)",
			input: "a" + esc + "cb",
			want:  "ab",
		},
		{
			name:  "drops two-character escapes that reset or move the cursor (7)",
			input: "a" + esc + "7b",
			want:  "ab",
		},
		{
			name:  "drops two-character escapes that reset or move the cursor (8)",
			input: "a" + esc + "8b",
			want:  "ab",
		},
		{
			name:  "keeps the text that follows a keypad-mode switch (=)",
			input: "a" + esc + "=b",
			want:  "ab",
		},
		{
			name:  "keeps the text that follows a keypad-mode switch (>)",
			input: "a" + esc + ">b",
			want:  "ab",
		},
		{
			name:  "drops other control characters",
			input: "a" + esc + "[31m\u0000b\u0008c\u007fd",
			want:  "a" + esc + "[31mbcd",
		},
		{
			name:  "leaves plain text untouched",
			input: plain,
			want:  plain,
		},
		{
			name:  "is idempotent, so a value can pass through more than one layer",
			input: once,
			want:  once,
		},
		{
			name:  "drops a lone escape at the end",
			input: "abc" + esc,
			want:  "abc",
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := SanitizeTerminalText(tt.input); got != tt.want {
				t.Fatalf("SanitizeTerminalText(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
