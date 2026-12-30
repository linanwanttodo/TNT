// theme/externalTheme 的单元测试，逐条对应 TS 的 externalTheme.test.ts。
//
// 来源：extensions/cli/src/ui/theme/externalTheme.test.ts
package theme

import (
	"os"
	"path/filepath"
	"testing"
)

func themeHome(t *testing.T, files map[string]string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	themesDir := filepath.Join(home, "themes")
	if err := os.MkdirAll(themesDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(themesDir, name), []byte(text), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return home
}

func TestThemeFileChangesNamedTokensAndInheritsRest(t *testing.T) {
	themeHome(t, map[string]string{
		"night.json": `{"accent":"#ff00aa","text":{"primary":"#eeeeee"},"diff":{"addText":"#00ff00"}}`,
	})
	custom := GetTheme("night")
	if custom.Accent != "#ff00aa" || custom.Text.Primary != "#eeeeee" || custom.Diff.AddText != "#00ff00" {
		t.Fatalf("custom = %+v", custom)
	}
	if custom.Text.Secondary != DarkTheme.Text.Secondary {
		t.Fatalf("secondary inherited wrong: %q", custom.Text.Secondary)
	}
	if custom.Diff.AddBackground != DarkTheme.Diff.AddBackground {
		t.Fatalf("addBackground inherited wrong: %q", custom.Diff.AddBackground)
	}
	if custom.Syntax.Keyword != DarkTheme.Syntax.Keyword {
		t.Fatalf("syntax inherited wrong: %q", custom.Syntax.Keyword)
	}
}

func TestThemeFileIgnoresUnusableValue(t *testing.T) {
	themeHome(t, map[string]string{
		"partial.json": `{"accent":"#123456","text":{"primary":42,"secondary":"#abcdef"}}`,
	})
	custom := GetTheme("partial")
	if custom.Accent != "#123456" || custom.Text.Secondary != "#abcdef" {
		t.Fatalf("custom = %+v", custom)
	}
	if custom.Text.Primary != DarkTheme.Text.Primary {
		t.Fatalf("invalid primary overwrote base: %q", custom.Text.Primary)
	}
}

func TestThemeFileInvalidJSONFallsBackToDark(t *testing.T) {
	themeHome(t, map[string]string{"broken.json": "{ not json"})
	if got := GetTheme("broken"); got != DarkTheme {
		t.Fatalf("got %+v", got)
	}
}

func TestThemeFileMissingFallsBackToDark(t *testing.T) {
	themeHome(t, map[string]string{})
	if got := GetTheme("missing"); got != DarkTheme {
		t.Fatalf("got %+v", got)
	}
}

func TestThemeFileNeverChangesBuiltIns(t *testing.T) {
	themeHome(t, map[string]string{"dark.json": `{"accent":"#ff0000"}`})
	if got := GetTheme("dark").Accent; got != DarkTheme.Accent {
		t.Fatalf("built-in accent changed: %q", got)
	}
}

func TestThemeChoiceKeepsFileBackedName(t *testing.T) {
	themeHome(t, map[string]string{"night.json": `{"accent":"#ff00aa"}`})
	if got := ResolveThemeName("night"); got != "night" {
		t.Fatalf("night resolved to %q", got)
	}
	if got := ResolveThemeName("nowhere"); got != "dark" {
		t.Fatalf("nowhere resolved to %q", got)
	}
}
