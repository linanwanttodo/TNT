package commands

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/relay"
)

func TestRemoteSessionChoicePrefersRunningTUI(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	if err := relay.WriteSessionPointer("s-running-tui"); err != nil {
		t.Fatalf("write session pointer: %v", err)
	}
	sessionID, label := remoteSessionChoice("")
	if sessionID != "s-running-tui" || label != "(running TUI)" {
		t.Fatalf("remoteSessionChoice = %q/%q, want s-running-tui/(running TUI)", sessionID, label)
	}
}
