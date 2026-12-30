// 键盘表与 /help、文档一致性的守卫测试，对应 TS 的 keyBindings.test.ts。
//
// The table `/help` prints and the table a reader finds on the site are the same
// promise, and they were two hand-written lists until now: the reasoning fold,
// the background key and the queue shortcuts answered but were documented
// nowhere, and the site listed keys the composer never bound.
//
// 来源：extensions/cli/src/ui/keyBindings.test.ts
package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// tableKeys 只取 key 单元格：`Ctrl+X` / `Ctrl+R`，一个或多个反引号选项。
func tableKeys(markdown string) []string {
	found := []string{}
	rowPattern := regexp.MustCompile("^\\|\\s*(`[^`|]+`(?:\\s*/\\s*`[^`|]+`)*)\\s*\\|")
	backtickPattern := regexp.MustCompile("`")
	for _, line := range strings.Split(markdown, "\n") {
		match := rowPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		for _, cell := range strings.Split(match[1], "/") {
			found = append(found, strings.TrimSpace(backtickPattern.ReplaceAllString(cell, "")))
		}
	}
	sort.Strings(found)
	return found
}

// repoRoot 是 Go 仓库根目录（internal/cli/ui 向上三级）。
func repoRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "."
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func TestKeyboardTable(t *testing.T) {
	t.Run("has a translated line for every binding", func(t *testing.T) {
		// A floor: an emptied table would satisfy every comparison below.
		if len(KeyBindings) < 15 {
			t.Fatalf("expected at least 15 bindings, got %d", len(KeyBindings))
		}
		for _, binding := range KeyBindings {
			if got := i18n.T(binding.DescriptionKey, nil); got == binding.DescriptionKey {
				t.Fatalf("keys %q: missing translation for %s", binding.Keys, binding.DescriptionKey)
			}
		}
	})

	t.Run("is the same set on both documentation pages", func(t *testing.T) {
		docsRoot := filepath.Join(repoRoot(), "docs")
		expected := append([]string(nil), DocumentedKeys()...)
		sort.Strings(expected)
		pages := []string{
			filepath.Join(docsRoot, "cli", "tui.mdx"),
			filepath.Join(docsRoot, "zh", "cli", "tui.mdx"),
		}
		for _, page := range pages {
			content, err := os.ReadFile(page)
			if err != nil {
				// Go 仓库快照未携带 docs/ 目录（TS 文档在 tnt-ts），缺页时跳过。
				t.Skipf("docs page missing in Go snapshot: %s", page)
			}
			listed := tableKeys(string(content))
			if len(listed) != len(expected) {
				t.Fatalf("%s: got %v want %v", page, listed, expected)
			}
			for i := range listed {
				if listed[i] != expected[i] {
					t.Fatalf("%s: got %v want %v", page, listed, expected)
				}
			}
		}
	})
}
