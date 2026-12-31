package session

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func textItem(id, role, text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		MessageID: id,
		Message:   core.ChatMessage{Role: role, Content: text},
	}
}

func explorationFixture() *SessionTreeTracker {
	tree := NewSessionTreeTracker(true)
	tree.Message("u1", nil, textItem("u1", "user", "fix the bug"), "2026-01-01T00:00:00.000Z")
	tree.Message("a1", nil, textItem("a1", "assistant", "checkpoint goal"), "2026-01-01T00:00:01.000Z")
	tree.Message("t1", nil, textItem("t1", "tool", "checkpoint tool result"), "2026-01-01T00:00:02.000Z")
	tree.Message("a2", nil, textItem("a2", "assistant", "explore idea one"), "2026-01-01T00:00:03.000Z")
	tree.Message("t2", nil, textItem("t2", "tool", "explore tool result"), "2026-01-01T00:00:04.000Z")
	tree.Message("a3", nil, textItem("a3", "assistant", "explore idea two"), "2026-01-01T00:00:05.000Z")
	tree.Message("s1", nil, textItem("s1", "assistant", "branch summary report"), "2026-01-01T00:00:06.000Z")
	return tree
}

func TestExplorationBranchKeepsSiblingToolResults(t *testing.T) {
	tree := explorationFixture()
	checkpoint := "a1"
	branch := tree.ExplorationBranch(&checkpoint)
	want := []string{"a2", "t2", "a3", "s1"}
	if len(branch) != len(want) {
		t.Fatalf("branch = %v, want %v", branch, want)
	}
	for i, id := range want {
		if branch[i] != id {
			t.Fatalf("branch[%d] = %q, want %q", i, branch[i], id)
		}
	}
	for _, kept := range []string{"t1"} {
		for _, id := range branch {
			if id == kept {
				t.Fatalf("sibling tool result %q must stay on the kept branch", kept)
			}
		}
	}
}

func TestPruneExplorationReplacesBranchWithSummary(t *testing.T) {
	tree := explorationFixture()
	checkpoint := "a1"
	pruned := tree.PruneExploration(&checkpoint, "s1")
	want := []string{"a2", "t2", "a3"}
	if len(pruned) != len(want) {
		t.Fatalf("pruned = %v, want %v", pruned, want)
	}
	for i, id := range want {
		if pruned[i] != id {
			t.Fatalf("pruned[%d] = %q, want %q", i, pruned[i], id)
		}
	}

	history, ok := tree.HistoryAt(nil)
	if !ok {
		t.Fatal("history at summary leaf is unavailable")
	}
	got := make([]string, 0, len(history))
	for _, item := range history {
		got = append(got, item.MessageID)
	}
	wantHistory := []string{"u1", "a1", "t1", "s1"}
	if len(got) != len(wantHistory) {
		t.Fatalf("history = %v, want %v", got, wantHistory)
	}
	for i, id := range wantHistory {
		if got[i] != id {
			t.Fatalf("history[%d] = %q, want %q", i, got[i], id)
		}
	}

	view := tree.View()
	byID := map[string]SessionTreeNode{}
	for _, node := range view.Nodes {
		byID[node.ID] = node
	}
	for _, id := range want {
		node := byID[id]
		if !node.Hidden || !node.Prunable {
			t.Fatalf("pruned entry %q: hidden=%v prunable=%v, want both true", id, node.Hidden, node.Prunable)
		}
	}
	if !byID["s1"].BranchSummary {
		t.Fatal("summary node must be marked as a branch summary")
	}
	if byID["s1"].ParentID == nil || *byID["s1"].ParentID != "t1" {
		t.Fatalf("summary parent = %v, want t1", byID["s1"].ParentID)
	}
	if view.LeafID == nil || *view.LeafID != "s1" {
		t.Fatalf("leaf = %v, want s1", view.LeafID)
	}
	if byID["t1"].Hidden {
		t.Fatal("sibling tool result must stay visible")
	}
}

func TestMarkExplorationPrunableDoesNotHideYet(t *testing.T) {
	tree := explorationFixture()
	checkpoint := "a1"
	marked := tree.MarkExplorationPrunable(&checkpoint)
	if len(marked) != 4 {
		t.Fatalf("marked = %v, want 4 exploration entries", marked)
	}
	for _, node := range tree.View().Nodes {
		if node.ID == "a2" && (!node.Prunable || node.Hidden) {
			t.Fatalf("a2: prunable=%v hidden=%v, want prunable and still visible", node.Prunable, node.Hidden)
		}
	}
}
