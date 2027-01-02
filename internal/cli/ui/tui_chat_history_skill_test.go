// 历史回滚遇到 skill: / 文本时不弹补全层、不卡死，头部只显示 History 计数。
package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func setupHistorySkillTest(t *testing.T) {
	t.Helper()
	t18SetLocale(t, i18n.LocaleEn)
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("TNT_INPUT_HISTORY_DIR", root)
	t.Chdir(root)
	content := `[{"text":"skill:demo","timestamp":3},{"text":"/help me","timestamp":2},{"text":"hello there","timestamp":1}]`
	if err := os.WriteFile(filepath.Join(root, "input_history.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTUIChatHistoryRecallSkillTextDoesNotLock(t *testing.T) {
	setupHistorySkillTest(t)
	var submitted []string
	chat := t18Chat("")
	chat.OnSubmit = func(text string) { submitted = append(submitted, text) }

	t18Send(chat, "\x1b[A")
	if chat.InputBuffer != "skill:demo" {
		t.Fatalf("InputBuffer = %q", chat.InputBuffer)
	}
	if chat.showSkillSearch || chat.showFileSearch {
		t.Fatalf("history recall opened completion: skill=%v file=%v", chat.showSkillSearch, chat.showFileSearch)
	}
	frame := chat.View()
	if strings.Contains(frame, "No skills found") {
		t.Fatalf("history recall showed empty skill list:\n%s", frame)
	}
	if !strings.Contains(frame, "History 1/3") || strings.Contains(frame, "── History") {
		t.Fatalf("history header should be plain text:\n%s", frame)
	}

	t18Send(chat, "\x1b[A")
	if chat.InputBuffer != "/help me" {
		t.Fatalf("second up: InputBuffer = %q", chat.InputBuffer)
	}
	if len(chat.slashPaletteLines()) != 0 {
		t.Fatalf("history / line opened slash palette: %v", chat.slashPaletteLines())
	}
	t18Send(chat, "\x1b[B")
	if chat.InputBuffer != "skill:demo" {
		t.Fatalf("down: InputBuffer = %q", chat.InputBuffer)
	}
	t18Send(chat, "\r")
	if len(submitted) != 1 || submitted[0] != "skill:demo" {
		t.Fatalf("submitted = %v", submitted)
	}

	t18Send(chat, "\x1b[A")
	t18Send(chat, "\x1b[A")
	t18Send(chat, "\x1b")
	if chat.historyNavActive {
		t.Fatal("Esc should exit history navigation")
	}
	t18Send(chat, "\x1b[A")
	if chat.InputBuffer != "skill:demo" {
		t.Fatalf("after Esc up: InputBuffer = %q", chat.InputBuffer)
	}
}

func TestTUIChatTypedUnknownSkillIsPlainText(t *testing.T) {
	setupHistorySkillTest(t)
	var submitted []string
	chat := t18Chat("")
	chat.OnSubmit = func(text string) { submitted = append(submitted, text) }

	t18Send(chat, "skill:demo")
	if chat.showSkillSearch {
		t.Fatal("unknown skill should not open skill list")
	}
	if strings.Contains(chat.View(), "No skills found") {
		t.Fatalf("unknown skill showed empty list:\n%s", chat.View())
	}
	t18Send(chat, "\r")
	if len(submitted) != 1 || submitted[0] != "skill:demo" {
		t.Fatalf("submitted = %v", submitted)
	}
}
