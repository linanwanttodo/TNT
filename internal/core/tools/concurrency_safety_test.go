// 工具并发安全标记与结果管线的测试：只读工具并行、写工具独占、按工具的结果字符上限。
package tools

import "testing"

func builtInByName(name string) *Tool {
	for _, tool := range AllBuiltInTools() {
		if tool.Name == name {
			return tool
		}
	}
	// 部分工具由注册表动态追加，不在 AllBuiltInTools 的静态清单里。
	switch name {
	case "Edit":
		return editTool
	case "MultiEdit":
		return &multiEditTool
	case "Search":
		return &searchCodeTool
	}
	return nil
}

func TestIsConcurrencySafeDefaultsToReadonly(t *testing.T) {
	for _, name := range []string{"Read", "List", "Search"} {
		tool := builtInByName(name)
		if tool == nil {
			t.Fatalf("%s tool not found", name)
		}
		if !tool.IsConcurrencySafe(map[string]any{}) {
			t.Fatalf("%s should be concurrency safe", name)
		}
	}
	for _, name := range []string{"Write", "Edit", "Bash"} {
		tool := builtInByName(name)
		if tool == nil {
			t.Fatalf("%s tool not found", name)
		}
		if tool.IsConcurrencySafe(map[string]any{}) {
			t.Fatalf("%s should be exclusive", name)
		}
	}
}

func TestIsConcurrencySafeCanBeOverriddenPerInput(t *testing.T) {
	tool := Tool{
		Name:     "Bash",
		Readonly: false,
		ConcurrencySafe: func(args map[string]any) bool {
			command, _ := args["command"].(string)
			return command == "pwd"
		},
	}
	if !tool.IsConcurrencySafe(map[string]any{"command": "pwd"}) {
		t.Fatal("read-only command should be concurrency safe")
	}
	if tool.IsConcurrencySafe(map[string]any{"command": "rm -rf build"}) {
		t.Fatal("mutating command should be exclusive")
	}
}

func TestMaxResultSizeCharsForTool(t *testing.T) {
	if got := MaxResultSizeCharsForTool("Read"); got != 40_000 {
		t.Fatalf("Read cap = %d, want 40000", got)
	}
	if got := MaxResultSizeCharsForTool("Edit"); got != 4_000 {
		t.Fatalf("Edit cap = %d, want 4000", got)
	}
	if got := MaxResultSizeCharsForTool("UnknownTool"); got != DEFAULT_MAX_RESULT_SIZE_CHARS {
		t.Fatalf("unknown cap = %d, want %d", got, DEFAULT_MAX_RESULT_SIZE_CHARS)
	}
}
