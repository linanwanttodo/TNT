package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
)

func TestBrandWordmarkAnimation(t *testing.T) {
	th := tuiTheme()
	static := renderBrandWordmark(brandLargeLogoRows, 0, true, th)
	if len(static) != len(brandLargeLogoRows)+2 {
		t.Fatalf("wordmark rows = %d, want %d", len(static), len(brandLargeLogoRows)+2)
	}
	for _, line := range static {
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "  ") {
			t.Fatalf("wordmark should keep a 2-column left margin: %q", line)
		}
	}

	// 流光带随帧向右下方移动，并提亮带内字形。
	pos := brandShimmerPosition(6, 40, len(brandLargeLogoRows))
	if pos < 0 || brandShimmerPosition(BrandAnimationFrames, 40, len(brandLargeLogoRows)) != -1 {
		t.Fatal("shimmer band should exist during animation and be off in the static frame")
	}
	base := [3]int{100, 150, 220}
	if got := brandGlyphColor(base, 0, pos, pos); got == base {
		t.Fatal("shimmer band should brighten glyphs on its diagonal")
	}
	if got := brandGlyphColor(base, 0, 0, pos+20); got != base {
		t.Fatal("cells away from the band should keep the base gradient colour")
	}

	// 竖向渐变：浅蓝到深蓝。
	light, deep := brandGradientColors(th)
	if light == deep {
		t.Fatal("wordmark should use a light-to-deep blue gradient")
	}

	// 浅色与深色主题的描边方块取不同主题 token。
	if brandShadowColor(theme.DarkTheme) == brandShadowColor(theme.LightTheme) {
		t.Fatal("wordmark outline should follow the light/dark theme")
	}
	if !brandThemeIsLight(theme.LightTheme) || brandThemeIsLight(theme.DarkTheme) {
		t.Fatal("theme lightness detection is wrong")
	}
}

func TestBrandAnimationLoops(t *testing.T) {
	chat := &TUIChat{bannerFrame: 1}
	for frame := 2; frame < BrandAnimationFrames; frame++ {
		if !chat.advanceBannerFrame() {
			t.Fatalf("animation stopped early at frame %d", frame)
		}
	}
	if !chat.advanceBannerFrame() {
		t.Fatal("animation should loop after the last frame")
	}
	if chat.bannerFrame != 1 {
		t.Fatalf("bannerFrame = %d, want restart frame 1", chat.bannerFrame)
	}
	if (&TUIChat{}).advanceBannerFrame() {
		t.Fatal("static banner should not advance")
	}
}

func TestBrandAnimationDisabledOutsideTTY(t *testing.T) {
	if bannerAnimationAllowed() {
		t.Fatal("banner animation must stay off when stdout is not a TTY")
	}
}
