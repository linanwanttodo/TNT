// 键盘快捷键的模式循环逻辑：Ask → Plan → Auto → YOLO。
// 来源：extensions/cli/src/ui/UserInput.keyboard.test.ts
package ui

import "testing"

func TestModeCyclingLogic(t *testing.T) {
	for _, mode := range permissionModes {
		u := NewUserInput(UserInputOptions{InputMode: true, InitialMode: mode})
		u.mode = mode
		if got := u.Mode(); got != mode {
			t.Fatalf("mode = %q, want %q", got, mode)
		}
	}
	// Shift+Tab 依次循环四个模式。
	u := NewUserInput(UserInputOptions{InputMode: true, InitialMode: "default"})
	want := []string{"plan", "auto", "bypassPermissions", "default"}
	for _, expected := range want {
		if got := u.cycleModes(); got != expected {
			t.Fatalf("cycle -> %q, want %q", got, expected)
		}
	}
}
