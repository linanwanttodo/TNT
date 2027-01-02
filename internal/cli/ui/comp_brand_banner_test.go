// BrandBanner 测试：字标在上、三行说明在下方左对齐，窄屏紧凑字标。
//
// 来源：extensions/cli/src/ui/components/BrandBanner.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// brandShadowFree 去掉 ANSI、左边距与描边方块，恢复字标字形行用于比对。
func brandShadowFree(frame string) string {
	lines := strings.Split(ansi.Strip(frame), "\n")
	for i, line := range lines {
		line = strings.ReplaceAll(line, "░", " ")
		line = strings.TrimPrefix(line, "  ")
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}

// brandTestLeftEdge 返回一行去掉 ANSI 后首个可见字符的显示列。
func brandTestLeftEdge(line string) int {
	plain := ansi.Strip(line)
	trimmed := strings.TrimLeft(plain, " ")
	return uiutils.GetCachedStringWidth(plain[:len(plain)-len(trimmed)])
}

// 隔离会话里的 effort 覆盖，保证横幅断言不依赖用户当前设置。
func withDefaultEffort(t *testing.T) {
	t.Helper()
	orig := bsbGetReasoningOverride
	bsbGetReasoningOverride = func() *session.ReasoningDepth { return nil }
	t.Cleanup(func() { bsbGetReasoningOverride = orig })
}

func TestBrandBanner(t *testing.T) {
	withDefaultEffort(t)
	t191SetLocaleEn(t)
	t.Setenv("NO_COLOR", "")

	t.Run("draws the wordmark, the name and the version", func(t *testing.T) {
		frame := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 80})
		for _, want := range []string{"████████████  ███      ███  ████████████", "TNT CLI v1.2.3", "Send /help for help information."} {
			if !strings.Contains(brandShadowFree(frame), want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
		for _, unwanted := range []string{"╭", "Directory:"} {
			if strings.Contains(frame, unwanted) {
				t.Fatalf("frame should not contain %q:\n%s", unwanted, frame)
			}
		}
		for _, line := range strings.Split(ansi.Strip(frame), "\n") {
			if strings.Contains(line, "█") {
				if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
					t.Fatalf("wordmark should keep a 2-column left margin: %q", line)
				}
				break
			}
		}
	})

	t.Run("puts the three info lines under the wordmark, left aligned", func(t *testing.T) {
		model := &ModelStatus{Name: "deepseek-flash", DefaultCompletionOptions: &ModelThinkingOptions{ReasoningEffort: "default"}}
		frame := RenderBrandBanner(BrandBannerProps{Version: "0.0.1", Columns: 120, Model: model})
		lines := strings.Split(frame, "\n")
		lastLogo := -1
		for index, line := range lines {
			if strings.Contains(line, "█") || strings.Contains(line, "▀") {
				lastLogo = index
			}
		}
		if lastLogo < 0 {
			t.Fatalf("missing wordmark:\n%s", frame)
		}
		for _, needle := range []string{"TNT CLI v0.0.1", "deepseek-flash · default", "Send /help for help information."} {
			index := -1
			for i, line := range lines {
				if strings.Contains(line, needle) {
					index = i
					break
				}
			}
			if index <= lastLogo {
				t.Fatalf("%q should sit below the wordmark:\n%s", needle, frame)
			}
			if edge := brandTestLeftEdge(lines[index]); edge != brandInfoLeftMargin {
				t.Fatalf("%q starts at column %d, want %d:\n%s", needle, edge, brandInfoLeftMargin, frame)
			}
		}
	})

	t.Run("switches to the compact wordmark when the terminal is narrow", func(t *testing.T) {
		frame := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 24})
		if !strings.Contains(brandShadowFree(frame), "▀██▀ █▄ █ ▀██▀") {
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
			"█████████  ███   ███  █████████",
			"█████████  ████  ███  █████████",
			"   ███     ██ ██ ███     ███   ",
			"   ███     ██  █████     ███   ",
		} {
			if !strings.Contains(brandShadowFree(frame), strings.TrimRight(row, " ")) {
				t.Fatalf("frame missing wordmark row %q:\n%s", row, frame)
			}
		}
	})
}

