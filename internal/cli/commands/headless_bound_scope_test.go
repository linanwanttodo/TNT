// 回合的墙钟只属于无头运行：TUI 里有人类在读、审批或编辑，`tnt serve` 靠
// 不活跃关停保活，在这两处武装截止时间会无缘无故切断一轮。
// 因此这个约束用“在哪里武装”来守卫：`ArmTimeout` 只能在一个文件里调用，
// 也就是无头命令 chat.go；扫描同时证明它读到了定义与调用点。
//
// 来源：extensions/cli/src/commands/headless_bound_scope.test.ts
package commands

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// headlessBoundDefinition 是定义 ArmTimeout 的文件；它自身的声明不算调用点。
const headlessBoundDefinition = "commands/headless_timeout.go"

var armTimeoutCallPattern = regexp.MustCompile(`ArmTimeout\(`)

// cliSourcesUnder 列出 internal/cli 下所有生产源码（相对 internal/cli 的斜杠路径）。
func cliSourcesUnder(t *testing.T, root string) []string {
	t.Helper()
	found := []string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			name := info.Name()
			if name == ".git" || name == "node_modules" || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		found = append(found, strings.TrimPrefix(filepath.ToSlash(relative), "./"))
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	sort.Strings(found)
	return found
}

func armedBoundCallSites(t *testing.T, root string) []string {
	t.Helper()
	sites := []string{}
	for _, relative := range cliSourcesUnder(t, root) {
		if relative == headlessBoundDefinition {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
		if err != nil {
			continue
		}
		if armTimeoutCallPattern.Match(raw) {
			sites = append(sites, relative)
		}
	}
	return sites
}

func TestHeadlessBoundScope(t *testing.T) {
	cliRoot := filepath.Join("..")

	t.Run("arms the bound in the headless command and nowhere else", func(t *testing.T) {
		sites := armedBoundCallSites(t, cliRoot)
		if strings.Join(sites, ",") != "commands/chat.go" {
			t.Errorf("ArmTimeout call sites = %v, want [commands/chat.go]", sites)
		}
	})

	t.Run("reads the sources it is ruling on", func(t *testing.T) {
		sources := cliSourcesUnder(t, cliRoot)
		if len(sources) < 20 {
			t.Fatalf("sources = %d, want the CLI source tree", len(sources))
		}
		has := func(target string) bool {
			for _, source := range sources {
				if source == target {
					return true
				}
			}
			return false
		}
		if !has(headlessBoundDefinition) {
			t.Errorf("source list missing %s", headlessBoundDefinition)
		}
		// TS 守卫还列出 serve.ts / TUIChat.tsx / useChat.ts 三个表面；
		// shortcut: 这三个文件属 batch 17.5/18 未落盘，落盘后把它们加回这里的断言。
		if !has("commands/chat.go") {
			t.Error("source list missing commands/chat.go")
		}
	})
}
