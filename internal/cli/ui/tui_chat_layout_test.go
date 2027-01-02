// TUIChat 布局测试：顶部 logo 左对齐、输入区贴底且上下两条规则线、单行页脚无边框。
//
// 来源：extensions/cli/src/ui/TUIChat.layout.test.tsx
package ui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatLayoutHeaderAndComposer(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.ShowIntroMessage = true
	chat.Mode = "auto"
	frame := chat.View()
	lines := strings.Split(frame, "\n")
	firstContent := -1
	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			firstContent = i
			break
		}
	}
	composerIndex := -1
	logoIndex := -1
	for i, line := range lines {
		if composerIndex < 0 && strings.Contains(line, "Ask anything") {
			composerIndex = i
		}
		if logoIndex < 0 && (strings.Contains(line, "█") || strings.Contains(line, "░")) {
			logoIndex = i
		}
	}
	if logoIndex < 0 {
		t.Fatalf("frame missing logo: %s", frame)
	}
	if logoIndex != firstContent {
		t.Fatalf("logo index %d != first content %d", logoIndex, firstContent)
	}
	if logoIndex > 2 {
		t.Fatalf("logo too low: %d", logoIndex)
	}
	// 字标与下方三行说明整块贴在左侧：三行首个可见字符都在第 0 列。
	for _, needle := range []string{"TNT CLI v", "Send /help for help information."} {
		index := -1
		for i, line := range lines {
			if strings.Contains(line, needle) {
				index = i
				break
			}
		}
		if index < 0 {
			t.Fatalf("frame missing %q:\n%s", needle, frame)
		}
		if index <= logoIndex {
			t.Fatalf("%q should sit below the wordmark:\n%s", needle, frame)
		}
		if !strings.HasPrefix(lines[index], strings.Repeat(" ", brandInfoLeftMargin)+needle) {
			t.Fatalf("%q should start at column %d: %q", needle, brandInfoLeftMargin, lines[index])
		}
	}
	if composerIndex <= logoIndex+2 {
		t.Fatalf("composer index %d not below logo + 2", composerIndex)
	}
	// 输入区固定在屏幕最底部：框高等于终端行数，最后一行就是页脚。
	if len(lines) != chat.Props.Rows {
		t.Fatalf("frame has %d lines, want terminal height %d", len(lines), chat.Props.Rows)
	}
	if strings.TrimSpace(lines[len(lines)-1]) == "" {
		t.Fatalf("composer should sit at the bottom of the screen: %q", lines[len(lines)-1])
	}

	content := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			content = append(content, line)
		}
	}
	if len(content) < 5 {
		t.Fatalf("frame content too short: %d lines", len(content))
	}
	if strings.Index(frame, "Ask anything") <= 0 {
		t.Fatalf("Ask anything not after position 0")
	}
	composerContentIndex := -1
	for i, line := range content {
		if strings.Contains(line, "Ask anything") {
			composerContentIndex = i
			break
		}
	}
	if strings.Contains(frame, "[Auto]") {
		t.Fatalf("mode badge should not be bracketed: %s", frame)
	}
	rule := regexp.MustCompile(`^─+$`)
	if !rule.MatchString(content[composerContentIndex-1]) {
		t.Fatalf("line above input is not a rule: %q", content[composerContentIndex-1])
	}
	if !rule.MatchString(content[composerContentIndex+1]) {
		t.Fatalf("line below input is not a rule: %q", content[composerContentIndex+1])
	}
	footer := content[composerContentIndex+2]
	if !strings.Contains(footer, "Auto") {
		t.Fatalf("footer missing mode: %q", footer)
	}
	if strings.Contains(frame, "│") {
		t.Fatalf("frame should not have box rails: %s", frame)
	}
	if strings.Contains(footer, "/help") {
		t.Fatalf("footer should not contain /help: %q", footer)
	}
	if strings.Contains(strings.Join(content[composerContentIndex+2:], ""), "/help") {
		t.Fatalf("content after footer should not contain /help")
	}
	if strings.Contains(footer, "▸") || strings.Contains(footer, "TNT CLI v") {
		t.Fatalf("footer contains forbidden marker: %q", footer)
	}
	if content[len(content)-1] != footer {
		t.Fatalf("nothing should follow the footer; last=%q footer=%q", content[len(content)-1], footer)
	}
}