func TestBrandBannerWordmarkRowsHaveEqualWidth(t *testing.T) {
	withDefaultEffort(t)
	t191SetLocaleEn(t)
	t.Setenv("NO_COLOR", "")
	for _, columns := range []int{120, 100, 80, 60, 24} {
		logo := brandLogoFor(columns)
		wantWidth := brandLogoLeftMargin + brandRuneWidth(brandBannerGrid(columns))
		for _, frame := range []int{0, 6, BrandAnimationFrames - 1} {
			lines := strings.Split(ansi.Strip(RenderBrandBanner(BrandBannerProps{Version: "1.0.0", Columns: columns, Frame: frame})), "\n")
			if len(lines) <= len(logo) {
				t.Fatalf("columns=%d frame=%d has %d lines for %d logo rows", columns, frame, len(lines), len(logo))
			}
			for i := range logo {
				if got := ansi.StringWidth(lines[i]); got != wantWidth {
					t.Fatalf("columns=%d frame=%d row %d width = %d, want %d: %q", columns, frame, i, got, wantWidth, lines[i])
				}
			}
			if strings.TrimSpace(lines[len(logo)]) != "" {
				t.Fatalf("columns=%d frame=%d should keep a blank line after the wordmark: %q", columns, frame, lines[len(logo)])
			}
			if !strings.Contains(lines[len(logo)+1], "TNT CLI v1.0.0") {
				t.Fatalf("columns=%d frame=%d info lines must start below the wordmark: %q", columns, frame, lines[len(logo)+1])
			}
		}
	}
}

// 三行说明共享同一条左边缘，且贴终端的第 0 列（真实终端里方块字符按一格画，
// 不能用字标宽度去补空格，否则三行会被推出不同的偏移）。
func TestBrandBannerInfoLinesShareColumnZero(t *testing.T) {
	withDefaultEffort(t)
	t191SetLocaleEn(t)
	t.Setenv("NO_COLOR", "1")
	model := &ModelStatus{Name: "deepseek-flash", DefaultCompletionOptions: &ModelThinkingOptions{ReasoningEffort: "default"}}
	frame := RenderBrandBanner(BrandBannerProps{Version: "0.0.1", Columns: 100, Model: model})
	lines := strings.Split(ansi.Strip(frame), "\n")
	columns := make([]int, 0, 3)
	for _, needle := range []string{"TNT CLI v0.0.1", "deepseek-flash · default", "Send /help for help information."} {
		for _, line := range lines {
			if strings.Contains(line, needle) {
				columns = append(columns, brandTestLeftEdge(line))
				break
			}
		}
	}
	if len(columns) != 3 {
		t.Fatalf("missing banner lines:\n%s", frame)
	}
	if columns[0] != brandInfoLeftMargin || columns[0] != columns[1] || columns[1] != columns[2] {
		t.Fatalf("info lines left edges differ: %v\n%s", columns, frame)
	}
	if len(lines) < 4 {
		t.Fatalf("expected 4 logo lines:\n%s", frame)
	}
}

// 宽屏时全称艺术字排在字标右侧并保持 3 行高，整块不超出终端列宽。
func TestBrandBannerTaglineArtSitsRightOfWordmark(t *testing.T) {
	withDefaultEffort(t)
	t191SetLocaleEn(t)
	t.Setenv("NO_COLOR", "1")
	frame := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 120})
	lines := strings.Split(ansi.Strip(frame), "\n")
	logoRows := brandLogoRowCount(120)
	if len(lines) < logoRows {
		t.Fatalf("missing logo rows:\n%s", frame)
	}
	artRows := []string{
		brandTaglineArtRows[0],
		brandTaglineArtRows[1],
		brandTaglineArtRows[2],
		brandTaglineArtRows[4],
		brandTaglineArtRows[5],
		brandTaglineArtRows[6],
	}
	for _, art := range artRows {
		found := false
		for _, line := range lines[:logoRows] {
			if strings.Contains(line, strings.TrimRight(art, " ")) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("tagline row %q missing beside the wordmark:\n%s", art, frame)
		}
	}
	for _, line := range lines[:logoRows] {
		if width := ansi.StringWidth(line); width != 109 {
			t.Fatalf("banner row width = %d, want 109: %q", width, line)
		}
	}
	for _, needle := range []string{"TNT CLI v1.2.3", "Send /help for help information."} {
		index := -1
		for i, line := range lines {
			if strings.Contains(line, needle) {
				index = i
				break
			}
		}
		if index < logoRows {
			t.Fatalf("%q should sit below the wordmark:\n%s", needle, frame)
		}
	}
}

