// 工具稳定排序测试，逐条对应 TS 的 stableOrder.vitest.ts。
// 来源：core/tools/stableOrder.vitest.ts
package tools

import (
	"reflect"
	"sort"
	"testing"
)

func stableOrderTestTool(name string) Tool {
	return Tool{Name: name, DisplayName: name, Description: ""}
}

func toolNames(tools []Tool) []string {
	names := make([]string, len(tools))
	for i, tool := range tools {
		names[i] = tool.Name
	}
	return names
}

func TestSortToolsByName(t *testing.T) {
	t.Run("orders tools by name", func(t *testing.T) {
		sorted := SortToolsByName([]Tool{stableOrderTestTool("Write"), stableOrderTestTool("Edit"), stableOrderTestTool("Read")})
		want := []string{"Edit", "Read", "Write"}
		if got := toolNames(sorted); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
	t.Run("produces same order regardless of input order", func(t *testing.T) {
		a := toolNames(SortToolsByName([]Tool{stableOrderTestTool("Read"), stableOrderTestTool("Bash"), stableOrderTestTool("Edit")}))
		b := toolNames(SortToolsByName([]Tool{stableOrderTestTool("Edit"), stableOrderTestTool("Read"), stableOrderTestTool("Bash")}))
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("got %v and %v", a, b)
		}
	})
	t.Run("orders by code unit rather than locale", func(t *testing.T) {
		names := []string{"_x", "Zeta", "alpha", "Beta"}
		tools := make([]Tool, len(names))
		for i, name := range names {
			tools[i] = stableOrderTestTool(name)
		}
		got := toolNames(SortToolsByName(tools))
		want := append([]string(nil), names...)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
	t.Run("stable across repeated calls", func(t *testing.T) {
		input := []Tool{stableOrderTestTool("Search"), stableOrderTestTool("List"), stableOrderTestTool("Fetch")}
		first := toolNames(SortToolsByName(input))
		second := toolNames(SortToolsByName(SortToolsByName(input)))
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("got %v and %v", first, second)
		}
	})
	t.Run("does not mutate the input", func(t *testing.T) {
		input := []Tool{stableOrderTestTool("Write"), stableOrderTestTool("Edit")}
		SortToolsByName(input)
		if got := toolNames(input); !reflect.DeepEqual(got, []string{"Write", "Edit"}) {
			t.Fatalf("got %v", got)
		}
	})
}

func TestToolListsEqual(t *testing.T) {
	t.Run("true for identical lists", func(t *testing.T) {
		if !ToolListsEqual([]Tool{stableOrderTestTool("a"), stableOrderTestTool("b")}, []Tool{stableOrderTestTool("a"), stableOrderTestTool("b")}) {
			t.Fatal("expected equal")
		}
	})
	t.Run("false for different order", func(t *testing.T) {
		if ToolListsEqual([]Tool{stableOrderTestTool("a"), stableOrderTestTool("b")}, []Tool{stableOrderTestTool("b"), stableOrderTestTool("a")}) {
			t.Fatal("expected unequal")
		}
	})
	t.Run("false for different lengths", func(t *testing.T) {
		if ToolListsEqual([]Tool{stableOrderTestTool("a")}, []Tool{stableOrderTestTool("a"), stableOrderTestTool("b")}) {
			t.Fatal("expected unequal")
		}
	})
}
