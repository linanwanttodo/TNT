// /vim 处理器测试（翻译自 vim.test.ts）。
package handlers

import (
	"strings"
	"testing"

	clisession "github.com/linanwanttodo/TNT/internal/cli/session"
)

type settingsWriteCall struct {
	path  string
	key   string
	value string
}

func setupVimTest(t *testing.T) *[]settingsWriteCall {
	t.Helper()
	clisession.ResetEditorModeForTests()
	clisession.SetEditorMode(clisession.EditorModeDefault)
	calls := &[]settingsWriteCall{}
	originalPath := vimUserSettingsPath
	originalWrite := vimWriteSettingsValue
	vimUserSettingsPath = func() string { return "/tmp/settings.json" }
	vimWriteSettingsValue = func(filePath, key string, value any) error {
		text, _ := value.(string)
		*calls = append(*calls, settingsWriteCall{path: filePath, key: key, value: text})
		return nil
	}
	t.Cleanup(func() {
		vimUserSettingsPath = originalPath
		vimWriteSettingsValue = originalWrite
		clisession.ResetEditorModeForTests()
	})
	return calls
}

func TestVimHandler(t *testing.T) {
	t.Run("turns vim keys on with a bare /vim and saves the choice", func(t *testing.T) {
		calls := setupVimTest(t)
		result := HandleVim(nil)
		if got := clisession.GetEditorMode(); got != clisession.EditorModeVim {
			t.Fatalf("mode = %q", got)
		}
		if len(*calls) != 1 || (*calls)[0].path != "/tmp/settings.json" || (*calls)[0].key != "editorMode" || (*calls)[0].value != "vim" {
			t.Fatalf("write calls = %+v", *calls)
		}
		if result.Output == "" {
			t.Fatal("output = empty")
		}
		if !result.LocalOnly {
			t.Fatal("localOnly = false, want true")
		}
	})

	t.Run("toggles back off", func(t *testing.T) {
		calls := setupVimTest(t)
		HandleVim(nil)
		HandleVim(nil)
		if got := clisession.GetEditorMode(); got != clisession.EditorModeDefault {
			t.Fatalf("mode = %q", got)
		}
		last := (*calls)[len(*calls)-1]
		if last.path != "/tmp/settings.json" || last.key != "editorMode" || last.value != "default" {
			t.Fatalf("last write = %+v", last)
		}
	})

	t.Run("takes an explicit on and off", func(t *testing.T) {
		setupVimTest(t)
		HandleVim([]string{"on"})
		if got := clisession.GetEditorMode(); got != clisession.EditorModeVim {
			t.Fatalf("mode = %q", got)
		}
		HandleVim([]string{"off"})
		if got := clisession.GetEditorMode(); got != clisession.EditorModeDefault {
			t.Fatalf("mode = %q", got)
		}
	})

	t.Run("reports an unknown argument without changing the mode", func(t *testing.T) {
		calls := setupVimTest(t)
		result := HandleVim([]string{"maybe"})
		if got := clisession.GetEditorMode(); got != clisession.EditorModeDefault {
			t.Fatalf("mode = %q", got)
		}
		if !strings.Contains(result.Output, "maybe") {
			t.Fatalf("output = %q", result.Output)
		}
		if len(*calls) != 0 {
			t.Fatalf("write calls = %+v, want none", *calls)
		}
	})
}
