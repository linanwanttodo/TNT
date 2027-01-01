// BrandBanner 测试：字标、版本与帮助指向，居中与窄屏紧凑字标。
//
// 来源：extensions/cli/src/ui/components/BrandBanner.test.tsx
package ui

import (
	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func brandTestCenterOf(line string) float64 {
	line = ansi.Strip(line)
	text := strings.TrimSpace(line)
	idx := strings.Index(line, text)
	if idx < 0 {
		return 0
	}
	return float64(idx) + float64(utf8.RuneCountInString(text))/2
}

func TestBrandBanner(t *testing.T) {
	t191SetLocaleEn(t)
	t.Setenv("NO_COLOR", "")

	t.Run("draws the wordmark, the name and the version", func(t *testing.T) {
		frame := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 80})
		for _, want := range []string{"███████  ██   ██  ███████", "TNT CLI v1.2.3", "Send /help for help information."} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
		for _, unwanted := range []string{"╭", "Directory:"} {
			if strings.Contains(frame, unwanted) {
				t.Fatalf("frame should not contain %q:\n%s", unwanted, frame)
			}
		}
	})

	t.Run("centers the wordmark over the version line", func(t *testing.T) {
		frame := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 80})
		lines := strings.Split(frame, "\n")
		logo, version := "", ""
		for _, line := range lines {
			if strings.Contains(line, "███████") {
				logo = line
			}
			if strings.Contains(line, "TNT CLI v") {
				version = line
			}
		}
		if logo == "" || version == "" {
			t.Fatalf("missing logo or version line:\n%s", frame)
		}
		if math.Abs(brandTestCenterOf(logo)-brandTestCenterOf(version)) > 1 {
			t.Fatalf("logo and version are not centered together:\n%s", frame)
		}
	})

	t.Run("switches to the compact wordmark when the terminal is narrow", func(t *testing.T) {
		frame := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 24})
		if !strings.Contains(frame, "▀██▀ █▄ █ ▀██▀") {
			t.Fatalf("frame missing compact wordmark:\n%s", frame)
		}
		if strings.Contains(frame, "███████") {
			t.Fatalf("frame should not contain the wide wordmark:\n%s", frame)
		}
		if !strings.Contains(frame, "TNT CLI v1.2.3") {
			t.Fatalf("frame missing version line:\n%s", frame)
		}
	})

	t.Run("keeps every wordmark row intact at sixty columns", func(t *testing.T) {
		frame := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 60})
		for _, row := range []string{
			"███████  ██   ██  ███████",
			" █████   ███  ██   █████",
			"  ███    ██ █ ██    ███",
			"  ███    ██  ███    ███",
		} {
			if !strings.Contains(frame, row) {
				t.Fatalf("frame missing wordmark row %q:\n%s", row, frame)
			}
		}
	})
}

func TestBrandBannerRightLinesShareLeftEdge(t *testing.T) {
	t191SetLocaleEn(t)
	t.Setenv("NO_COLOR", "1")
	model := &ModelStatus{Name: "deepseek-flash", DefaultCompletionOptions: &ModelThinkingOptions{ReasoningEffort: "default"}}
	frame := RenderBrandBanner(BrandBannerProps{Version: "0.0.1", Columns: 100, Model: model})
	lines := strings.Split(ansi.Strip(frame), "\n")
	leftEdge := func(needle string) int {
		for _, line := range lines {
			idx := strings.Index(line, needle)
			if idx >= 0 {
				return utf8.RuneCountInString(line[:idx])
			}
		}
		return -1
	}
	version := leftEdge("TNT CLI v0.0.1")
	modelCol := leftEdge("deepseek-flash · default")
	help := leftEdge("Send /help for help information.")
	if version < 0 || modelCol < 0 || help < 0 {
		t.Fatalf("missing banner lines:\n%s", frame)
	}
	if version != modelCol || modelCol != help {
		t.Fatalf("right lines do not share a left edge: version=%d model=%d help=%d\n%s", version, modelCol, help, frame)
	}
	if len(lines) < 4 {
		t.Fatalf("expected 4 logo lines:\n%s", frame)
	}
}

func TestBrandBannerRightLinesAlignUnderAmbiguousWide(t *testing.T) {
	t191SetLocaleEn(t)
	t.Setenv("NO_COLOR", "1")
	uiutils.SetAmbiguousCharactersWide(true)
	t.Cleanup(func() { uiutils.SetAmbiguousCharactersWide(false) })
	model := &ModelStatus{Name: "deepseek-flash", DefaultCompletionOptions: &ModelThinkingOptions{ReasoningEffort: "default"}}
	frame := RenderBrandBanner(BrandBannerProps{Version: "0.0.1", Columns: 120, Model: model})
	lines := strings.Split(ansi.Strip(frame), "\n")
	displayColumn := func(needle string) int {
		for _, line := range lines {
			idx := strings.Index(line, needle)
			if idx >= 0 {
				return uiutils.GetCachedStringWidth(line[:idx])
			}
		}
		return -1
	}
	version := displayColumn("TNT CLI v0.0.1")
	modelCol := displayColumn("deepseek-flash · default")
	help := displayColumn("Send /help for help information.")
	if version < 0 || modelCol < 0 || help < 0 {
		t.Fatalf("missing banner lines:\n%s", frame)
	}
	if version != modelCol || modelCol != help {
		t.Fatalf("ambiguous-wide columns differ: version=%d model=%d help=%d\n%s", version, modelCol, help, frame)
	}
}
