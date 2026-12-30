// 文件用途：advisorStore 的等价测试（按会话隔离、追加、上限、清空）。
// 来源：core/advisor/advisorStore.vitest.ts
package advisor

import (
	"fmt"
	"testing"
)

func TestAdvisorStore(t *testing.T) {
	sessions := []string{"session-a", "session-b"}
	cleanup := func() {
		for _, session := range sessions {
			ClearDeliveredNotes(session)
		}
	}
	defer cleanup()

	t.Run("keeps each session's notes to itself", func(t *testing.T) {
		cleanup()
		RememberDeliveredNotes("session-a", []AdvisorNote{noteOf("concern", "first")})
		if got := DeliveredNotes("session-a"); len(got) != 1 || got[0].Note != "first" {
			t.Fatalf("session-a notes = %+v", got)
		}
		if got := DeliveredNotes("session-b"); len(got) != 0 {
			t.Fatalf("session-b should be empty, got %+v", got)
		}
	})

	t.Run("appends later reviews after earlier ones", func(t *testing.T) {
		cleanup()
		RememberDeliveredNotes("session-a", []AdvisorNote{noteOf("concern", "first")})
		RememberDeliveredNotes("session-a", []AdvisorNote{noteOf("concern", "second")})
		got := DeliveredNotes("session-a")
		if len(got) != 2 || got[0].Note != "first" || got[1].Note != "second" {
			t.Fatalf("notes = %+v", got)
		}
	})

	t.Run("ignores an empty review", func(t *testing.T) {
		cleanup()
		RememberDeliveredNotes("session-a", []AdvisorNote{})
		if got := DeliveredNotes("session-a"); len(got) != 0 {
			t.Fatalf("expected empty, got %+v", got)
		}
	})

	t.Run("caps how many notes a session remembers", func(t *testing.T) {
		cleanup()
		notes := make([]AdvisorNote, 0, 100)
		for i := 0; i < 100; i++ {
			notes = append(notes, noteOf("concern", fmt.Sprintf("note-%d", i)))
		}
		RememberDeliveredNotes("session-a", notes)
		remembered := DeliveredNotes("session-a")
		if len(remembered) != 64 {
			t.Fatalf("len = %d, want 64", len(remembered))
		}
		if remembered[0].Note != "note-36" {
			t.Fatalf("first = %q, want note-36", remembered[0].Note)
		}
		if remembered[len(remembered)-1].Note != "note-99" {
			t.Fatalf("last = %q, want note-99", remembered[len(remembered)-1].Note)
		}
	})

	t.Run("forgets a session's notes when asked", func(t *testing.T) {
		cleanup()
		RememberDeliveredNotes("session-a", []AdvisorNote{noteOf("concern", "first")})
		ClearDeliveredNotes("session-a")
		if got := DeliveredNotes("session-a"); len(got) != 0 {
			t.Fatalf("expected empty after clear, got %+v", got)
		}
	})
}
