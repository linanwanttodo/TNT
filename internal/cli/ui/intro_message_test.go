// 启动页头部测试：品牌字标、版本/帮助指向、不同终端宽度的居中与紧凑字标。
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

	t.Run("centers the wordmark and the lines under it at eighty columns", func(t *testing.T) {
		model := coreconfig.ModelConfig{Provider: "openai", Model: "gpt-4.1"}
		frame := RenderIntroMessage(IntroMessageOptions{
			Version:    "1.0.0",
			Columns:    80,
			NoColor:    true,
			ModelState: coreservices.ServiceResult[coreservices.ModelServiceState]{State: coreservices.ServiceStateReady, Value: coreservices.ModelServiceState{Model: &model}},
		})
		lines := strings.Split(frame, "\n")
		logo := tnt250IntroFindLine(lines, "███████")
		version := tnt250IntroFindLine(lines, "TNT CLI v")
		help := tnt250IntroFindLine(lines, "Send /help")
		if logo == "" {
			t.Fatal("missing logo line")
		}
		for _, pair := range []struct {
			name string
			line string
		}{{"logo", logo}, {"version", version}, {"help", help}} {
			if pair.line == "" {
				t.Fatalf("missing %s line", pair.name)
			}
			if diff := tnt250IntroCenterOf(pair.line) - 40; diff > 1 || diff < -1 {
				t.Fatalf("%s center = %.1f, want 40±1:\n%s", pair.name, 40+diff, frame)
			}
		}
	})

	t.Run("keeps the centered wordmark on one line at sixty columns", func(t *testing.T) {
		frame := RenderIntroMessage(IntroMessageOptions{Version: "1.0.0", Columns: 60, NoColor: true})
		lines := strings.Split(frame, "\n")
		logo := tnt250IntroFindLine(lines, "███████")
		if logo == "" {
			t.Fatal("missing logo line")
		}
		if diff := tnt250IntroCenterOf(logo) - 30; diff > 1 || diff < -1 {
			t.Fatalf("logo center = %.1f, want 30±1", tnt250IntroCenterOf(logo))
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
