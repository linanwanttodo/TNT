package session

import "testing"

func TestSessionLabelUsesTitleAndIDPrefix(t *testing.T) {
	if got := SessionLabel("Fix login bug", "1234567890abcdef"); got != "Fix login bug (12345678)" {
		t.Fatalf("label = %q", got)
	}
	if got := SessionLabel("Untitled Session", "abc"); got != "abc" {
		t.Fatalf("untitled label = %q", got)
	}
	if got := SessionTitleByID("missing-session"); got != "" {
		t.Fatalf("missing title = %q", got)
	}
}
