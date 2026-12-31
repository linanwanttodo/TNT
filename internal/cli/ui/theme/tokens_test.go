// theme/tokens 的单元测试，调色板断言取自 Claude Code 的 theme.ts。
//
// 来源：claude-code/src/utils/theme.ts
package theme

import (
	"reflect"
	"testing"
)

func TestThemeSystemDefaultDark(t *testing.T) {
	if DefaultTheme != DarkTheme {
		t.Fatal("default theme must be DarkTheme")
	}
	if DarkTheme.Text.Primary != "rgb(255,255,255)" || DarkTheme.Text.Subtle != "rgb(80,80,80)" {
		t.Fatalf("dark text = %+v", DarkTheme.Text)
	}
	if DarkTheme.Status.Success != "rgb(78,186,101)" || DarkTheme.Status.Error != "rgb(255,107,128)" ||
		DarkTheme.Status.Warning != "rgb(255,193,7)" {
		t.Fatalf("dark status = %+v", DarkTheme.Status)
	}
	if DarkTheme.Tool.PendingBackground != "rgb(65, 60, 65)" || DarkTheme.Diff.AddBackground != "rgb(34,92,43)" ||
		DarkTheme.Diff.DelBackground != "rgb(122,41,54)" {
		t.Fatalf("dark tool/diff = %+v %+v", DarkTheme.Tool, DarkTheme.Diff)
	}
	if DarkTheme.Accent != "rgb(215,119,87)" || DarkTheme.Border.Focus != "rgb(177,185,249)" {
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
		{"light-daltonized", LightDaltonizedTheme},
		{"dark-daltonized", DarkDaltonizedTheme},
		{"light-ansi", LightAnsiTheme},
		{"dark-ansi", DarkAnsiTheme},
		{"tencent-dark", DarkTheme},
		{"tencent-light", LightTheme},
		{"claude", DarkTheme},
		{"colorblind", DarkDaltonizedTheme},
		{"dark-colorblind", DarkDaltonizedTheme},
		{"light-colorblind", LightDaltonizedTheme},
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
	if _, ok := Themes["tencent-dark"]; ok {
		t.Fatal("tencent-dark must not remain a built-in theme")
	}
	if _, ok := Themes["claude"]; ok {
		t.Fatal("claude must not remain a built-in theme")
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

func TestThemeSystemClaudePalette(t *testing.T) {
	checks := map[string]struct {
		got  string
		want string
	}{
		"dark.claude":           {DarkTheme.Claude, "rgb(215,119,87)"},
		"dark.claudeShimmer":    {DarkTheme.ClaudeShimmer, "rgb(235,159,127)"},
		"dark.permission":       {DarkTheme.Permission, "rgb(177,185,249)"},
		"dark.suggestion":       {DarkTheme.Suggestion, "rgb(177,185,249)"},
		"dark.text.primary":     {DarkTheme.Text.Primary, "rgb(255,255,255)"},
		"dark.text.inverse":     {DarkTheme.Text.Inverse, "rgb(0,0,0)"},
		"dark.text.subtle":      {DarkTheme.Text.Subtle, "rgb(80,80,80)"},
		"dark.border.default":   {DarkTheme.Border.Default, "rgb(136,136,136)"},
		"dark.background":       {DarkTheme.Background.Composer, "rgb(55, 55, 55)"},
		"light.text.primary":    {LightTheme.Text.Primary, "rgb(0,0,0)"},
		"light.claude":          {LightTheme.Claude, "rgb(215,119,87)"},
		"light.claudeShimmer":   {LightTheme.ClaudeShimmer, "rgb(245,149,117)"},
		"light.permission":      {LightTheme.Permission, "rgb(87,105,247)"},
		"light.success":         {LightTheme.Status.Success, "rgb(44,122,57)"},
		"light.diffAddBg":       {LightTheme.Diff.AddBackground, "rgb(105,219,124)"},
		"light.diffDelBg":       {LightTheme.Diff.DelBackground, "rgb(255,168,180)"},
		"lightDalton.success":   {LightDaltonizedTheme.Status.Success, "rgb(0,102,153)"},
		"lightDalton.diffAdd":   {LightDaltonizedTheme.Diff.AddBackground, "rgb(153,204,255)"},
		"lightDalton.claude":    {LightDaltonizedTheme.Claude, "rgb(255,153,51)"},
		"darkDalton.diffAdd":    {DarkDaltonizedTheme.Diff.AddBackground, "rgb(0,68,102)"},
		"darkDalton.permission": {DarkDaltonizedTheme.Permission, "rgb(153,204,255)"},
		"darkAnsi.claude":       {DarkAnsiTheme.Claude, "redBright"},
		"darkAnsi.text":         {DarkAnsiTheme.Text.Primary, "whiteBright"},
		"lightAnsi.claude":      {LightAnsiTheme.Claude, "redBright"},
		"lightAnsi.permission":  {LightAnsiTheme.Permission, "blue"},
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
