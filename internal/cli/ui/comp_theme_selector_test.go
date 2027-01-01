// ThemeSelector 测试：主题列表与提示、上下键预览与 Enter 提交、
// 持久化读写与 themeOfChoice 解析。
// 来源：extensions/cli/src/ui/components/ThemeSelector.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestThemeSelector(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	t.Run("lists theme options with picker hint", func(t *testing.T) {
		selector := NewThemeSelector(ThemeSelectorProps{
			OnPreview: func(string) {},
			OnSelect:  func(string) {},
			OnCancel:  func() {},
			Columns:   80,
		})
		frame := strings.Join(selector.View(), "\n")
		for _, want := range []string{
			"Theme", "Auto (match terminal)", "Dark mode",
			"Dark mode (colorblind-friendly)", "Dark mode (ANSI colors only)",
			"New custom theme", "Enter to select",
		} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("previews on navigation and commits on Enter", func(t *testing.T) {
		var previews []string
		var selections []string
		selector := NewThemeSelector(ThemeSelectorProps{
			OnPreview: func(name string) { previews = append(previews, name) },
			OnSelect:  func(name string) { selections = append(selections, name) },
			OnCancel:  func() {},
			Columns:   80,
		})
		selector.HandleDown()
		selector.HandleDown()
		hasPreview := func(target string) bool {
			for _, item := range previews {
				if item == target {
					return true
				}
			}
			return false
		}
		if !hasPreview("dark") || !hasPreview("light") {
			t.Fatalf("previews = %v, want dark and light", previews)
		}
		selectedSymbol, _ := c192ThemeSymbols()
		lightSelected := false
		for _, line := range selector.View() {
			if strings.Contains(line, selectedSymbol) && strings.Contains(line, "Light mode") {
				lightSelected = true
			}
		}
		if !lightSelected {
			t.Fatalf("Light mode row should be marked selected: %v", selector.View())
		}
		selector.HandleConfirm()
		if len(selections) != 1 || selections[0] != "light" {
			t.Fatalf("selections = %v, want [light]", selections)
		}
	})
}

func TestPersistThemeChoiceAndRead(t *testing.T) {
	originalWrite := c192WriteThemeValue
	originalRead := c192ReadThemeSetting
	t.Cleanup(func() {
		c192WriteThemeValue = originalWrite
		c192ReadThemeSetting = originalRead
	})

	var writtenFile string
	var writtenKey string
	var writtenValue any
	c192WriteThemeValue = func(themeName string) error {
		writtenFile = c192ThemeSettingsPath()
		writtenKey = "ui.theme"
		writtenValue = themeName
		return nil
	}
	PersistThemeChoice("dark-daltonized")
	if writtenKey != "ui.theme" || writtenValue != "dark-daltonized" || writtenFile == "" {
		t.Fatalf("write = %q %q %v", writtenFile, writtenKey, writtenValue)
	}

	c192ReadThemeSetting = func() (string, bool) { return "", false }
	if got := ReadPersistedTheme(); got != "" {
		t.Fatalf("ReadPersistedTheme = %q, want empty", got)
	}
}

func TestThemeOfChoice(t *testing.T) {
	if ThemeOfChoice("dark-daltonized", c192BoolPtr(true)) != GetTheme("dark-daltonized") {
		t.Fatalf("named choice mismatch")
	}
	if ThemeOfChoice("light-ansi", c192BoolPtr(true)) != GetTheme("light-ansi") {
		t.Fatalf("light-ansi mismatch")
	}
	if ThemeOfChoice("dark-colorblind", c192BoolPtr(true)) != GetTheme("dark-daltonized") {
		t.Fatalf("legacy alias mismatch")
	}
	if ThemeOfChoice("dark", c192BoolPtr(false)) != GetTheme("dark") {
		t.Fatalf("dark mismatch")
	}
	if ThemeOfChoice("auto", c192BoolPtr(false)) != GetTheme("light") {
		t.Fatalf("auto light mismatch")
	}
	if ThemeOfChoice("auto", c192BoolPtr(true)) != GetTheme("dark") {
		t.Fatalf("auto dark mismatch")
	}
	if ThemeOfChoice("auto", nil) != GetTheme("dark") {
		t.Fatalf("auto default mismatch")
	}
}

func TestThemeSelectorOptionOrderMatchesClaudeCode(t *testing.T) {
	want := []string{
		"auto", "dark", "light", "dark-colorblind", "light-colorblind",
		"dark-ansi", "light-ansi", "__custom__",
	}
	options := c192ThemeOptions()
	if len(options) != len(want) {
		t.Fatalf("options = %d, want %d", len(options), len(want))
	}
	for i, id := range want {
		if options[i].ID != id {
			t.Fatalf("option %d = %q, want %q", i, options[i].ID, id)
		}
	}
}

func TestThemeSelectorPreviewUsesHighlightedTheme(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })
	previousColors := uiColorsEnabled
	uiColorsEnabled = true
	t.Cleanup(func() { uiColorsEnabled = previousColors })

	selector := NewThemeSelector(ThemeSelectorProps{Columns: 80})
	for range 4 {
		selector.HandleDown()
	}
	frame := strings.Join(selector.View(), "\n")
	// 高亮浅色色盲主题时，预览 diff 用该主题的新增行底色。
	if !strings.Contains(frame, "245;232;213") {
		t.Fatalf("preview diff did not use highlighted theme colours:\n%q", frame)
	}
	// 列表文字取已生效主题的前景色，不在深色终端上变成浅色主题的深色字。
	if strings.Contains(frame, "38;2;24;24;24mLight mode (colorblind-friendly)") {
		t.Fatalf("list text used the light preview theme primary colour:\n%q", frame)
	}
	if !strings.Contains(frame, "Light mode (colorblind-friendly)") {
		t.Fatalf("selected option missing from list:\n%q", frame)
	}
}
