// theme/tokens 的单元测试：调色板断言与 TS 的 theme/presets.ts 一致。
//
// 来源：extensions/cli/src/ui/theme/tokens.test.ts
package theme

import (
	"reflect"
	"testing"
)

func TestThemeSystemDefaultDark(t *testing.T) {
	if DefaultTheme != DarkTheme {
		t.Fatal("default theme must be DarkTheme")
	}
	if DarkTheme.Text.Primary != "white" || DarkTheme.Text.Subtle != "gray" {
		t.Fatalf("dark text = %+v", DarkTheme.Text)
	}
	if DarkTheme.Status.Success != "green" || DarkTheme.Status.Error != "red" ||
		DarkTheme.Status.Warning != "gray" {
		t.Fatalf("dark status = %+v", DarkTheme.Status)
	}
	if DarkTheme.Tool.PendingBackground != "#1c1c1c" || DarkTheme.Diff.AddBackground != "#163b24" ||
		DarkTheme.Diff.DelBackground != "#3b1a1e" {
		t.Fatalf("dark tool/diff = %+v %+v", DarkTheme.Tool, DarkTheme.Diff)
	}
	if DarkTheme.Accent != "#5ac8fa" || DarkTheme.Border.Focus != "#5ac8fa" {
		t.Fatal("dark accent/focus mismatch")
	}
}

func TestThemeSystemResolvesRegisteredNames(t *testing.T) {
	cases := []struct {
		name string
		want Theme
	}{
		{"dark", DarkTheme},
		{"light", LightTheme},
		{"dark-colorblind", DarkColorblindTheme},
		{"light-colorblind", LightColorblindTheme},
		{"dark-ansi", DarkAnsiTheme},
		{"light-ansi", LightAnsiTheme},
		{"tencent-dark", TencentDarkTheme},
		{"tencent-light", TencentLightTheme},
		{"claude", ClaudeTheme},
		{"dark-daltonized", DarkColorblindTheme},
		{"light-daltonized", LightColorblindTheme},
		{"colorblind", DarkColorblindTheme},
		{"unknown", DarkTheme},
		{"", DarkTheme},
	}
	for _, tc := range cases {
		if got := GetTheme(tc.name); got != tc.want {
			t.Fatalf("GetTheme(%q) mismatch", tc.name)
		}
	}
	if len(Themes) != len(ThemeNames) {
		t.Fatalf("Themes has %d entries, want %d", len(Themes), len(ThemeNames))
	}
	for _, name := range ThemeNames {
		if _, ok := Themes[name]; !ok {
			t.Fatalf("missing built-in theme %q", name)
		}
	}
}

func TestThemeSystemSameShape(t *testing.T) {
	themeType := reflect.TypeOf(DarkTheme)
	for name, candidate := range Themes {
		if reflect.TypeOf(candidate) != themeType {
			t.Fatalf("theme %s drifted from DarkTheme", name)
		}
	}
	for name, candidate := range Themes {
		if GetTheme(name) != candidate {
			t.Fatalf("GetTheme(%q) does not resolve to its own object", name)
		}
	}
}

func TestThemeSystemTokenValues(t *testing.T) {
	checks := map[string]struct {
		got  string
		want string
	}{
		"dark.claude":             {DarkTheme.Claude, "#5ac8fa"},
		"dark.claudeShimmer":      {DarkTheme.ClaudeShimmer, "#8ad9fb"},
		"dark.permission":         {DarkTheme.Permission, "#5ac8fa"},
		"dark.suggestion":         {DarkTheme.Suggestion, "#5ac8fa"},
		"dark.text.primary":       {DarkTheme.Text.Primary, "white"},
		"dark.text.inverse":       {DarkTheme.Text.Inverse, "black"},
		"dark.text.subtle":        {DarkTheme.Text.Subtle, "gray"},
		"dark.border.default":     {DarkTheme.Border.Default, "gray"},
		"dark.background":         {DarkTheme.Background.Composer, "#444444"},
		"light.text.primary":      {LightTheme.Text.Primary, "#181818"},
		"light.claude":            {LightTheme.Claude, "#0052d9"},
		"light.claudeShimmer":     {LightTheme.ClaudeShimmer, "#366ef4"},
		"light.permission":        {LightTheme.Permission, "#0052d9"},
		"light.success":           {LightTheme.Status.Success, "#2ba471"},
		"light.diffAddBg":         {LightTheme.Diff.AddBackground, "#e8f8f2"},
		"light.diffDelBg":         {LightTheme.Diff.DelBackground, "#feecee"},
		"tencentDark.accent":      {TencentDarkTheme.Accent, "#0052d9"},
		"claude.accent":           {ClaudeTheme.Accent, "rgb(215,119,87)"},
		"darkColorblind.diffAdd":  {DarkColorblindTheme.Diff.AddBackground, "#3d2b14"},
		"lightColorblind.diffAdd": {LightColorblindTheme.Diff.AddBackground, "#f5e8d5"},
		"darkAnsi.claude":         {DarkAnsiTheme.Claude, "cyan"},
		"darkAnsi.text":           {DarkAnsiTheme.Text.Primary, "white"},
		"lightAnsi.claude":        {LightAnsiTheme.Claude, "blue"},
		"lightAnsi.permission":    {LightAnsiTheme.Permission, "blue"},
	}
	for key, pair := range checks {
		if pair.got != pair.want {
			t.Fatalf("%s = %q, want %q", key, pair.got, pair.want)
		}
	}
}

func TestThemeSystemDefaultUnchanged(t *testing.T) {
	if DefaultTheme != DarkTheme || GetTheme("") != DarkTheme || GetTheme("dark") != DarkTheme {
		t.Fatal("default theme changed")
	}
	if GetTheme("light") == DarkTheme {
		t.Fatal("light must differ from dark")
	}
}
