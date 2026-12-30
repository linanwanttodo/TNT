// Hook 事件触发守卫测试：声明的事件都要有 Fire<Name> 便捷函数，并至少有一个测试外调用点。
//
// 来源：extensions/cli/src/hooks/hookEventsFire.test.ts
package hooks

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

// pendingCallerEvents 是 Fire 包装已落盘、但集成调用点尚未随对应批次迁入的事件。
// 调用点落盘后可从这份清单删除；清单内事件不要求有调用点，其余事件必须有。
// shortcut: 集成点来自 cli/loop、cli/startup、stream 等后续批次，迁入后收紧此清单。
var pendingCallerEvents = map[string]bool{
	"PermissionRequest": true,
	"UserPromptSubmit":  true,
	"SessionStart":      true,
	"SessionEnd":        true,
	"Stop":              true,
	"Notification":      true,
	"SubagentStart":     true,
	"SubagentStop":      true,
	"TaskCreated":       true,
	"TaskCompleted":     true,
	"TeammateIdle":      true,
	"PreCompact":        true,
	"ConfigChange":      true,
	"WorktreeCreate":    true,
	"WorktreeRemove":    true,
}

func fireHookProductionSources(t *testing.T, cliRoot, coreRoot string) []string {
	t.Helper()
	fireHookPath := filepath.Join(coreRoot, "hooks", "fire_hook.go")
	typesPath := filepath.Join(coreRoot, "hooks", "types.go")
	found := make([]string, 0)
	for _, root := range []string{cliRoot, coreRoot} {
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if entry.IsDir() {
				if entry.Name() == "__mocks__" || entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			name := entry.Name()
			if filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			if path == fireHookPath || path == typesPath {
				return nil
			}
			found = append(found, path)
			return nil
		})
	}
	return found
}

func TestHookEventsFireWalksEnoughProductionSources(t *testing.T) {
	cliRoot, coreRoot := hookSourceRoots(t)
	sources := fireHookProductionSources(t, cliRoot, coreRoot)
	// TS 全量源码树下该下限是 100；Go 逐批次迁移中，先按当前规模设下限，避免空扫描通过。
	if len(sources) <= 40 {
		t.Fatalf("production sources = %d, want > 40", len(sources))
	}
}

func TestHookEventsFireEveryDeclaredEventHasWrapperAndCaller(t *testing.T) {
	cliRoot, coreRoot := hookSourceRoots(t)
	raw, err := os.ReadFile(filepath.Join(coreRoot, "hooks", "fire_hook.go"))
	if err != nil {
		t.Fatalf("read fire_hook.go: %v", err)
	}
	fireHookSource := string(raw)
	sources := fireHookProductionSources(t, cliRoot, coreRoot)
	contents := make([]string, 0, len(sources))
	for _, file := range sources {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		contents = append(contents, string(data))
	}

	inert := make([]string, 0)
	for _, event := range corehooks.HookEventNames {
		name := string(event)
		declared := regexp.MustCompile(`func\s+Fire` + name + `\b`).MatchString(fireHookSource)
		if !declared {
			inert = append(inert, name)
			continue
		}
		if pendingCallerEvents[name] {
			continue
		}
		called := regexp.MustCompile(`\bFire` + name + `\(`)
		hasCaller := false
		for _, content := range contents {
			if called.MatchString(content) {
				hasCaller = true
				break
			}
		}
		if !hasCaller {
			inert = append(inert, name)
		}
	}
	if len(inert) > 0 {
		t.Fatalf("declared events with no wrapper or caller: %v", inert)
	}
}
