package stream

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/loop"
)

func TestCollectAttachmentsEmitsPlanModeReminder(t *testing.T) {
	t.Setenv("TNT_PLAN_MODE_REMINDER_ROUNDS", "2")
	state := CreateTurnState(nil, "", "")
	state.Attachments = loop.NewAttachmentsEngine()
	if got := collectAttachments(state, "plan", false); got != "" {
		t.Fatalf("first plan round should emit nothing, got %q", got)
	}
	got := collectAttachments(state, "plan", false)
	if !strings.Contains(got, "plan mode") {
		t.Fatalf("second plan round should emit a plan reminder, got %q", got)
	}
	if got := collectAttachments(state, "plan", true); got != "" {
		t.Fatalf("compaction requests should skip attachments, got %q", got)
	}
}
