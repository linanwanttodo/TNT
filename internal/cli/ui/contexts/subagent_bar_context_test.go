// SubagentBarContext 测试：追踪行、移动高亮并打开选中行。
// 来源：extensions/cli/src/ui/contexts/SubagentBarContext.test.tsx
package contexts

import "testing"

func TestSubagentBarContextRowsAndSelection(t *testing.T) {
	controller, err := UseSubagentBar(NewSubagentBarController())
	if err != nil {
		t.Fatal(err)
	}
	openCalls := []string{}
	controller.SetOpenHandler(func(id string) { openCalls = append(openCalls, id) })
	controller.SetRows([]string{"a", "b"})

	if controller.Confirm() {
		t.Fatal("confirm without selection should return false")
	}
	if !controller.Move(1) {
		t.Fatal("move should return true")
	}
	if !controller.Confirm() {
		t.Fatal("confirm should return true")
	}
	if len(openCalls) == 0 || openCalls[len(openCalls)-1] != "a" {
		t.Fatalf("openCalls = %v", openCalls)
	}
	if !controller.Move(1) {
		t.Fatal("move should return true")
	}
	if !controller.Confirm() {
		t.Fatal("confirm should return true")
	}
	if openCalls[len(openCalls)-1] != "b" {
		t.Fatalf("openCalls = %v", openCalls)
	}
	controller.Clear()
	if controller.Confirm() {
		t.Fatal("confirm after clear should return false")
	}
	controller.SetRows([]string{})
	if controller.Move(-1) {
		t.Fatal("move on empty rows should return false")
	}
	controller.SetOpenHandler(nil)
}

func TestUseSubagentBarOptionalReturnsSameController(t *testing.T) {
	controller := NewSubagentBarController()
	if got := UseSubagentBarOptional(controller); got != controller {
		t.Fatal("optional accessor returned a different controller")
	}
	if _, err := UseSubagentBar(nil); err == nil {
		t.Fatal("expected error for nil controller")
	}
}
