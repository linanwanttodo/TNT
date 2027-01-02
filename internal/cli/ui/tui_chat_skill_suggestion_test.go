// 输入框里的 skill: 上下文补全：列表弹出、上下选择、Enter 插入、Esc 关闭，以及斜杠面板里的 skill: 条目。
package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func setupSkillSuggestionTest(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	for name, description := range map[string]string{"demo": "Demo skill", "review": "Review changes"} {
		dir := filepath.Join(root, ".tnt", "skills", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		content := "---\nname: " + name + "\ndescription: " + description + "\n---\n\nBody\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
}

func TestTUIChatSkillSuggestionInsertsContext(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	setupSkillSuggestionTest(t)
	chat := t18Chat("")

	t18Send(chat, "skill:")
	lines := chat.skillSuggestionLines()
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "skill:demo") || !strings.Contains(joined, "skill:review") {
		t.Fatalf("skill list missing entries:\n%s", joined)
	}
	if !strings.Contains(joined, "Demo skill") {
		t.Fatalf("skill list missing description:\n%s", joined)
	}
	if !strings.Contains(joined, "(1/2)") {
		t.Fatalf("skill list missing counter:\n%s", joined)
	}
	if !strings.Contains(chat.View(), "skill:demo") {
		t.Fatalf("skill list not rendered under the input:\n%s", chat.View())
	}

	t18Send(chat, "rev")
	if got := chat.skillSuggestionLines(); len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), "skill:review") ||
		strings.Contains(strings.Join(got, "\n"), "skill:demo") {
		t.Fatalf("filter did not narrow to skill:review: %v", got)
	}
	t18Send(chat, "\r")
	if chat.InputBuffer != "skill:review " {
		t.Fatalf("InputBuffer = %q, want %q", chat.InputBuffer, "skill:review ")
	}
	if chat.showSkillSearch {
		t.Fatal("skill list should close after accepting")
	}
}

func TestTUIChatSkillSuggestionEscClosesAndArrowsSelect(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	setupSkillSuggestionTest(t)
	chat := t18Chat("")

	t18Send(chat, "skill:")
	t18Send(chat, "\x1b[B")
	if chat.selectedSkillIndex != 1 {
		t.Fatalf("selectedSkillIndex = %d, want 1", chat.selectedSkillIndex)
	}
	t18Send(chat, "\x1b")
	if chat.showSkillSearch {
		t.Fatal("Esc should close the skill list")
	}
	if len(chat.skillSuggestionLines()) != 0 {
		t.Fatalf("skill list still rendered after Esc: %v", chat.skillSuggestionLines())
	}
}

func TestTUIChatSkillSuggestionMouseClickInserts(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	setupSkillSuggestionTest(t)
	chat := t18Chat("")

	t18Send(chat, "skill:")
	chat.View()
	items := chat.skillSuggestions()
	if len(items) != 2 {
		t.Fatalf("skill suggestions = %v", items)
	}
	rows := suggestRows(chat)
	if len(rows) != 2 {
		t.Fatalf("suggest rows = %v", rows)
	}
	if !chat.HandleSuggestionHover(rows[1]) || chat.selectedSkillIndex != 1 {
		t.Fatalf("hover did not select row 1: index = %d", chat.selectedSkillIndex)
	}
	chat.ClickRow(rows[1] + 1)
	if chat.InputBuffer != items[1].InsertText+" " {
		t.Fatalf("InputBuffer = %q, want %q", chat.InputBuffer, items[1].InsertText+" ")
	}
}

// suggestRows 返回当前帧里可点击的补全行（0 起行号）。
func suggestRows(chat *TUIChat) []int {
	rows := []int{}
	for row, key := range chat.lastRowMeta {
		if strings.HasPrefix(key, "suggest:") {
			rows = append(rows, row)
		}
	}
	return rows
}

func TestTUIChatSlashPaletteListsSkillEntries(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	setupSkillSuggestionTest(t)
	chat := t18Chat("")
	chat.SlashCommands = []SlashCommandUIItem{{Name: "help", Description: "Help", Category: "system"}}

	chat.InputBuffer = "/skill"
	chat.SlashSelected = 0
	joined := strings.Join(chat.slashPaletteLines(), "\n")
	if !strings.Contains(joined, "skill:demo") || !strings.Contains(joined, "skill:review") {
		t.Fatalf("slash palette missing skill entries:\n%s", joined)
	}

	chat.SlashSelected = 0
	chat.HandleKey("", lo18Key{Return: true})
	if chat.InputBuffer != "skill:demo " {
		t.Fatalf("InputBuffer = %q, want %q", chat.InputBuffer, "skill:demo ")
	}
}

func TestTUIChatSlashPaletteGroupsSkillEntries(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	setupSkillSuggestionTest(t)
	chat := t18Chat("")
	chat.SlashCommands = []SlashCommandUIItem{{Name: "help", Description: "Help", Category: "system"}}

	chat.InputBuffer = "/ski"
	chat.SlashSelected = 0
	joined := strings.Join(chat.slashPaletteLines(), "\n")
	if !strings.Contains(joined, "Skills") || !strings.Contains(joined, "→ skill:demo") {
		t.Fatalf("slash palette missing grouped skill entries:\n%s", joined)
	}
}

func TestTUIChatSkillSuggestionLoadsAgentsSkillsFromHome(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	home := filepath.Join(root, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".agents", "skills", "foo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: foo\ndescription: Agents dir skill\n---\n\nBody\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	chat := t18Chat("")

	t18Send(chat, "skill:")
	joined := strings.Join(chat.skillSuggestionLines(), "\n")
	if !strings.Contains(joined, "skill:foo") || !strings.Contains(joined, "Agents dir skill") {
		t.Fatalf("skill list missing ~/.agents/skills entry:\n%s", joined)
	}
}
