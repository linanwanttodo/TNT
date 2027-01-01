// 启动页头部测试：品牌字标、版本/帮助指向、不同终端宽度的左对齐与紧凑字标。
//
// 来源：extensions/cli/src/ui/IntroMessage.test.tsx
package ui

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func tnt250IntroCenterOf(line string) float64 {
	line = ansi.Strip(line)
	text := strings.TrimSpace(line)
	idx := strings.Index(line, text)
	if idx < 0 {
		return 0
	}
	return float64(idx) + float64(utf8.RuneCountInString(text))/2
}

func tnt250IntroFindLine(lines []string, needle string) string {
	for _, line := range lines {
		if strings.Contains(line, needle) {
			return line
		}
	}
	return ""
}

func TestTNT250IntroMessage(t *testing.T) {
	t.Run("renders the brand plate", func(t *testing.T) {
		frame := RenderIntroMessage(IntroMessageOptions{Version: "1.0.0", Columns: 80, NoColor: true})
		if !strings.Contains(frame, "██████") {
			t.Fatalf("frame missing brand plate:\n%s", frame)
		}
		if strings.Contains(frame, "Tip:") {
			t.Fatalf("frame should not contain Tip:\n%s", frame)
		}
	})

	t.Run("leaves Org, Config and Model to the status bar", func(t *testing.T) {
		frame := RenderIntroMessage(IntroMessageOptions{Version: "1.0.0", Columns: 80, NoColor: true})
		for _, want := range []string{"TNT CLI v1.0.0", "/help"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
		for _, unwanted := range []string{"Directory:", "GitHub:", "Org:", "Config:", "Loading..."} {
			if strings.Contains(frame, unwanted) {
				t.Fatalf("frame should not contain %q:\n%s", unwanted, frame)
			}
		}
	})

	t.Run("left aligns the wordmark and the lines under it at eighty columns", func(t *testing.T) {
		model := coreconfig.ModelConfig{Provider: "openai", Model: "gpt-4.1"}
		frame := RenderIntroMessage(IntroMessageOptions{
			Version:    "1.0.0",
			Columns:    80,
			NoColor:    true,
			ModelState: coreservices.ServiceResult[coreservices.ModelServiceState]{State: coreservices.ServiceStateReady, Value: coreservices.ModelServiceState{Model: &model}},
		})
		lines := strings.Split(frame, "\n")
		logoIndex := -1
		for i, line := range lines {
			if strings.Contains(line, "███████") {
				logoIndex = i
				break
			}
		}
		if logoIndex < 0 {
			t.Fatalf("missing logo line:\n%s", frame)
		}
		if strings.Index(lines[logoIndex], "█") != 0 {
			t.Fatalf("logo should start at column 0: %q", lines[logoIndex])
		}
		for _, needle := range []string{"TNT CLI v", "gpt-4.1", "Send /help"} {
			index := -1
			for i, line := range lines {
				if strings.Contains(line, needle) {
					index = i
					break
				}
			}
			if index < 0 {
				t.Fatalf("missing %q line:\n%s", needle, frame)
			}
			if index <= logoIndex {
				t.Fatalf("%q should sit below the wordmark:\n%s", needle, frame)
			}
			if !strings.HasPrefix(lines[index], needle) {
				t.Fatalf("%q should start at column 0: %q", needle, lines[index])
			}
		}
	})

	t.Run("keeps the left-aligned wordmark on one line at sixty columns", func(t *testing.T) {
		frame := RenderIntroMessage(IntroMessageOptions{Version: "1.0.0", Columns: 60, NoColor: true})
		lines := strings.Split(frame, "\n")
		logo := tnt250IntroFindLine(lines, "███████")
		if logo == "" {
			t.Fatal("missing logo line")
		}
		if strings.Index(logo, "█") != 0 {
			t.Fatalf("logo should start at column 0: %q", logo)
		}
		for _, line := range lines {
			if w := ansi.StringWidth(strings.TrimRight(line, " ")); w > 60 {
				t.Fatalf("line exceeds 60 columns (%d): %q", w, line)
			}
		}
	})

	t.Run("degrades to the compact wordmark on a very narrow terminal", func(t *testing.T) {
		frame := RenderIntroMessage(IntroMessageOptions{Version: "1.0.0", Columns: 24, NoColor: true})
		if !strings.Contains(frame, "▀██▀ █▄ █ ▀██▀") {
			t.Fatalf("frame missing compact logo:\n%s", frame)
		}
		if strings.Contains(frame, "███████") {
			t.Fatalf("frame should not contain wide logo:\n%s", frame)
		}
		for _, line := range strings.Split(frame, "\n") {
			if w := ansi.StringWidth(strings.TrimRight(line, " ")); w > 24 {
				t.Fatalf("line exceeds 24 columns (%d): %q", w, line)
			}
		}
	})
}