// 窄屏放不下艺术字时，够宽就退成字标下方一行普通文字，太窄则整句省略。
func TestBrandBannerTaglineFallsBackToPlainText(t *testing.T) {
	withDefaultEffort(t)
	t191SetLocaleEn(t)
	t.Setenv("NO_COLOR", "1")
	frame80 := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 80})
	if !strings.Contains(ansi.Strip(frame80), brandTaglineText) {
		t.Fatalf("80-column banner missing plain tagline:\n%s", frame80)
	}
	if strings.Contains(ansi.Strip(frame80), brandTaglineArtRows[0]) {
		t.Fatalf("80-column banner should not draw the art tagline:\n%s", frame80)
	}
	if normal := strings.Split(ansi.Strip(frame80), "\n"); len(normal) == 0 {
		t.Fatal("empty banner")
	}
	frame24 := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 24})
	if strings.Contains(ansi.Strip(frame24), brandTaglineText) || strings.Contains(ansi.Strip(frame24), brandTaglineArtRows[0]) {
		t.Fatalf("24-column banner should omit the tagline:\n%s", frame24)
	}
}

// 全称艺术字与字标共用同一网格，流光帧只改颜色不改字形。
func TestBrandBannerTaglineSharesShimmerAnimation(t *testing.T) {
	withDefaultEffort(t)
	t191SetLocaleEn(t)
	t.Setenv("NO_COLOR", "")
	previous := uiColorsEnabled
	uiColorsEnabled = true
	t.Cleanup(func() { uiColorsEnabled = previous })
	noColor := false
	static := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 120, NoColor: &noColor})
	animated := RenderBrandBanner(BrandBannerProps{Version: "1.2.3", Columns: 120, NoColor: &noColor, Frame: 6})
	if ansi.Strip(static) != ansi.Strip(animated) {
		t.Fatal("animation frames should keep identical tagline glyphs")
	}
	if static == animated {
		t.Fatal("animation frame should recolour the tagline")
	}
	plain := ansi.Strip(static)
	if !strings.Contains(plain, brandTaglineArtRows[0]) {
		t.Fatalf("missing tagline art in animated banner:\n%s", plain)
	}
}

func TestBrandBannerInfoLinesStayLeftAlignedUnderAmbiguousWide(t *testing.T) {
	withDefaultEffort(t)
	t191SetLocaleEn(t)
	t.Setenv("NO_COLOR", "1")
	uiutils.SetAmbiguousCharactersWide(true)
	t.Cleanup(func() { uiutils.SetAmbiguousCharactersWide(false) })
	model := &ModelStatus{Name: "deepseek-flash", DefaultCompletionOptions: &ModelThinkingOptions{ReasoningEffort: "default"}}
	frame := RenderBrandBanner(BrandBannerProps{Version: "0.0.1", Columns: 120, Model: model})
	lines := strings.Split(ansi.Strip(frame), "\n")
	for _, needle := range []string{"TNT CLI v0.0.1", "deepseek-flash · default", "Send /help for help information."} {
		found := false
		for _, line := range lines {
			if !strings.Contains(line, needle) {
				continue
			}
			found = true
			if edge := brandTestLeftEdge(line); edge != brandInfoLeftMargin {
				t.Fatalf("ambiguous-wide column for %q = %d, want %d\n%s", needle, edge, brandInfoLeftMargin, frame)
			}
		}
		if !found {
			t.Fatalf("missing banner line %q:\n%s", needle, frame)
		}
	}
}
