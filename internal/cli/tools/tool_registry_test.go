// 内置工具注册表：静态名字清单与实现列表一致，且每个工具都有描述和 object 参数 schema。
// 来源：extensions/cli/src/tools/toolRegistry.test.ts
package tools_test

import (
	"sort"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
)

func TestBuiltInToolRegistries(t *testing.T) {
	t.Run("lists the same tools in both places", func(t *testing.T) {
		// ToolSearch 由宿主注入 hook 后才加入 AllBuiltInTools。
		tools.SetToolSearchToolHook(func() *tools.Tool { return &selection.ToolSearchTool })
		defer tools.SetToolSearchToolHook(nil)
		declared := append([]string{}, tools.BuiltInToolNamesList...)
		sort.Strings(declared)
		implemented := make([]string, 0, len(tools.AllBuiltInTools()))
		for _, tool := range tools.AllBuiltInTools() {
			implemented = append(implemented, tool.Name)
		}
		sort.Strings(implemented)
		if len(implemented) != len(declared) {
			t.Fatalf("implemented %v, declared %v", implemented, declared)
		}
		for i := range declared {
			if implemented[i] != declared[i] {
				t.Fatalf("implemented %v, declared %v", implemented, declared)
			}
		}
	})

	t.Run("gives every tool a description and a parameters schema", func(t *testing.T) {
		for _, tool := range tools.AllBuiltInTools() {
			if tool.Description == "" {
				t.Errorf("%s has no description", tool.Name)
			}
			if tool.Parameters.Type != "object" {
				t.Errorf("%s parameters type = %q, want object", tool.Name, tool.Parameters.Type)
			}
		}
	})
}
