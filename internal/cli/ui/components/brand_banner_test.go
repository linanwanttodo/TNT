// BrandBanner 测试：字标、版本与帮助指向，居中与窄屏紧凑字标。
//
// 来源：extensions/cli/src/ui/components/BrandBanner.test.tsx
package components

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"
)

func brandTestCenterOf(line string) float64 {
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
