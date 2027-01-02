// @ 文件建议菜单的按键处理：菜单开着时只吃导航/确认键，退格等按键照常改输入框。
package ui

import (
	"strings"
	"testing"

	cliservices "github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func withFileIndex(t *testing.T, paths ...string) {
	t.Helper()
	previous := cliservices.Services.FileIndex
	files := make([]coreservices.FileItem, 0, len(paths))
	for _, path := range paths {
		display := path
		if idx := strings.LastIndex(path, "/"); idx >= 0 {
			display = path[idx+1:]
		}
		files = append(files, coreservices.FileItem{Path: path, DisplayName: display})
	}
	service := coreservices.NewFileIndexService()
	service.SetCurrentState(coreservices.FileIndexServiceState{Files: files})
	cliservices.Services.FileIndex = service
	t.Cleanup(func() { cliservices.Services.FileIndex = previous })
}

func TestTUIChatFileSuggestionBackspaceRemovesAt(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	withFileIndex(t, "src/main.go", "README.md")

	chat := t18Chat("")
	t18Send(chat, "@")
	if !chat.showFileSearch {
		t.Fatal("typing @ should open the file menu")
	}
	if len(chat.atSuggestions()) == 0 {
		t.Fatal("expected file suggestions for @")
	}
	t18Send(chat, "\x7f")
	if chat.InputBuffer != "" {
		t.Fatalf("backspace did not delete @: InputBuffer = %q", chat.InputBuffer)
	}
	if chat.showFileSearch {
		t.Fatal("file menu stayed open after @ was deleted")
	}
	// 删除后继续输入必须正常进缓冲。
	t18Send(chat, "hi")
	if chat.InputBuffer != "hi" {
		t.Fatalf("input broke after closing the menu: %q", chat.InputBuffer)
	}

	// 过滤一个字再删掉，同样要能回到菜单并删空。
	t18Send(chat, " @re")
	if !chat.showFileSearch || chat.fileSearchFilter != "re" {
		t.Fatalf("file filter = %q, open=%v", chat.fileSearchFilter, chat.showFileSearch)
	}
	for i := 0; i < 3; i++ {
		t18Send(chat, "\x7f")
	}
	if chat.InputBuffer != "hi " || chat.showFileSearch {
		t.Fatalf("after deletes: InputBuffer = %q, open=%v", chat.InputBuffer, chat.showFileSearch)
	}
}

func TestTUIChatFileSuggestionNavigationAndAccept(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	withFileIndex(t, "src/main.go", "README.md")

	chat := t18Chat("")
	t18Send(chat, "@re")
	items := chat.atSuggestions()
	if len(items) == 0 || items[0].Label != "README.md" {
		t.Fatalf("items = %+v", items)
	}
	t18Send(chat, "\t")
	if !strings.Contains(chat.InputBuffer, "@README.md") {
		t.Fatalf("tab did not accept suggestion: %q", chat.InputBuffer)
	}
	if chat.showFileSearch {
		t.Fatalf("menu stayed open after accept: %q", chat.InputBuffer)
	}

	// 上下键在菜单里移动选中项，不移动光标、不吞掉后面的字符。
	chat2 := t18Chat("")
	t18Send(chat2, "@")
	first := chat2.atSuggestions()[0].Label
	t18Send(chat2, "\x1b[B")
	if got := chat2.atSuggestions()[clampInt(chat2.selectedFileIndex, 0, len(chat2.atSuggestions())-1)].Label; got == first {
		// 只有一个候选时上下都回到自身，这里至少验证按键没改到文本。
		if chat2.InputBuffer != "@" {
			t.Fatalf("arrow key changed text: %q", chat2.InputBuffer)
		}
	}
	t18Send(chat2, "x")
	if chat2.InputBuffer != "@x" {
		t.Fatalf("typing after arrow failed: %q", chat2.InputBuffer)
	}
}

func fileSuggestionLabels(items []SuggestionItem) []string {
	labels := make([]string, 0, len(items))
	for _, item := range items {
		labels = append(labels, item.Label)
	}
	return labels
}

func TestTUIChatFileSuggestionWalksDirectories(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	withFileIndex(t, "README.md", "src/main.go", "src/ui/UserInput.tsx", "src/ui/FileSearchUI.tsx")

	chat := t18Chat("")
	t18Send(chat, "@")
	if got := strings.Join(fileSuggestionLabels(chat.atSuggestions()), ","); got != "src/,README.md" {
		t.Fatalf("top level = %q", got)
	}
	// 选中目录：补 `/` 且菜单留在原地，列出这一层的内容。
	t18Send(chat, "\t")
	if chat.InputBuffer != "@src/" || !chat.showFileSearch {
		t.Fatalf("after accepting dir: InputBuffer = %q, open=%v", chat.InputBuffer, chat.showFileSearch)
	}
	if got := strings.Join(fileSuggestionLabels(chat.atSuggestions()), ","); got != "src/ui/,src/main.go" {
		t.Fatalf("src/ = %q", got)
	}
	t18Send(chat, "\t")
	if chat.InputBuffer != "@src/ui/" || !chat.showFileSearch {
		t.Fatalf("after second dir: InputBuffer = %q, open=%v", chat.InputBuffer, chat.showFileSearch)
	}
	if got := strings.Join(fileSuggestionLabels(chat.atSuggestions()), ","); got != "src/ui/FileSearchUI.tsx,src/ui/UserInput.tsx" {
		t.Fatalf("src/ui/ = %q", got)
	}
	// 文件：补全后带空格并关掉菜单。
	t18Send(chat, "\t")
	if chat.InputBuffer != "@src/ui/FileSearchUI.tsx " || chat.showFileSearch {
		t.Fatalf("after file: InputBuffer = %q, open=%v", chat.InputBuffer, chat.showFileSearch)
	}
}

func TestTUIChatFileSuggestionDeletingDirSlashKeepsFolder(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	withFileIndex(t, "README.md", "src/main.go", "src/ui/UserInput.tsx")

	chat := t18Chat("")
	t18Send(chat, "@")
	t18Send(chat, "\t")
	if chat.InputBuffer != "@src/" {
		t.Fatalf("InputBuffer = %q", chat.InputBuffer)
	}
	t18Send(chat, "\x7f")
	if chat.InputBuffer != "@src" {
		t.Fatalf("backspace on dir slash: InputBuffer = %q", chat.InputBuffer)
	}
	// 删掉 `/` 后它就是文件夹本身：候选里 `src/` 排最前，还能继续删。
	items := chat.atSuggestions()
	if len(items) == 0 || items[0].Label != "src/" || !items[0].IsDirectory {
		t.Fatalf("suggestions for @src = %+v", items)
	}
	for i := 0; i < 4; i++ {
		t18Send(chat, "\x7f")
	}
	if chat.InputBuffer != "" || chat.showFileSearch {
		t.Fatalf("after deleting all: InputBuffer = %q, open=%v", chat.InputBuffer, chat.showFileSearch)
	}
}
