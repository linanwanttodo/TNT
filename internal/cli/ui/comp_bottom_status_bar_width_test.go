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

func TestBottomStatusBarContextAndCache(t *testing.T) {
	t191SetLocaleEn(t)
	origShouldExit := bsbShouldShowExitMessage
	origSetExit := bsbSetExitMessageCallback
	origBranch := bsbGetGitBranch
	origCache := bsbGetLastRequestCacheState
	origGetwd := bsbGetwd
	origHome := bsbUserHomeDir
	t.Cleanup(func() {
		bsbShouldShowExitMessage = origShouldExit
		bsbSetExitMessageCallback = origSetExit
		bsbGetGitBranch = origBranch
		bsbGetLastRequestCacheState = origCache
		bsbGetwd = origGetwd
		bsbUserHomeDir = origHome
	})
	bsbShouldShowExitMessage = func() bool { return false }
	bsbSetExitMessageCallback = func(func()) {}
	branch := "feature/status-bar"
	bsbGetGitBranch = func(now ...int64) *string { return &branch }
	bsbGetLastRequestCacheState = func(scope *string) *cache.LastRequestCacheState { return nil }
	bsbGetwd = func() (string, error) { return "/home/user/All_projects/GithubProjects/tnt-go", nil }
	bsbUserHomeDir = func() (string, error) { return "/home/user", nil }
	tokens, percent, window := 12300, 12.3, 100000
	rate := 0.98
	props := BottomStatusBarProps{
		Model:          &ModelStatus{Name: "deepseek-chat"},
		Columns:        120,
		ContextTokens:  &tokens,
		ContextWindow:  window,
		ContextPercent: &percent,
		CacheHitRate:   &rate,
	}

	t.Run("renders percent with tokens and cache hit rate on the right", func(t *testing.T) {
		bar := NewBottomStatusBar(props)
		frame := bar.Render()
		for _, want := range []string{"ctx 12% 12k/100k", "cache 98%"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q: %q", want, frame)
			}
		}
		if lipgloss.Width(frame) > 120 {
			t.Fatalf("line wider than 120 columns (%d): %q", lipgloss.Width(frame), frame)
		}
	})

	t.Run("keeps the readouts on an 80 column terminal", func(t *testing.T) {
		narrow := props
		narrow.Columns = 80
		frame := NewBottomStatusBar(narrow).Render()
		for _, want := range []string{"ctx 12% 12k/100k", "cache 98%"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("narrow frame missing %q: %q", want, frame)
			}
		}
		if lipgloss.Width(frame) > 80 {
			t.Fatalf("line wider than 80 columns (%d): %q", lipgloss.Width(frame), frame)
		}
	})

	t.Run("shows both readouts before any request", func(t *testing.T) {
		empty := BottomStatusBarProps{Model: &ModelStatus{Name: "deepseek-chat"}, Columns: 120}
		frame := NewBottomStatusBar(empty).Render()
		for _, want := range []string{"ctx 0%", "cache 0%"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q before any request: %q", want, frame)
			}
		}
	})

	t.Run("shows zero cache hit rate when there is no data", func(t *testing.T) {
		noCache := props
		noCache.CacheHitRate = nil
		frame := NewBottomStatusBar(noCache).Render()
		if !strings.Contains(frame, "cache 0%") {
			t.Fatalf("frame missing zero cache readout: %q", frame)
		}
		if !strings.Contains(frame, "ctx 12% 12k/100k") {
			t.Fatalf("frame missing context usage: %q", frame)
		}
	})
}
