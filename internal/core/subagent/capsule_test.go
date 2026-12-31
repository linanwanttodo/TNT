package subagent

import "testing"

func TestContextCapsuleHashStableAndSensitive(t *testing.T) {
	a := NewContextCapsule("/w", "profile:review", "prompt", "m1", "high", "parent", "call-1", []string{"Read", "Grep"}, []string{"t1"})
	b := NewContextCapsule("/w", "profile:review", "prompt", "m1", "high", "parent", "call-1", []string{"Grep", "Read"}, []string{"t1"})
	if a.Hash() == "" {
		t.Fatal("hash is empty")
	}
	if a.Hash() != b.Hash() {
		t.Fatalf("hash should be order-independent: %s != %s", a.Hash(), b.Hash())
	}
	c := NewContextCapsule("/w", "profile:review", "prompt", "m2", "high", "parent", "call-1", []string{"Read", "Grep"}, []string{"t1"})
	if a.Hash() == c.Hash() {
		t.Fatal("model change should change capsule hash")
	}
	if a.SystemPromptHash == "" || a.SystemPromptHash != b.SystemPromptHash {
		t.Fatalf("prompt hash = %q / %q", a.SystemPromptHash, b.SystemPromptHash)
	}
	if got := SystemPromptSourceName("skill", "review"); got != "profile:review" {
		t.Fatalf("source = %q", got)
	}
}
