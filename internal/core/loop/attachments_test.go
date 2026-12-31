package loop

import (
	"strings"
	"testing"
)

func TestAttachmentsEmptyState(t *testing.T) {
	engine := NewAttachmentsEngine()
	if got := engine.Next(AttachmentInput{}); len(got) != 0 {
		t.Fatalf("empty state should emit nothing, got %v", got)
	}
}

func TestAttachmentsFileChanges(t *testing.T) {
	engine := NewAttachmentsEngine()
	got := engine.Next(AttachmentInput{ChangedFiles: []FileChange{{Path: "/b.go"}, {Path: "/a.go", Deleted: true}}})
	if len(got) != 1 || got[0].Kind != AttachmentKindFileChanges {
		t.Fatalf("expected one file_changes attachment, got %+v", got)
	}
	if !strings.Contains(got[0].Text, "/a.go (deleted)") || !strings.Contains(got[0].Text, "/b.go") {
		t.Fatalf("file changes text missing entries: %q", got[0].Text)
	}
	if strings.Index(got[0].Text, "/a.go") > strings.Index(got[0].Text, "/b.go") {
		t.Fatalf("file changes should be sorted")
	}

	// 同一变化连续两轮不重复提醒。
	if again := engine.Next(AttachmentInput{ChangedFiles: []FileChange{{Path: "/a.go", Deleted: true}, {Path: "/b.go"}}}); len(again) != 0 {
		t.Fatalf("duplicate file changes should be deduplicated, got %+v", again)
	}
	// 信号消失后清掉记录，再次变化还能提醒。
	engine.Next(AttachmentInput{})
	again := engine.Next(AttachmentInput{ChangedFiles: []FileChange{{Path: "/b.go"}}})
	if len(again) != 1 {
		t.Fatalf("new change after a quiet round should be reported, got %+v", again)
	}
}

func TestAttachmentsPlanModeReminderEveryNRounds(t *testing.T) {
	engine := NewAttachmentsEngine()
	input := AttachmentInput{PlanMode: true, PlanReminderRounds: 3}
	for round := 1; round <= 5; round++ {
		got := engine.Next(input)
		if round == 3 || round == 6 {
			if len(got) != 1 || got[0].Kind != AttachmentKindPlanMode {
				t.Fatalf("round %d should emit plan reminder, got %+v", round, got)
			}
		} else if len(got) != 0 {
			t.Fatalf("round %d should not emit, got %+v", round, got)
		}
	}
	if got := engine.Next(input); len(got) != 1 || got[0].Kind != AttachmentKindPlanMode {
		t.Fatalf("round 6 should emit plan reminder, got %+v", got)
	}
	// 离开 plan 模式后计数归零。
	engine.Next(AttachmentInput{})
	for round := 1; round <= 2; round++ {
		if got := engine.Next(input); len(got) != 0 {
			t.Fatalf("rounded counter should restart after leaving plan mode, got %+v", got)
		}
	}
}

func TestAttachmentsListDelta(t *testing.T) {
	engine := NewAttachmentsEngine()
	// 首轮只建立基线。
	if got := engine.Next(AttachmentInput{Agents: []string{"a"}, Skills: []string{"s1"}}); len(got) != 0 {
		t.Fatalf("baseline round should not emit, got %+v", got)
	}
	if got := engine.Next(AttachmentInput{Agents: []string{"a", "b"}, Skills: []string{"s2"}}); len(got) != 1 || got[0].Kind != AttachmentKindListDelta {
		t.Fatalf("expected list_delta, got %+v", got)
	} else {
		if !strings.Contains(got[0].Text, "new: b") || !strings.Contains(got[0].Text, "new: s2") || !strings.Contains(got[0].Text, "gone: s1") {
			t.Fatalf("list delta missing additions/removals: %q", got[0].Text)
		}
	}
	if got := engine.Next(AttachmentInput{Agents: []string{"a", "b"}, Skills: []string{"s2"}}); len(got) != 0 {
		t.Fatalf("unchanged lists should not emit, got %+v", got)
	}
}

func TestAttachmentsBudgetTruncation(t *testing.T) {
	engine := NewAttachmentsEngine()
	files := []FileChange{}
	for i := 0; i < 200; i++ {
		files = append(files, FileChange{Path: "/very/long/path/to/some/deeply/nested/file_" + strings.Repeat("x", 20) + ".go"})
	}
	got := engine.Next(AttachmentInput{ChangedFiles: files, TokenBudget: 40})
	if len(got) != 1 {
		t.Fatalf("expected one truncated attachment, got %d", len(got))
	}
	if attachmentTokens(got[0].Text) > 40 {
		t.Fatalf("attachment exceeds token budget: %d tokens", attachmentTokens(got[0].Text))
	}
	if !strings.Contains(got[0].Text, "[truncated]") {
		t.Fatalf("expected truncation marker, got %q", got[0].Text)
	}
}

func TestAttachmentsBudgetDropsOverflow(t *testing.T) {
	engine := NewAttachmentsEngine()
	files := []FileChange{{Path: strings.Repeat("/long/path", 60)}}
	got := engine.Next(AttachmentInput{ChangedFiles: files, TokenBudget: 4})
	if len(got) != 1 {
		t.Fatalf("expected truncated attachment within tiny budget, got %+v", got)
	}
	if attachmentTokens(got[0].Text) > 4 {
		t.Fatalf("tiny budget exceeded: %d", attachmentTokens(got[0].Text))
	}
}
