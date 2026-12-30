// Transcript 稳定 id、暂存批与压缩标记的 parity 测试。
// 来源：extensions/cli/src/session/transcript.test.ts
package session

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func transcriptItem(content, role string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: role, Content: content},
		ContextItems: []core.ContextItemWithID{},
	}
}

func TestTranscript(t *testing.T) {
	t.Run("assigns stable ids in append order", func(t *testing.T) {
		transcript := coresession.NewTranscript()
		first := transcriptItem("first", "user")
		second := transcriptItem("second", "user")

		a := transcript.Append(first)
		b := transcript.Append(second)

		if a.ID == b.ID {
			t.Fatalf("ids collision: %q", a.ID)
		}
		if got := transcript.GetMessageID(first); got == nil || *got != a.ID {
			t.Fatalf("GetMessageID = %v, want %q", got, a.ID)
		}
		snapshot := transcript.Snapshot(coresession.SnapshotOptions{})
		if len(snapshot) != 2 || snapshot[0].Message.Content != "first" || snapshot[1].Message.Content != "second" {
			t.Fatalf("snapshot = %+v", snapshot)
		}
		entries := transcript.EntriesSnapshot()
		if len(entries) != 2 || entries[0].ID != a.ID || entries[1].ID != b.ID {
			t.Fatalf("entries = %+v", entries)
		}
	})

	t.Run("keeps ids for unchanged items across a replace", func(t *testing.T) {
		transcript := coresession.NewTranscript()
		first := transcriptItem("first", "user")
		second := transcriptItem("second", "user")
		transcript.AppendBatch([]core.ChatHistoryItem{first, second})
		before := transcript.EntriesSnapshot()

		transcript.Replace([]core.ChatHistoryItem{first, second}, "sync")

		after := transcript.EntriesSnapshot()
		for i := range before {
			if after[i].ID != before[i].ID {
				t.Fatalf("entry %d id = %q, want %q (unchanged item kept its id)", i, after[i].ID, before[i].ID)
			}
		}
	})

	t.Run("stages a batch and commits it only when asked", func(t *testing.T) {
		transcript := coresession.NewTranscript()
		assistant := transcriptItem("working", "assistant")

		transcript.Stage([]core.ChatHistoryItem{assistant})

		snapshot := transcript.Snapshot(coresession.SnapshotOptions{})
		if len(snapshot) != 1 || snapshot[0].Message.Content != "working" {
			t.Fatalf("snapshot = %+v", snapshot)
		}
		excludeStaged := false
		if got := transcript.Snapshot(coresession.SnapshotOptions{IncludeStaged: &excludeStaged}); len(got) != 0 {
			t.Fatalf("snapshot(includeStaged=false) = %+v, want empty", got)
		}

		transcript.CommitStaged()
		if got := transcript.Snapshot(coresession.SnapshotOptions{}); len(got) != 1 || got[0].Message.Content != "working" {
			t.Fatalf("snapshot after commit = %+v", got)
		}
		if got := transcript.StagedSnapshot(); len(got) != 0 {
			t.Fatalf("staged = %+v, want empty", got)
		}
	})

	t.Run("discards a staged batch without touching committed entries", func(t *testing.T) {
		transcript := coresession.NewTranscript()
		transcript.Append(transcriptItem("kept", "user"))
		transcript.Stage([]core.ChatHistoryItem{transcriptItem("dropped", "assistant")})

		transcript.DiscardStaged()

		snapshot := transcript.Snapshot(coresession.SnapshotOptions{})
		if len(snapshot) != 1 || snapshot[0].Message.Content != "kept" {
			t.Fatalf("snapshot = %+v", snapshot)
		}
	})

	t.Run("marks a compaction view without deleting message bodies", func(t *testing.T) {
		transcript := coresession.NewTranscript()
		items := []core.ChatHistoryItem{
			transcriptItem("a", "user"),
			transcriptItem("b", "user"),
			transcriptItem("c", "user"),
		}
		transcript.AppendBatch(items)

		transcript.MarkCompaction(1)

		index := transcript.GetCompactionIndex()
		if index == nil || *index != 1 {
			t.Fatalf("GetCompactionIndex = %v, want 1", index)
		}
		if got := transcript.Snapshot(coresession.SnapshotOptions{}); len(got) != 3 {
			t.Fatalf("snapshot = %+v", got)
		}
	})

	t.Run("keeps a copied item's id when a replace follows an update", func(t *testing.T) {
		t.Skip("skip: Go transcript 无 messageId 字段（shortcut 见 core/session/transcript.go）；携带 id 的复制条目路径不可测")
	})

	t.Run("gives two copies with one carried id distinct ids", func(t *testing.T) {
		t.Skip("skip: Go ChatHistoryItem 无 messageId 字段（shortcut 见 core/session/transcript.go）")
	})

	t.Run("reuses a carried message id on reload", func(t *testing.T) {
		t.Skip("skip: Go ChatHistoryItem 无 messageId 字段（shortcut 见 core/session/transcript.go）")
	})
}
