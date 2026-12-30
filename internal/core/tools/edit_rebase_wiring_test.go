// 编辑重放接线测试：确认 Edit/MultiEdit 走真实 searchandreplace 实现而非占位。
package tools

import "testing"

func TestValidateMultiEditArgsWired(t *testing.T) {
	if _, err := validateMultiEditArgs([]any{map[string]any{"old_string": "a"}}); err == nil {
		t.Fatal("missing new_string should be rejected")
	}
	edits, err := validateMultiEditArgs([]any{map[string]any{"old_string": "OLD", "new_string": "NEW"}})
	if err != nil {
		t.Fatalf("validate failed: %v", err)
	}
	if len(edits) != 1 || edits[0].OldString != "OLD" || edits[0].NewString != "NEW" {
		t.Fatalf("edits = %+v", edits)
	}
}

func TestRebaseMultiEditReplaysOnChangedFile(t *testing.T) {
	plan := RebasePlan{
		CurrentContent: "x\nOLD\ny",
		BaseContent:    "OLD\ny",
		PlannedContent: "NEW\ny",
		Edits:          []EditOperation{{OldString: "OLD", NewString: "NEW"}},
	}
	got, err := rebaseMultiEdit(plan)
	if err != nil {
		t.Fatalf("rebase failed: %v", err)
	}
	if got != "x\nNEW\ny" {
		t.Fatalf("got %q, want %q", got, "x\nNEW\ny")
	}
}
