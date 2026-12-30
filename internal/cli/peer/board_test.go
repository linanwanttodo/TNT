// PeerBoard 测试：按字节截断、码点边界、拒绝空投递与已满、快照只带最新结论。
//
// 来源：extensions/cli/src/peer/board.test.ts
package peer

import (
	"strings"
	"testing"

	corepeer "github.com/linanwanttodo/TNT/internal/core/peer"
)

func TestPeerBoard(t *testing.T) {
	t.Run("caps one message in bytes and marks the truncation", func(t *testing.T) {
		board := corepeer.NewPeerBoard(3, 64, 10)
		result := board.Post(corepeer.PeerBoardPostInput{
			From: 0, Round: 1, Kind: corepeer.PeerBoardEntryConclusion, Content: strings.Repeat("x", 500),
		})
		if !result.Accepted || !result.Truncated {
			t.Fatalf("result = %+v", result)
		}
		entries := board.All()
		if len(entries) != 1 {
			t.Fatalf("entries = %d", len(entries))
		}
		entry := entries[0]
		if entry.Bytes > 64 || !strings.Contains(entry.Content, "[truncated at the board message cap]") {
			t.Fatalf("entry = %+v", entry)
		}
		if board.Stats().TruncatedMessages != 1 {
			t.Fatalf("stats = %+v", board.Stats())
		}
	})

	t.Run("truncates on code-point boundaries, not UTF-16 units", func(t *testing.T) {
		text := strings.Repeat("结论", 50) + strings.Repeat("🙂", 50)
		cut, truncated := corepeer.TruncateToBytes(text, 100)
		if !truncated {
			t.Fatal("expected truncation")
		}
		if corepeer.UTF8Bytes(cut) > 100 {
			t.Fatalf("bytes = %d", corepeer.UTF8Bytes(cut))
		}
		if strings.Contains(cut, "\uFFFD") {
			t.Fatal("cut contains replacement character")
		}
	})

	t.Run("refuses empty posts and posts past the board cap, counting both", func(t *testing.T) {
		board := corepeer.NewPeerBoard(2, 1024, 1)
		empty := board.Post(corepeer.PeerBoardPostInput{From: 0, Round: 1, Kind: corepeer.PeerBoardEntryConclusion, Content: "  "})
		if empty.Accepted || empty.Truncated || empty.Reason != "empty" {
			t.Fatalf("empty = %+v", empty)
		}
		board.Post(corepeer.PeerBoardPostInput{From: 0, Round: 1, Kind: corepeer.PeerBoardEntryConclusion, Content: "found it"})
		full := board.Post(corepeer.PeerBoardPostInput{From: 1, Round: 1, Kind: corepeer.PeerBoardEntryConclusion, Content: "me too"})
		if full.Accepted || full.Truncated || full.Reason != "board-full" {
			t.Fatalf("full = %+v", full)
		}
		stats := board.Stats()
		if stats.DroppedMessages != 2 || stats.Messages != 1 {
			t.Fatalf("stats = %+v", stats)
		}
	})

	t.Run("snapshots carry only the latest conclusion per other replica", func(t *testing.T) {
		board := corepeer.NewPeerBoard(3, 1024, 20)
		board.Post(corepeer.PeerBoardPostInput{From: 0, Round: 1, Kind: corepeer.PeerBoardEntryConclusion, Content: "old A"})
		board.Post(corepeer.PeerBoardPostInput{From: 1, Round: 1, Kind: corepeer.PeerBoardEntryConclusion, Content: "B one"})
		board.Post(corepeer.PeerBoardPostInput{From: 0, Round: 2, Kind: corepeer.PeerBoardEntryConclusion, Content: "new A"})
		board.Post(corepeer.PeerBoardPostInput{From: 2, Round: 2, Kind: corepeer.PeerBoardEntryFailure, Content: "No conclusion. boom"})

		snapshot := board.SnapshotFor(1)
		for _, want := range []string{"new A", "peer-3 failed in round 2", "boom"} {
			if !strings.Contains(snapshot, want) {
				t.Fatalf("snapshot missing %q:\n%s", want, snapshot)
			}
		}
		for _, unwanted := range []string{"old A", "B one"} {
			if strings.Contains(snapshot, unwanted) {
				t.Fatalf("snapshot should not contain %q:\n%s", unwanted, snapshot)
			}
		}
	})

	t.Run("states the snapshot byte bound a replica can be handed", func(t *testing.T) {
		board := corepeer.NewPeerBoard(5, 8192, 20)
		for replica := 0; replica < 5; replica++ {
			board.Post(corepeer.PeerBoardPostInput{
				From: replica, Round: 1, Kind: corepeer.PeerBoardEntryConclusion, Content: strings.Repeat("y", 50_000),
			})
		}
		stats := board.Stats()
		if stats.SnapshotByteBound != 4*8192 {
			t.Fatalf("snapshotByteBound = %d", stats.SnapshotByteBound)
		}
		snapshot := board.SnapshotFor(0)
		if corepeer.UTF8Bytes(snapshot) > stats.SnapshotByteBound+4*64 {
			t.Fatalf("snapshot bytes = %d, bound = %d", corepeer.UTF8Bytes(snapshot), stats.SnapshotByteBound)
		}
		if stats.StoredBytes > 5*8192 {
			t.Fatalf("storedBytes = %d", stats.StoredBytes)
		}
	})
}
