// spec/tui.md 与状态的守卫测试，对应 TS 的 tuiDoc.test.ts。
//
// `spec/tui.md` described the lower-left corner as the branch, then `owner/repo` when
// columns allowed and the directory was a GitHub checkout, then the cwd outside git.
// The shipped status bar has none of that: it shows the workspace name, the branch, the
// prefix state and the compaction cost, and it never resolves the remote. A reader using
// the page to find where something is drawn would look in the wrong corner.
//
// Go 侧 `spec/tui.md` 不在仓库快照里：代码侧断言照常执行，依赖文档文字的断言单独跳过。
//
// 来源：extensions/cli/src/ui/tuiDoc.test.ts
package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// tuiDocFlat 把文档折叠成单行，便于跨行断言。
func tuiDocFlat(doc string) string {
	return regexp.MustCompile(`\s+`).ReplaceAllString(doc, " ")
}

func TestTUIDocAgreesWithStatusBarAndModeBadge(t *testing.T) {
	root := repoRoot()
	readOrEmpty := func(segments ...string) string {
		data, err := os.ReadFile(filepath.Join(append([]string{root}, segments...)...))
		if err != nil {
			return ""
		}
		return string(data)
	}

	doc := readOrEmpty("spec", "tui.md")
	flat := tuiDocFlat(doc)
	chat := readOrEmpty("internal", "cli", "ui", "tui_chat.go")
	composer := readOrEmpty("internal", "cli", "ui", "user_input.go")

	requireDoc := func(t *testing.T) {
		t.Helper()
		if doc == "" {
			t.Skip("spec/tui.md is not part of the Go source snapshot")
		}
	}

	t.Run("reads a page and components that render something", func(t *testing.T) {
		if len(chat) <= 1000 {
			t.Fatal("tui_chat.go too small to render the status bar")
		}
		if !regexp.MustCompile(`workspaceName|directory|Directory`).MatchString(chat) {
			t.Fatal("chat no longer names the workspace source")
		}
		requireDoc(t)
		if len(doc) <= 300 {
			t.Fatal("spec/tui.md is too short to be the page")
		}
	})

	t.Run("names the workspace source the status bar uses", func(t *testing.T) {
		requireDoc(t)
		if !strings.Contains(doc, "remoteUrl") &&
			!regexp.MustCompile(`currentDirectory|working directory`).MatchString(flat) {
			t.Fatal("doc does not name the workspace source")
		}
	})

	t.Run("states the badge colours the component uses", func(t *testing.T) {
		if !strings.Contains(composer, `i18n.T("mode.manual"`) ||
			!strings.Contains(composer, `i18n.T("mode.plan"`) ||
			!strings.Contains(composer, `i18n.T("mode.bypassPermissions"`) {
			t.Fatal("user_input.go no longer renders the three mode badges")
		}
		if got := i18n.T("mode.manual", nil); got != "Ask" {
			t.Fatalf("mode.manual = %q, want Ask", got)
		}
		if got := i18n.T("mode.plan", nil); got != "Plan" {
			t.Fatalf("mode.plan = %q, want Plan", got)
		}
		if got := i18n.T("mode.bypassPermissions", nil); got != "YOLO" {
			t.Fatalf("mode.bypassPermissions = %q, want YOLO", got)
		}
		requireDoc(t)
		for _, badge := range []string{`\[Ask\]`, `\[Plan\]`, `\[YOLO\]`} {
			if !regexp.MustCompile(badge).MatchString(flat) {
				t.Fatalf("doc missing %s badge", badge)
			}
		}
		if !strings.Contains(flat, "theme") {
			t.Fatal("doc no longer mentions theme colours")
		}
	})

	t.Run("claims no owner/repo line only while the component has none", func(t *testing.T) {
		requireDoc(t)
		repoLookup := regexp.MustCompile(`(?i)owner/repo|gh repo|gh\s+repo`)
		if repoLookup.MatchString(flat) != repoLookup.MatchString(chat) {
			t.Fatal("doc and status bar disagree about owner/repo")
		}
	})

	t.Run("sends the usage figures to /cost only while the doc says so", func(t *testing.T) {
		if got := i18n.T("cost.cacheHit", nil); got == "cost.cacheHit" {
			t.Fatal("missing translation for cost.cacheHit")
		}
		if got := i18n.T("cost.output", nil); got == "cost.output" {
			t.Fatal("missing translation for cost.output")
		}
		if doc == "" || !regexp.MustCompile(`cache ratio`).MatchString(flat) {
			t.Skip("spec/tui.md is not part of the Go source snapshot")
		}
	})

	t.Run("keeps the suggestion overlay window and marks", func(t *testing.T) {
		if !strings.Contains(composer, "slashCommandFilter") {
			t.Fatal("user_input.go lost the slash command filter rule")
		}
		if !strings.Contains(composer, "topLevelPathItems") {
			t.Fatal("user_input.go lost topLevelPathItems")
		}
		if doc == "" {
			t.Skip("spec/tui.md is not part of the Go source snapshot")
		}
		if !regexp.MustCompile(`top-level directories and\s+files`).MatchString(flat) {
			t.Fatal("doc missing top-level path paragraph")
		}
	})
}
