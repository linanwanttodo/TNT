// 内置工具名清单与注册表一致性测试：权限扫"清单有/注册表无"或相反都是缺陷。
//
// 来源：extensions/cli/src/tools/builtInToolNames.test.ts
package tools

import (
	"testing"

	coretools "github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestBuiltInNameListPermissionSweepReads(t *testing.T) {
	// Go 的 ToolSearch 由宿主通过 hook 注入；TS 的清单里始终包含它，这里注入占位工具对齐。
	coretools.SetToolSearchToolHook(func() *coretools.Tool { return &coretools.Tool{Name: "ToolSearch"} })
	t.Cleanup(func() { coretools.SetToolSearchToolHook(nil) })
	registry := make([]string, 0)
	for _, tool := range coretools.AllBuiltInTools() {
		registry = append(registry, tool.Name)
	}
	listed := coretools.BuiltInToolNamesList
	registrySet := map[string]bool{}
	for _, name := range registry {
		registrySet[name] = true
	}
	listedSet := map[string]bool{}
	for _, name := range listed {
		listedSet[name] = true
	}

	t.Run("reads a registry and a list that are both really populated", func(t *testing.T) {
		if len(registry) < 20 {
			t.Fatalf("registry length = %d, want >= 20", len(registry))
		}
		if len(listed) < 20 {
			t.Fatalf("listed length = %d, want >= 20", len(listed))
		}
		if len(listedSet) != len(listed) {
			t.Fatalf("listedSet size = %d, want %d (duplicate entries)", len(listedSet), len(listed))
		}
	})

	t.Run("lists every tool the registry ships", func(t *testing.T) {
		missing := []string{}
		for _, name := range registry {
			if !listedSet[name] {
				missing = append(missing, name)
			}
		}
		if len(missing) != 0 {
			t.Fatalf("registry tools missing from list: %v", missing)
		}
	})

	t.Run("names no tool the registry does not ship", func(t *testing.T) {
		extra := []string{}
		for _, name := range listed {
			if !registrySet[name] {
				extra = append(extra, name)
			}
		}
		if len(extra) != 0 {
			t.Fatalf("listed tools with no registry entry: %v", extra)
		}
	})
}
