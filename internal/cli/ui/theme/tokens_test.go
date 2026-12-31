// theme/tokens 的单元测试，逐条对应 TS 的 tokens.test.ts。
//
// 来源：extensions/cli/src/ui/theme/tokens.test.ts
package theme

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestThemeSystemDefaultDark(t *testing.T) {
	if DefaultTheme != DarkTheme {
		t.Fatal("default theme must be DarkTheme")
	}
	if DefaultTheme.Status.Success != "green" || DefaultTheme.Tool.PendingBackground != "#1c1c1c" ||
		DefaultTheme.Diff.AddBackground != "#163b24" || DefaultTheme.Diff.DelBackground != "#3b1a1e" {
		t.Fatalf("default tokens = %+v", DefaultTheme)
	}
	if DarkTheme.Accent != "#5ac8fa" || DarkTheme.Border.Focus != "#5ac8fa" {
		t.Fatal("default accent/focus mismatch")
	}
}

func TestThemeSystemSyntaxTokens(t *testing.T) {
	if DarkTheme.Syntax.Keyword != "magenta" {
		t.Fatal("dark syntax keyword")
	}
	if TntDarkTheme.Syntax.String != "#48d597" {
		t.Fatal("TNT dark syntax string")
	}
	if TntLightTheme.Syntax.Keyword != "#0d9488" {
		t.Fatal("TNT light syntax keyword")
	}
	if GetTheme("tnt-light").Syntax.Default != "#181818" {
		t.Fatal("TNT light syntax default")
	}
	if GetTheme("tencent-light").Syntax.Default != "#181818" {
		t.Fatal("legacy tencent-light alias must resolve to TNT light")
	}
}

func TestThemeSystemResolvesRegisteredNames(t *testing.T) {
	cases := []struct {
		name string
		want Theme
	}{
		{"dark", DarkTheme},
		{"tnt-dark", TntDarkTheme},
		{"tnt-light", TntLightTheme},
		{"tencent-dark", TntDarkTheme},
		{"tencent-light", TntLightTheme},
		{"light", TntLightTheme},
		{"unknown", DarkTheme},
		{"", DarkTheme},
	}
	for _, tc := range cases {
		if got := GetTheme(tc.name); got != tc.want {
			t.Fatalf("GetTheme(%q) mismatch", tc.name)
		}
	}
}

func TestThemeSystemFlatGuidelines(t *testing.T) {
	all := []Theme{DarkTheme, TntDarkTheme, TntLightTheme}
	for _, theme := range all {
		for _, value := range []string{
			theme.Accent, theme.Tool.SuccessBackground, theme.Tool.ErrorBackground,
			theme.Tool.PendingBackground, theme.Tool.CanceledBackground,
			theme.Diff.AddBackground, theme.Diff.DelBackground,
		} {
			if strings.Contains(value, "gradient") {
				t.Fatalf("gradient colour found: %q", value)
			}
		}
	}
	if TntDarkTheme.Accent != "#2dd4bf" || TntLightTheme.Accent != "#0d9488" {
		t.Fatal("TNT accent mismatch")
	}
	for name, candidate := range Themes {
		if strings.Contains(strings.ToLower(fmt.Sprintf("%+v", candidate)), "#0052d9") {
			t.Fatalf("theme %s still uses the legacy blue", name)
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

func TestThemeSystemClaudePreset(t *testing.T) {
	preset := GetTheme("claude")
	if preset != ClaudeTheme {
		t.Fatal("claude preset mismatch")
	}
	if ResolveThemeName("claude") != "claude" {
		t.Fatal("resolve claude")
	}
	checks := map[string][2]string{
		"claude":        {preset.Claude, "rgb(215,119,87)"},
		"claudeShimmer": {preset.ClaudeShimmer, "rgb(245,149,117)"},
		"permission":    {preset.Permission, "rgb(177,185,249)"},
		"suggestion":    {preset.Suggestion, "rgb(177,185,249)"},
		"text.primary":  {preset.Text.Primary, "rgb(255,255,255)"},
		"text.inverse":  {preset.Text.Inverse, "rgb(0,0,0)"},
		"text.subtle":   {preset.Text.Subtle, "rgb(80,80,80)"},
		"status.ok":     {preset.Status.Success, "rgb(78,186,101)"},
		"status.error":  {preset.Status.Error, "rgb(255,107,128)"},
		"status.warn":   {preset.Status.Warning, "rgb(153,153,153)"},
	}
	for key, pair := range checks {
		if pair[0] != pair[1] {
			t.Fatalf("%s = %q, want %q", key, pair[0], pair[1])
		}
	}
}

func TestThemeSystemDefaultUnchanged(t *testing.T) {
	if DefaultTheme != DarkTheme || GetTheme("") != DarkTheme || GetTheme("dark") != DarkTheme {
		t.Fatal("default theme changed")
	}
	if GetTheme("claude") == DarkTheme {
		t.Fatal("claude must differ from dark")
	}
}
