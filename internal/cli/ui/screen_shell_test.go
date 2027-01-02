// 共享屏幕外壳覆盖测试：每个导航屏幕都必须套用 ScreenShell（圆角框 + 标题行 + 底部提示）。
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func shellInnerLines(frame string) []string {
	lines := strings.Split(frame, "\n")
	inner := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "│") {
			continue
		}
		trimmed = strings.TrimPrefix(trimmed, "│")
		if idx := strings.Index(trimmed, "│"); idx >= 0 {
			trimmed = trimmed[:idx]
		}
		inner = append(inner, strings.TrimSpace(trimmed))
	}
	return inner
}

func TestAllNavigationScreensUseSharedShell(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	checked := 0
	for id := range screens.ScreenRenderers {
		checked++
		chat := t18Chat("")
		chat.DiffContent = "diff --git a/x b/x\n+hello"
		chat.ChatHistory = nil
		chat.OpenScreen(string(id))
		if !chat.ActiveScreen() {
			t.Fatalf("screen %q did not open", id)
		}
		frame := chat.View()
		if !strings.Contains(frame, "╭") || !strings.Contains(frame, "╰") {
			t.Fatalf("screen %q missing rounded frame:\n%s", id, frame)
		}
		inner := shellInnerLines(frame)
		if len(inner) < 3 {
			t.Fatalf("screen %q has too few inner rows:\n%s", id, frame)
		}
		// 第一行是标题，最后一行是底部提示。
		if inner[0] == "" {
			t.Fatalf("screen %q missing title row:\n%s", id, frame)
		}
		last := inner[len(inner)-1]
		if last == "" {
			t.Fatalf("screen %q missing footer hint:\n%s", id, frame)
		}
	}
	if checked < 15 {
		t.Fatalf("expected at least 15 screen renderers, got %d", checked)
	}
}

func TestReportScreenUsesSharedShell(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.OpenReport("Status", "Model  gpt-4.1\nSession  abc\nEsc closes")
	frame := chat.View()
	for _, want := range []string{"╭", "╰", "Status", "Model", "Esc close"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("report frame missing %q:\n%s", want, frame)
		}
	}
	chat.HandleKey("", lo18Key{Escape: true})
	if chat.ActiveScreen() {
		t.Fatalf("escape did not close report screen")
	}
}

func TestScreenShellFillsTerminalHeightAndScrolls(t *testing.T) {
	t.Setenv("COLUMNS", "80")
	t.Setenv("LINES", "20")
	body := make([]string, 40)
	for i := range body {
		body[i] = "body-row-" + itoa(i)
	}
	frame := RenderScreenShell(ScreenShellProps{Title: "Demo", Body: body, Footer: "esc close"})
	lines := strings.Split(strings.Join(frame, "\n"), "\n")
	if len(lines) != 20 {
		t.Fatalf("shell lines = %d, want 20", len(lines))
	}
	scrolled := RenderScreenShell(ScreenShellProps{Title: "Demo", Body: body, Footer: "esc close", Scroll: 20})
	joined := strings.Join(scrolled, "\n")
	if strings.Contains(joined, body[0]) || !strings.Contains(joined, body[20]) {
		t.Fatalf("scroll did not move the window:\n%s", joined)
	}
}
