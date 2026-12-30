// Checklist 工具测试：结果格式与工具属性。
// 来源：core/tools/writeChecklist.vitest.ts
package tools

import "testing"

func TestWriteChecklistToolReturnsFormattedTaskListStatus(t *testing.T) {
	checklist := "- [ ] Task 1\n- [x] Task 2\n- [ ] Task 3"
	result, err := writeChecklistTool.Run(map[string]any{"checklist": checklist}, nil)
	if err != nil {
		t.Fatalf("run err = %v", err)
	}
	want := "Task list status:\n" + checklist
	if got := ToolResultContent(result); got != want {
		t.Fatalf("result = %q, want %q", got, want)
	}
}

func TestWriteChecklistToolProperties(t *testing.T) {
	if writeChecklistTool.Name != "Checklist" {
		t.Errorf("name = %q", writeChecklistTool.Name)
	}
	if writeChecklistTool.DisplayName != "Checklist" {
		t.Errorf("displayName = %q", writeChecklistTool.DisplayName)
	}
	if writeChecklistTool.Readonly {
		t.Errorf("readonly = true, want false")
	}
	if !writeChecklistTool.IsBuiltIn {
		t.Errorf("isBuiltIn = false, want true")
	}
	found := false
	for _, name := range writeChecklistTool.Parameters.Required {
		if name == "checklist" {
			found = true
		}
	}
	if !found {
		t.Errorf("required = %v, want checklist", writeChecklistTool.Parameters.Required)
	}
}
