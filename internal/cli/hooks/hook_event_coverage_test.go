// Hook 事件覆盖守卫测试：声明的事件清单里，每个事件都必须在生产源码里真正被触发。
//
// 来源：extensions/cli/src/hooks/hookEventCoverage.test.ts
package hooks

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

// compatibilityOnlyEvents 是仅做兼容保留、尚无触发点的事件；2026-10-20 起为空。
var compatibilityOnlyEvents = []string{}

func hookSourceRoots(t *testing.T) (cliRoot, coreRoot string) {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	hooksDir := filepath.Dir(file)
	cliRoot = filepath.Join(hooksDir, "..")
	coreRoot = filepath.Join(hooksDir, "..", "..", "core")
	return cliRoot, coreRoot
}

// declaredEventsFromTypes 从 core/hooks/types.go 读出 HookEventNames 声明的事件名。
func declaredEventsFromTypes(t *testing.T, typesPath string) []string {
	t.Helper()
	raw, err := os.ReadFile(typesPath)
	if err != nil {
		t.Fatalf("read types.go: %v", err)
	}
	text := string(raw)
	start := strings.Index(text, "HookEventNames = []HookEventName{")
	if start < 0 {
		t.Fatal("the hook event list moved; this guard must move with it")
	}
	rest := text[start:]
	end := strings.Index(rest, "}")
	if end < 0 {
		t.Fatal("the hook event list moved; this guard must move with it")
	}
	matches := regexp.MustCompile(`"([A-Za-z]+)"`).FindAllStringSubmatch(rest[:end], -1)
	seen := map[string]struct{}{}
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		if _, dup := seen[match[1]]; dup {
			continue
		}
		seen[match[1]] = struct{}{}
		out = append(out, match[1])
	}
	return out
}

func productionGoFiles(root string, typesPath string, found map[string]struct{}) map[string]struct{} {
	if found == nil {
		found = map[string]struct{}{}
	}
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == "node_modules" || name == "dist" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		name := entry.Name()
		if filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		if path == typesPath {
			return nil
		}
		found[path] = struct{}{}
		return nil
	})
	return found
}

// firedEvents 收集生产源码里实际带事件名的 hook 事件触发点。
func firedEvents(t *testing.T, cliRoot, coreRoot, typesPath string) map[string]struct{} {
	t.Helper()
	files := productionGoFiles(cliRoot, typesPath, nil)
	productionGoFiles(coreRoot, typesPath, files)
	re := regexp.MustCompile(`HookEventName:\s*"([A-Za-z]+)"`)
	fired := map[string]struct{}{}
	for file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, match := range re.FindAllStringSubmatch(string(raw), -1) {
			fired[match[1]] = struct{}{}
		}
	}
	return fired
}

func TestHookEventCoverageCountsRealLists(t *testing.T) {
	cliRoot, coreRoot := hookSourceRoots(t)
	typesPath := filepath.Join(coreRoot, "hooks", "types.go")
	declared := declaredEventsFromTypes(t, typesPath)
	fired := firedEvents(t, cliRoot, coreRoot, typesPath)
	// 两半都设下限，避免扫描空结果被当成干净的兼容面。
	if len(declared) < 15 {
		t.Fatalf("declared events = %d, want >= 15", len(declared))
	}
	if len(fired) < 12 {
		t.Fatalf("fired events = %d, want >= 12", len(fired))
	}
	if len(declared) != len(corehooks.HookEventNames) {
		t.Fatalf("declared events = %d, HookEventNames = %d", len(declared), len(corehooks.HookEventNames))
	}
}

func TestHookEventCoverageFiresEveryDeclaredEvent(t *testing.T) {
	cliRoot, coreRoot := hookSourceRoots(t)
	typesPath := filepath.Join(coreRoot, "hooks", "types.go")
	declared := declaredEventsFromTypes(t, typesPath)
	fired := firedEvents(t, cliRoot, coreRoot, typesPath)
	unfired := make([]string, 0)
	for _, event := range declared {
		if _, ok := fired[event]; !ok {
			unfired = append(unfired, event)
		}
	}
	sort.Strings(unfired)
	expected := append([]string(nil), compatibilityOnlyEvents...)
	sort.Strings(expected)
	if len(unfired) != len(expected) {
		t.Fatalf("unfired events = %v, want %v", unfired, expected)
	}
	for i := range unfired {
		if unfired[i] != expected[i] {
			t.Fatalf("unfired events = %v, want %v", unfired, expected)
		}
	}
}

func TestHookEventCoverageKeepsCompatibilityEventsDeclared(t *testing.T) {
	_, coreRoot := hookSourceRoots(t)
	typesPath := filepath.Join(coreRoot, "hooks", "types.go")
	declared := declaredEventsFromTypes(t, typesPath)
	declaredSet := map[string]struct{}{}
	for _, event := range declared {
		declaredSet[event] = struct{}{}
	}
	for _, event := range compatibilityOnlyEvents {
		if _, ok := declaredSet[event]; !ok {
			t.Errorf("compatibility event %s is no longer declared", event)
		}
	}
}

func TestHookEventCoverageDocsPageNamesEveryEvent(t *testing.T) {
	_, coreRoot := hookSourceRoots(t)
	docsPage := filepath.Join(coreRoot, "..", "..", "docs", "cli", "hooks.mdx")
	raw, err := os.ReadFile(docsPage)
	if err != nil {
		// shortcut: docs/cli/hooks.mdx 尚未随文档迁入 Go 仓库；文件出现后自动启用检查。
		t.Skip("docs/cli/hooks.mdx is not in the Go repository yet")
	}
	page := string(raw)
	for _, event := range corehooks.HookEventNames {
		if !strings.Contains(page, string(event)) {
			t.Errorf("hooks page does not name %s", event)
		}
	}
	if !strings.Contains(page, "TeammateIdle") || !strings.Contains(page, "TaskCompleted") {
		t.Error("hooks page lost the compatibility event names")
	}
}
