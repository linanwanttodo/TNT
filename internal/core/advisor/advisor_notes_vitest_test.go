// 文件用途：advisorNotes 的等价测试（去噪、去重、预算、格式化）。
// 来源：core/advisor/advisorNotes.vitest.ts
package advisor

import (
	"fmt"
	"strings"
	"testing"
)

func noteOf(severity, text string) AdvisorNote {
	return AdvisorNote{Severity: severity, Note: text}
}

func TestIsNoiseNote(t *testing.T) {
	for _, phrase := range []string{"Stop.", "*Stop*", "  stop  ", "LGTM!", "No issues."} {
		if !IsNoiseNote(phrase) {
			t.Errorf("expected %q to be noise", phrase)
		}
	}
	for _, phrase := range []string{"The test you quoted never ran.", "You marked the item done while its test fails."} {
		if IsNoiseNote(phrase) {
			t.Errorf("expected %q to be kept", phrase)
		}
	}
}

func TestNormalizeAdvisorNote(t *testing.T) {
	if got := NormalizeAdvisorNote("  Stop!!  "); got != "stop" {
		t.Fatalf("normalize = %q, want stop", got)
	}
	if got := NormalizeAdvisorNote("ＡＢＣ"); got != "abc" {
		t.Fatalf("normalize fullwidth = %q, want abc", got)
	}
}

func TestFilterAdvisorNotesDropsNoiseWithoutSpendingBudget(t *testing.T) {
	notes := []AdvisorNote{noteOf("nit", "Stop.")}
	for i := 0; i < AdvisorMaxNotesPerReview+2; i++ {
		notes = append(notes, noteOf("concern", fmt.Sprintf("Finding number %d", i)))
	}
	kept := FilterAdvisorNotes(notes, AdvisorReviewFilterOptions{})
	if len(kept) != AdvisorMaxNotesPerReview {
		t.Fatalf("kept = %d, want %d", len(kept), AdvisorMaxNotesPerReview)
	}
	for _, entry := range kept {
		if IsNoiseNote(entry.Note) {
			t.Fatalf("kept a noise note %q", entry.Note)
		}
	}
}

func TestFilterAdvisorNotesDropsRepeats(t *testing.T) {
	kept := FilterAdvisorNotes([]AdvisorNote{
		noteOf("concern", "The migration drops the index."),
		noteOf("blocker", "The migration drops the index."),
	}, AdvisorReviewFilterOptions{Delivered: []AdvisorNote{noteOf("blocker", "The migration drops the index.")}})
	if len(kept) != 0 {
		t.Fatalf("expected no notes, got %+v", kept)
	}
}

func TestFilterAdvisorNotesKeepsEscalation(t *testing.T) {
	kept := FilterAdvisorNotes([]AdvisorNote{noteOf("blocker", "The retry loop has no cap.")},
		AdvisorReviewFilterOptions{Delivered: []AdvisorNote{noteOf("nit", "The retry loop has no cap.")}})
	if len(kept) != 1 || kept[0].Severity != "blocker" {
		t.Fatalf("expected escalated note kept, got %+v", kept)
	}
}

func TestFilterAdvisorNotesKeepsFirstRepeatInsideReview(t *testing.T) {
	kept := FilterAdvisorNotes([]AdvisorNote{
		noteOf("concern", "The parser skips the header."),
		noteOf("concern", "The parser skips the header!"),
	}, AdvisorReviewFilterOptions{})
	if len(kept) != 1 || kept[0].Note != "The parser skips the header." {
		t.Fatalf("expected first repeat kept, got %+v", kept)
	}
}

func TestFilterAdvisorNotesRespectsBudget(t *testing.T) {
	kept := FilterAdvisorNotes([]AdvisorNote{
		noteOf("nit", "One"), noteOf("nit", "Two"), noteOf("nit", "Three"),
	}, AdvisorReviewFilterOptions{MaxNotes: 2})
	if len(kept) != 2 {
		t.Fatalf("kept = %d, want 2", len(kept))
	}
}

func TestFormatAdvisorNotes(t *testing.T) {
	text := FormatAdvisorNotes([]AdvisorNote{noteOf("blocker", "The test never ran.")})
	want := "<advisory severity=\"blocker\" guidance=\"weigh, don't blindly obey\">\nThe test never ran.\n</advisory>"
	if text != want {
		t.Fatalf("format = %q, want %q", text, want)
	}
	multi := FormatAdvisorNotes([]AdvisorNote{noteOf("concern", "First."), noteOf("nit", "Second.")})
	if count := len(strings.Split(multi, "</advisory>")); count != 3 {
		t.Fatalf("split count = %d, want 3", count)
	}
}
