// BottomStatusBar 宽度测试：不出现剪贴板粘贴提示，窄终端下不画出超宽行。
//
// 来源：extensions/cli/src/ui/components/BottomStatusBar.width.test.tsx
package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/linanwanttodo/TNT/internal/core/cache"
)

func TestBottomStatusBarWidth(t *testing.T) {
	t191SetLocaleEn(t)
	origShouldExit := bsbShouldShowExitMessage
	origSetExit := bsbSetExitMessageCallback
	origBranch := bsbGetGitBranch
	origCache := bsbGetLastRequestCacheState
	t.Cleanup(func() {
		bsbShouldShowExitMessage = origShouldExit
		bsbSetExitMessageCallback = origSetExit
		bsbGetGitBranch = origBranch
		bsbGetLastRequestCacheState = origCache
	})
	bsbShouldShowExitMessage = func() bool { return false }
	bsbSetExitMessageCallback = func(func()) {}
	branch := "feature/a-long-branch-name"
	bsbGetGitBranch = func(now ...int64) *string { return &branch }
	bsbGetLastRequestCacheState = func(scope *string) *cache.LastRequestCacheState { return nil }

	t.Run("does not add a clipboard paste hint", func(t *testing.T) {
		bar := NewBottomStatusBar(BottomStatusBarProps{
			RemoteURL: "github.com/example/repo",
			Model:     &ModelStatus{Name: "test-model"},
			Columns:   200,
		})
		frame := bar.Render()
		if strings.Contains(frame, "Ctrl+V") || strings.Contains(frame, "粘贴图片") {
			t.Fatalf("status bar should not include a paste hint: %q", frame)
		}
	})

	t.Run("never draws a line wider than a narrow terminal", func(t *testing.T) {
		bar := NewBottomStatusBar(BottomStatusBarProps{
			RemoteURL: "github.com/example/a-very-long-repository-name",
			Model:     &ModelStatus{Name: "a-very-long-model-name-with-a-suffix"},
			Columns:   60,
		})
		for _, line := range strings.Split(bar.Render(), "\n") {
			if lipgloss.Width(line) > 60 {
				t.Fatalf("line wider than 60 columns (%d): %q", lipgloss.Width(line), line)
			}
		}
	})
}
