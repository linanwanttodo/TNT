// BottomStatusBar Ctrl+C 测试：退出提示切换、回调注册、单行元数据与费用行。
//
// 来源：extensions/cli/src/ui/components/BottomStatusBarCtrlC.test.tsx
package components

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/cache"
)

func strPtr(value string) *string { return &value }

func TestBottomStatusBarCtrlCMessage(t *testing.T) {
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
	bsbGetLastRequestCacheState = func(scope *string) *cache.LastRequestCacheState { return nil }

	defaultProps := func() BottomStatusBarProps {
		return BottomStatusBarProps{
			RemoteURL: "github.com/user/repo",
			Model:     &ModelStatus{},
			Columns:   120,
		}
	}

	t.Run("shows repo URL when not in exit message mode", func(t *testing.T) {
		bsbShouldShowExitMessage = func() bool { return false }
		bsbSetExitMessageCallback = func(func()) {}
		bar := NewBottomStatusBar(defaultProps())
		frame := bar.Render()
		if !strings.Contains(frame, "github.com/user/repo") {
			t.Fatalf("frame missing repo url: %q", frame)
		}
		if strings.Contains(frame, "ctrl+c to exit") {
			t.Fatalf("frame should not show exit message: %q", frame)
		}
	})

	t.Run("shows exit message when shouldShowExitMessage returns true", func(t *testing.T) {
		bsbShouldShowExitMessage = func() bool { return true }
		bsbSetExitMessageCallback = func(func()) {}
		bar := NewBottomStatusBar(defaultProps())
		frame := bar.Render()
		if !strings.Contains(frame, "ctrl+c to exit") {
			t.Fatalf("frame missing exit message: %q", frame)
		}
		if strings.Contains(frame, "github.com/user/repo") {
			t.Fatalf("frame should hide repo url: %q", frame)
		}
	})

	t.Run("registers exit message callback on mount", func(t *testing.T) {
		var captured func()
		bsbSetExitMessageCallback = func(callback func()) { captured = callback }
		bsbShouldShowExitMessage = func() bool { return false }
		bar := NewBottomStatusBar(defaultProps())
		if captured == nil {
			t.Fatal("exit message callback was not registered")
		}
		captured()
		if bar.RefreshCount() != 1 {
			t.Fatalf("refresh count = %d, want 1", bar.RefreshCount())
		}
	})

	t.Run("shows workspace, branch, model and thinking depth in one row", func(t *testing.T) {
		bsbShouldShowExitMessage = func() bool { return false }
		bsbSetExitMessageCallback = func(func()) {}
		bsbGetGitBranch = func(now ...int64) *string { return strPtr("feature/status") }
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		bsbGetwd = func() (string, error) { return cwd, nil }
		bsbUserHomeDir = func() (string, error) { return filepath.Dir(cwd), nil }
		bar := NewBottomStatusBar(BottomStatusBarProps{
			Model: &ModelStatus{
				Name:  "deepseek/deepseek-chat",
				Model: "deepseek-chat",
				DefaultCompletionOptions: &ModelThinkingOptions{
					ReasoningEffort: "high",
				},
			},
			Columns: 120,
		})
		frame := bar.Render()
		base := filepath.Base(cwd)
		if !strings.Contains(frame, base) {
			t.Fatalf("frame missing workspace basename %q: %q", base, frame)
		}
		for _, want := range []string{"feature/status", "deepseek/deepseek-chat", "think:high"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q: %q", want, frame)
			}
		}
		if strings.Index(frame, "deepseek/deepseek-chat") >= strings.Index(frame, "think:high") {
			t.Fatalf("model should sit before thinking depth: %q", frame)
		}
		nonEmpty := 0
		for _, line := range strings.Split(frame, "\n") {
			if strings.TrimSpace(line) != "" {
				nonEmpty++
			}
		}
		if nonEmpty != 1 {
			t.Fatalf("expected one non-empty row, got %d: %q", nonEmpty, frame)
		}
	})

	t.Run("keeps the usage figures off the row once the session has spent", func(t *testing.T) {
		bsbShouldShowExitMessage = func() bool { return false }
		bsbSetExitMessageCallback = func(func()) {}
		bsbGetGitBranch = func(now ...int64) *string { return nil }
		bar := NewBottomStatusBar(BottomStatusBarProps{
			RemoteURL: "github.com/user/repo",
			Model:     &ModelStatus{},
			Columns:   120,
		})
		frame := bar.Render()
		if strings.Contains(frame, "80.00%") || strings.Contains(frame, "Cost $1.50") {
			t.Fatalf("status row should not carry usage figures: %q", frame)
		}
	})

	t.Run("keeps workspace metadata on the left and the model on the right", func(t *testing.T) {
		bsbShouldShowExitMessage = func() bool { return false }
		bsbSetExitMessageCallback = func(func()) {}
		bsbGetGitBranch = func(now ...int64) *string { return strPtr("main") }
		bar := NewBottomStatusBar(BottomStatusBarProps{
			Model:   &ModelStatus{Name: "gpt-5", Model: "gpt-5"},
			Columns: 120,
		})
		frame := bar.Render()
		workspaceIndex := strings.Index(frame, "main")
		modelIndex := strings.Index(frame, "gpt-5")
		if workspaceIndex < 0 {
			t.Fatalf("frame missing branch: %q", frame)
		}
		if modelIndex <= workspaceIndex {
			t.Fatalf("model should sit to the right of the workspace metadata: %q", frame)
		}
	})

	t.Run("says how many requests the cost line cannot account for", func(t *testing.T) {
		cases := []struct {
			cost     *float64
			unpriced int
			want     string
		}{
			{floatPtr(1.5), 2, "Cost $1.50 (+2 unpriced)"},
			{floatPtr(0), 1, "Cost $0.0000 (+1 unpriced)"},
			{floatPtr(1.5), 0, "Cost $1.50"},
			{floatPtr(0.0042), 0, "Cost $0.0042"},
			{floatPtr(0), 0, ""},
			{nil, 0, ""},
		}
		for _, tc := range cases {
			if got := CostLineText(tc.cost, tc.unpriced); got != tc.want {
				t.Fatalf("CostLineText(%v, %d) = %q, want %q", tc.cost, tc.unpriced, got, tc.want)
			}
		}
	})

	t.Run("keeps the usage figures off the status row", func(t *testing.T) {
		bsbShouldShowExitMessage = func() bool { return false }
		bsbSetExitMessageCallback = func(func()) {}
		bsbGetGitBranch = func(now ...int64) *string { return nil }
		bar := NewBottomStatusBar(BottomStatusBarProps{
			RemoteURL: "github.com/user/repo",
			Model:     &ModelStatus{Name: "gpt-5", Model: "gpt-5"},
			Columns:   120,
		})
		lines := make([]string, 0)
		for _, line := range strings.Split(bar.Render(), "\n") {
			if strings.TrimSpace(line) != "" {
				lines = append(lines, line)
			}
		}
		for _, line := range lines {
			if strings.Contains(line, "Cost $0.31") || strings.Contains(line, "Context 9%") {
				t.Fatalf("status row should not carry usage: %q", line)
			}
		}
		if len(lines) != 1 {
			t.Fatalf("expected one row, got %d: %q", len(lines), lines)
		}
	})
}

func floatPtr(value float64) *float64 { return &value }
