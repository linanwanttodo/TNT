// TNT 启动字标的测试：宽度阈值与版本号展示。
//
// 来源：extensions/cli/src/startup/asciiArt.test.ts
package startup

import (
	"regexp"
	"strings"
	"testing"
)

var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

func stripANSI(text string) string {
	return ansiPattern.ReplaceAllString(text, "")
}

func TestAsciiArt(t *testing.T) {
	t.Run("draws TNT as a compact two-line half-block wordmark", func(t *testing.T) {
		plain := stripANSI(TNTASCIIArt)
		rawLines := strings.Split(plain, "\n")
		lines := make([]string, 0, len(rawLines))
		for _, line := range rawLines {
			if strings.TrimSpace(line) != "" {
				lines = append(lines, line)
			}
		}

		if len(lines) != 2 {
			t.Fatalf("got %d non-empty lines, want 2: %q", len(lines), lines)
		}
		if !strings.Contains(lines[0], "▀██▀") {
			t.Fatalf("line 0 %q missing wordmark", lines[0])
		}
		// 版本号由 core/startup 提供；Go 仓库没有 package.json 时是 vunknown，断言保持前缀与版本一致。
		if !strings.Contains(lines[0], "v"+currentVersion()) {
			t.Fatalf("line 0 %q missing version suffix", lines[0])
		}
		if !strings.Contains(lines[1], " ██ ") {
			t.Fatalf("line 1 %q missing wordmark", lines[1])
		}
		for _, line := range lines {
			if len([]rune(line)) > 40 {
				t.Fatalf("line %q exceeds 40 columns", line)
			}
		}
	})

	t.Run("getDisplayableAsciiArt", func(t *testing.T) {
		prev := stdoutColumns
		t.Cleanup(func() { stdoutColumns = prev })

		cases := []struct {
			name    string
			columns int
			art     bool
		}{
			{"should return TNT ASCII art when terminal is wide enough", 80, true},
			{"should return just the version string when terminal is too narrow", 20, false},
			{"should return just the version string when terminal is below threshold", 29, false},
			{"should return TNT ASCII art when terminal is exactly at threshold", 30, true},
			{"should default to TNT ASCII art when columns is undefined", 80, true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				width := tc.columns
				stdoutColumns = func() int { return width }
				result := GetDisplayableAsciiArt()
				if tc.art {
					if result != TNTASCIIArt {
						t.Fatalf("got art false, want marker art")
					}
					return
				}
				if result == TNTASCIIArt {
					t.Fatal("got art, want version string")
				}
				if !strings.HasPrefix(result, "v") {
					t.Fatalf("got %q, want version string", result)
				}
			})
		}
	})
}
