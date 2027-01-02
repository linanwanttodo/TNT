// 正文中 `/` 的内联引用候选：只列技能与插件，选中插入短引用，匹配不到时面板立即消失。
package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func setupPluginReferenceTest(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", filepath.Join(root, "plugins"))
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(root, "none"))
	pluginDir := filepath.Join(root, "plugins", "cache", "market", "acme", "1.0.0")
	if err := os.MkdirAll(filepath.Join(pluginDir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"acme","description":"Acme plugin"}`
	if err := os.WriteFile(filepath.Join(pluginDir, ".claude-plugin", "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTUIChatInlineSlashListsSkillsAndPlugins(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	setupSkillSuggestionTest(t)
	setupPluginReferenceTest(t)
	chat := t18Chat("")
	chat.SlashCommands = []SlashCommandUIItem{
		{Name: "theme", Description: "Theme", Category: "system"},
		{Name: "skills", Description: "Skills", Category: "system"},
		{Name: "plugins", Description: "Plugins", Category: "system"},
	}

	t18Send(chat, "explain this /")
	joined := strings.Join(chat.skillSuggestionLines(), "\n")
	if !strings.Contains(joined, "skill:demo") || !strings.Contains(joined, "plugin:acme") {
		t.Fatalf("inline slash candidates missing skill/plugin:\n%s", joined)
	}
	if strings.Contains(joined, "/theme") {
		t.Fatalf("inline slash candidates should not list commands:\n%s", joined)
	}
	t18Send(chat, "\r")
	if chat.InputBuffer != "explain this skill:demo " {
		t.Fatalf("InputBuffer = %q", chat.InputBuffer)
	}

	// `/` 后接的文字匹配不到任何技能或插件时，候选必须立刻收起，按键照常进入输入框。
	t18Send(chat, "zzz")
	if chat.showSkillSearch {
		t.Fatalf("candidates should close when nothing matches: %v", chat.skillSuggestionLines())
	}
	if !strings.Contains(chat.InputBuffer, "zzz") {
		t.Fatalf("typed text was swallowed: %q", chat.InputBuffer)
	}
}

func TestTUIChatSlashPaletteGroupsCommandsWithInlineEntries(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	setupSkillSuggestionTest(t)
	setupPluginReferenceTest(t)
	chat := t18Chat("")
	chat.SlashCommands = []SlashCommandUIItem{
		{Name: "theme", Description: "Theme", Category: "system"},
		{Name: "skills", Description: "Skills", Category: "system"},
		{Name: "plugins", Description: "Plugins", Category: "system"},
	}

	chat.InputBuffer = "/skil"
	lines := strings.Join(chat.slashPaletteLines(), "\n")
	skillsHeader := strings.Index(lines, "Skills")
	commandRow := strings.Index(lines, "/skills")
	entryRow := strings.Index(lines, "skill:demo")
	if skillsHeader < 0 || commandRow < 0 || entryRow < 0 || commandRow > entryRow {
		t.Fatalf("skills group should list /skills before inline entries: header=%d cmd=%d entry=%d\n%q", skillsHeader, commandRow, entryRow, lines)
	}

	chat.InputBuffer = "/plu"
	lines = strings.Join(chat.slashPaletteLines(), "\n")
	pluginsHeader := strings.Index(lines, "Plugins")
	commandRow = strings.Index(lines, "/plugins")
	entryRow = strings.Index(lines, "plugin:acme")
	if pluginsHeader < 0 || commandRow < 0 || entryRow < 0 || commandRow > entryRow {
		t.Fatalf("plugins group should list /plugins before inline entries:\n%s", lines)
	}
}
