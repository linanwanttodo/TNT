// 指令源增量测试：首次注入全部、变化只发增量、移除显式告知、无变化不追加。
package prompt

import (
	"strings"
	"testing"
)

func TestInstructionSourceHashIsStableAndContentAddressed(t *testing.T) {
	first := RuleSource{ID: "userRules:agent:AGENTS.md", Text: "rule one"}
	same := RuleSource{ID: "userRules:agent:AGENTS.md", Text: "rule one"}
	edited := RuleSource{ID: "userRules:agent:AGENTS.md", Text: "rule two"}
	if HashInstructionSource(first) != HashInstructionSource(same) {
		t.Error("same content should hash the same")
	}
	if HashInstructionSource(first) == HashInstructionSource(edited) {
		t.Error("edited content should change the hash")
	}
	if !strings.Contains(CanonicalInstructionJSON(first), `"id":"userRules:agent:AGENTS.md"`) {
		t.Errorf("canonical JSON = %q", CanonicalInstructionJSON(first))
	}
}

func TestInstructionSourceTrackerInitialInjectsAll(t *testing.T) {
	tracker := &InstructionSourceTracker{}
	sources := []RuleSource{
		{ID: "userRules:agent:AGENTS.md", Text: "rule one"},
		{ID: "userRules:tntrules", Text: "rule two"},
	}
	delta := tracker.Render(sources)
	if len(delta.Initial) != 2 || len(delta.Changed) != 0 || len(delta.Removed) != 0 {
		t.Fatalf("delta = %+v", delta)
	}
	text := delta.Text()
	for _, want := range []string{"rule one", "rule two", `id="userRules:agent:AGENTS.md"`, `status="initial"`} {
		if !strings.Contains(text, want) {
			t.Errorf("initial text missing %q: %s", want, text)
		}
	}
	if !tracker.Started || len(tracker.Hashes) != 2 {
		t.Fatalf("tracker state = %+v", tracker)
	}
}

func TestInstructionSourceTrackerNoChangeRendersNothing(t *testing.T) {
	tracker := &InstructionSourceTracker{}
	sources := []RuleSource{{ID: "userRules:agent:AGENTS.md", Text: "rule one"}}
	tracker.Render(sources)

	delta := tracker.Render([]RuleSource{{ID: "userRules:agent:AGENTS.md", Text: "rule one"}})
	if !delta.Empty() {
		t.Fatalf("delta = %+v, want empty", delta)
	}
	if text := delta.Text(); text != "" {
		t.Fatalf("text = %q, want empty", text)
	}
}

func TestInstructionSourceTrackerChangedSendsOnlyEditedSource(t *testing.T) {
	tracker := &InstructionSourceTracker{}
	tracker.Render([]RuleSource{
		{ID: "userRules:agent:AGENTS.md", Text: "rule one"},
		{ID: "userRules:tntrules", Text: "rule two"},
	})

	delta := tracker.Render([]RuleSource{
		{ID: "userRules:agent:AGENTS.md", Text: "rule one"},
		{ID: "userRules:tntrules", Text: "rule two edited"},
	})
	if len(delta.Initial) != 0 || len(delta.Removed) != 0 {
		t.Fatalf("delta = %+v", delta)
	}
	if len(delta.Changed) != 1 || delta.Changed[0].ID != "userRules:tntrules" {
		t.Fatalf("changed = %+v", delta.Changed)
	}
	text := delta.Text()
	if !strings.Contains(text, "rule two edited") || strings.Contains(text, "rule one") {
		t.Errorf("delta text = %q", text)
	}
	if !strings.Contains(text, `status="changed"`) {
		t.Errorf("delta text = %q, want changed marker", text)
	}

	if again := tracker.Render([]RuleSource{
		{ID: "userRules:agent:AGENTS.md", Text: "rule one"},
		{ID: "userRules:tntrules", Text: "rule two edited"},
	}); !again.Empty() {
		t.Fatalf("repeat render = %+v, want empty", again)
	}
}

func TestInstructionSourceTrackerRemovedSendsNotice(t *testing.T) {
	tracker := &InstructionSourceTracker{}
	tracker.Render([]RuleSource{
		{ID: "userRules:agent:AGENTS.md", Text: "rule one"},
		{ID: "userRules:tntrules", Text: "rule two"},
	})

	delta := tracker.Render([]RuleSource{{ID: "userRules:agent:AGENTS.md", Text: "rule one"}})
	if len(delta.Changed) != 0 || len(delta.Initial) != 0 {
		t.Fatalf("delta = %+v", delta)
	}
	if len(delta.Removed) != 1 || delta.Removed[0] != "userRules:tntrules" {
		t.Fatalf("removed = %+v", delta.Removed)
	}
	text := delta.Text()
	if !strings.Contains(text, `id="userRules:tntrules" status="removed"`) {
		t.Errorf("delta text = %q", text)
	}
	if after := tracker.Render([]RuleSource{{ID: "userRules:agent:AGENTS.md", Text: "rule one"}}); !after.Empty() {
		t.Fatalf("after removal = %+v, want empty", after)
	}
	// 重新出现的来源算作变化，而不是再次走首次注入。
	reappeared := tracker.Render([]RuleSource{
		{ID: "userRules:agent:AGENTS.md", Text: "rule one"},
		{ID: "userRules:tntrules", Text: "rule two"},
	})
	if len(reappeared.Initial) != 0 || len(reappeared.Changed) != 1 || reappeared.Changed[0].ID != "userRules:tntrules" {
		t.Fatalf("reappeared = %+v", reappeared)
	}
}

func TestInstructionSourceTrackerRendersChangeAndRemovalTogether(t *testing.T) {
	tracker := &InstructionSourceTracker{}
	tracker.Render([]RuleSource{
		{ID: "a", Text: "A"},
		{ID: "b", Text: "B"},
	})
	delta := tracker.Render([]RuleSource{{ID: "a", Text: "A2"}})
	if len(delta.Changed) != 1 || delta.Changed[0].ID != "a" {
		t.Fatalf("changed = %+v", delta.Changed)
	}
	if len(delta.Removed) != 1 || delta.Removed[0] != "b" {
		t.Fatalf("removed = %+v", delta.Removed)
	}
	text := delta.Text()
	if !strings.Contains(text, "A2") || !strings.Contains(text, `id="b" status="removed"`) {
		t.Errorf("delta text = %q", text)
	}
}

func TestInstructionSourceTrackerIgnoresDuplicateIDs(t *testing.T) {
	tracker := &InstructionSourceTracker{}
	delta := tracker.Render([]RuleSource{
		{ID: "a", Text: "first"},
		{ID: "a", Text: "second"},
	})
	if len(delta.Initial) != 1 || delta.Initial[0].Text != "first" {
		t.Fatalf("initial = %+v", delta.Initial)
	}
}
