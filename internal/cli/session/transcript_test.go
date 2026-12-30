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
		transcript := coresession.NewTranscript()
		original := transcriptItem("one", "assistant")
		transcript.Append(original)
		id := transcript.EntriesSnapshot()[0].ID

		// updateToolCallState 做的是"复制条目并保留被替换条目的 id"；丢了 id 每次更新
		// 都会被 store 当成一条新消息，从而重写整段历史。
		copyItem := transcript.Snapshot(coresession.SnapshotOptions{})[0]
		copyItem.MessageID = id
		transcript.Replace([]core.ChatHistoryItem{copyItem}, "sync")

		if got := transcript.EntriesSnapshot()[0].ID; got != id {
			t.Fatalf("entry id = %q, want %q", got, id)
		}
		if got := transcript.Snapshot(coresession.SnapshotOptions{})[0].MessageID; got != id {
			t.Fatalf("snapshot item messageId = %q, want %q", got, id)
		}
	})

	t.Run("gives two copies with one carried id distinct ids", func(t *testing.T) {
		transcript := coresession.NewTranscript()
		first := transcriptItem("a", "assistant")
		first.MessageID = "msg-5"
		second := transcriptItem("b", "assistant")
		second.MessageID = "msg-5"

		transcript.Replace([]core.ChatHistoryItem{first, second}, "load")
		entries := transcript.EntriesSnapshot()

		if entries[0].ID != "msg-5" {
			t.Fatalf("ids[0] = %q, want msg-5", entries[0].ID)
		}
		if entries[1].ID == "msg-5" {
			t.Fatalf("ids[1] = %q, want a fresh id", entries[1].ID)
		}
	})

	t.Run("reuses a carried message id on reload", func(t *testing.T) {
		transcript := coresession.NewTranscript()
		carried := transcriptItem("persisted", "user")
		carried.MessageID = "msg-7"

		entry := transcript.Append(carried)
		if entry.ID != "msg-7" {
			t.Fatalf("entry.id = %q, want msg-7", entry.ID)
		}
		next := transcript.Append(transcriptItem("next", "user"))
		if next.ID != "msg-8" {
			t.Fatalf("next.id = %q, want msg-8", next.ID)
		}
	})
}
