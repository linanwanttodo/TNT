// 会话树读取器与树数学的 parity 测试。
// 来源：extensions/cli/src/session/tree.test.ts
package session

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func treeItem(role, content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: role, Content: content},
		ContextItems: []core.ContextItemWithID{},
	}
}

func treeNode(id string, parentID *string, role string) coresession.SessionTreeNode {
	return coresession.SessionTreeNode{
		ID:       id,
		ParentID: parentID,
		Role:     role,
		Preview:  id,
	}
}

func strPtr(value string) *string { return &value }

func TestPreviewOf(t *testing.T) {
	t.Run("collapses whitespace and clips one line", func(t *testing.T) {
		if got := coresession.PreviewOf(treeItem("user", "  hello\n world \t")); got != "hello world" {
			t.Fatalf("PreviewOf = %q", got)
		}
		long := coresession.PreviewOf(treeItem("user", strings.Repeat("x", 400)))
		if len(long) != 120 {
			t.Fatalf("preview length = %d, want 120", len(long))
		}
	})

	t.Run("reads the text out of a structured content part", func(t *testing.T) {
		structured := core.ChatHistoryItem{
			Message: core.ChatMessage{
				Role:    "user",
				Content: []any{map[string]any{"type": "text", "text": "from a part"}},
			},
			ContextItems: []core.ContextItemWithID{},
		}
		if got := coresession.PreviewOf(structured); got != "from a part" {
			t.Fatalf("PreviewOf = %q", got)
		}
	})

	t.Run("is empty for an item without text", func(t *testing.T) {
		if got := coresession.PreviewOf(treeItem("assistant", "")); got != "" {
			t.Fatalf("PreviewOf = %q, want empty", got)
		}
	})
}

func TestAbandonedIDS(t *testing.T) {
	// root - a - b - d
	//          \ c
	parents := map[string]*string{
		"root": nil,
		"a":    strPtr("root"),
		"b":    strPtr("a"),
		"c":    strPtr("a"),
		"d":    strPtr("b"),
	}

	t.Run("is the stretch between the common ancestor and the entry being left", func(t *testing.T) {
		got := coresession.AbandonedIDS(parents, strPtr("d"), strPtr("c"))
		if len(got) != 2 || got[0] != "b" || got[1] != "d" {
			t.Fatalf("AbandonedIDS = %v, want [b d]", got)
		}
	})

	t.Run("is empty when moving to an ancestor of where it stands", func(t *testing.T) {
		got := coresession.AbandonedIDS(parents, strPtr("d"), strPtr("a"))
		if len(got) != 2 || got[0] != "b" || got[1] != "d" {
			t.Fatalf("AbandonedIDS(d,a) = %v", got)
		}
		if got := coresession.AbandonedIDS(parents, strPtr("a"), strPtr("a")); len(got) != 0 {
			t.Fatalf("AbandonedIDS(a,a) = %v", got)
		}
		if got := coresession.AbandonedIDS(parents, strPtr("root"), strPtr("root")); len(got) != 0 {
			t.Fatalf("AbandonedIDS(root,root) = %v", got)
		}
	})

	t.Run("is empty when moving to a descendant of where it stands", func(t *testing.T) {
		if got := coresession.AbandonedIDS(parents, strPtr("b"), strPtr("d")); len(got) != 0 {
			t.Fatalf("AbandonedIDS(b,d) = %v", got)
		}
	})

	t.Run("survives a cycle instead of looping", func(t *testing.T) {
		looped := map[string]*string{"x": strPtr("y"), "y": strPtr("x")}
		if got := coresession.AbandonedIDS(looped, strPtr("x"), strPtr("z")); len(got) != 0 {
			t.Fatalf("AbandonedIDS = %v", got)
		}
	})

	t.Run("treats a missing starting position as nothing to leave", func(t *testing.T) {
		if got := coresession.AbandonedIDS(parents, nil, strPtr("c")); len(got) != 0 {
			t.Fatalf("AbandonedIDS = %v", got)
		}
	})
}

func TestTreeRows(t *testing.T) {
	t.Run("draws each branch with its trunk and marks the current entry", func(t *testing.T) {
		view := coresession.SessionTreeView{
			Nodes: []coresession.SessionTreeNode{
				treeNode("root", nil, "user"),
				treeNode("a", strPtr("root"), "assistant"),
				treeNode("b", strPtr("a"), "user"),
				treeNode("c", strPtr("a"), "user"),
			},
			LeafID: strPtr("b"),
		}
		rows := coresession.TreeRows(view)

		ids := make([]string, len(rows))
		depths := make([]int, len(rows))
		prefixes := make([]string, len(rows))
		current := []string{}
		hasChildren := make([]bool, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
			depths[i] = row.Depth
			prefixes[i] = row.Prefix
			hasChildren[i] = row.HasChildren
			if row.Current {
				current = append(current, row.ID)
			}
		}
		wantIDs := []string{"root", "a", "b", "c"}
		for i := range wantIDs {
			if ids[i] != wantIDs[i] {
				t.Fatalf("ids = %v", ids)
			}
		}
		wantDepths := []int{0, 1, 2, 2}
		for i := range wantDepths {
			if depths[i] != wantDepths[i] {
				t.Fatalf("depths = %v", depths)
			}
		}
		wantPrefixes := []string{"└─ ", "   └─ ", "      ├─ ", "      └─ "}
		for i := range wantPrefixes {
			if prefixes[i] != wantPrefixes[i] {
				t.Fatalf("prefixes = %q, want %q", prefixes, wantPrefixes)
			}
		}
		if len(current) != 1 || current[0] != "b" {
			t.Fatalf("current = %v", current)
		}
		wantChildren := []bool{true, true, false, false}
		for i := range wantChildren {
			if hasChildren[i] != wantChildren[i] {
				t.Fatalf("hasChildren = %v", hasChildren)
			}
		}
	})

	t.Run("folds hidden entries out and keeps their children attached", func(t *testing.T) {
		hidden := treeNode("harness", strPtr("root"), "user")
		hidden.Hidden = true
		view := coresession.SessionTreeView{
			Nodes: []coresession.SessionTreeNode{
				treeNode("root", nil, "user"),
				hidden,
				treeNode("turn", strPtr("harness"), "user"),
			},
			LeafID: strPtr("turn"),
		}
		rows := coresession.TreeRows(view)
		if len(rows) != 2 || rows[0].ID != "root" || rows[1].ID != "turn" {
			t.Fatalf("rows = %+v", rows)
		}
		if rows[1].Depth != 1 {
			t.Fatalf("depth = %d, want 1", rows[1].Depth)
		}
	})

	t.Run("keeps the log order of siblings", func(t *testing.T) {
		view := coresession.SessionTreeView{
			Nodes: []coresession.SessionTreeNode{
				treeNode("root", nil, "user"),
				treeNode("z", strPtr("root"), "user"),
				treeNode("a", strPtr("root"), "user"),
			},
			LeafID: strPtr("a"),
		}
		rows := coresession.TreeRows(view)
		if len(rows) != 3 || rows[0].ID != "root" || rows[1].ID != "z" || rows[2].ID != "a" {
			t.Fatalf("rows = %+v", rows)
		}
	})
}

func TestCollapseAtCompaction(t *testing.T) {
	t.Run("drops what the summary covers and keeps the summary", func(t *testing.T) {
		summary := treeItem("assistant", "brief")
		summary.ConversationSummary = "brief"
		kept := []core.ChatHistoryItem{treeItem("user", "after"), treeItem("assistant", "answer")}
		input := append([]core.ChatHistoryItem{treeItem("user", "before"), summary}, kept...)
		got := coresession.CollapseAtCompaction(input)
		if len(got) != len(kept)+1 || got[0].ConversationSummary != "brief" || got[1].Message.Content != "after" || got[2].Message.Content != "answer" {
			t.Fatalf("CollapseAtCompaction = %+v", got)
		}
	})

	t.Run("keeps the whole chain when nothing was compacted", func(t *testing.T) {
		chain := []core.ChatHistoryItem{treeItem("user", "one"), treeItem("assistant", "two")}
		got := coresession.CollapseAtCompaction(chain)
		if len(got) != 2 || got[0].Message.Content != "one" || got[1].Message.Content != "two" {
			t.Fatalf("CollapseAtCompaction = %+v", got)
		}
	})
}

func TestSessionTreeTracker(t *testing.T) {
	t.Run("chains records that predate the tree fields", func(t *testing.T) {
		tree := coresession.NewSessionTreeTracker(true)
		tree.Message("m1", nil, treeItem("user", "one"), "t1")
		// 没有 parentId 的记录挂到当前叶子，而不是开第二个根。
		tree.Message("m2", nil, treeItem("assistant", "two"), "t2")
		tree.Message("m3", nil, treeItem("user", "three"), "t3")

		ids, ok := tree.PathIDS(nil)
		if !ok || len(ids) != 3 || ids[0] != "m1" || ids[1] != "m2" || ids[2] != "m3" {
			t.Fatalf("PathIDS = %v, %v", ids, ok)
		}
		if leaf := tree.LeafID(); leaf == nil || *leaf != "m3" {
			t.Fatalf("LeafID = %v", leaf)
		}
		nodes := tree.View().Nodes
		if len(nodes) != 3 || nodes[0].ParentID != nil || nodes[1].ParentID == nil || *nodes[1].ParentID != "m1" || nodes[2].ParentID == nil || *nodes[2].ParentID != "m2" {
			t.Fatalf("nodes = %+v", nodes)
		}
	})

	t.Run("keeps an abandoned branch as nodes the chain no longer shows", func(t *testing.T) {
		tree := coresession.NewSessionTreeTracker(true)
		tree.Message("m1", nil, treeItem("user", "one"), "t1")
		tree.Message("m2", strPtr("m1"), treeItem("assistant", "two"), "t2")
		tree.Rewind(strPtr("m1"))
		tree.Message("m3", strPtr("m1"), treeItem("assistant", "two again"), "t3")

		ids, _ := tree.PathIDS(nil)
		if len(ids) != 2 || ids[0] != "m1" || ids[1] != "m3" {
			t.Fatalf("PathIDS = %v", ids)
		}
		if tree.Size() != 3 {
			t.Fatalf("size = %d, want 3", tree.Size())
		}
		if parent, ok := tree.ParentOf("m2"); !ok || parent == nil || *parent != "m1" {
			t.Fatalf("ParentOf(m2) = %v, %v", parent, ok)
		}
		if item := tree.Item("m2"); item == nil || item.Message.Content != "two" {
			t.Fatalf("Item(m2) = %+v", item)
		}
	})

	t.Run("rebuilds the history a checkout names", func(t *testing.T) {
		tree := coresession.NewSessionTreeTracker(true)
		tree.Message("m1", nil, treeItem("user", "one"), "t1")
		tree.Message("m2", strPtr("m1"), treeItem("assistant", "two"), "t2")
		tree.Message("m3", strPtr("m2"), treeItem("user", "three"), "t3")
		tree.Checkout(strPtr("m2"))

		if leaf := tree.LeafID(); leaf == nil || *leaf != "m2" {
			t.Fatalf("LeafID = %v", leaf)
		}
		history, ok := tree.HistoryAt(nil)
		if !ok || len(history) != 2 || history[0].Message.Content != "one" || history[1].Message.Content != "two" {
			t.Fatalf("HistoryAt = %+v, %v", history, ok)
		}
		view := tree.View()
		if view.LeafID == nil || *view.LeafID != "m2" {
			t.Fatalf("view.LeafID = %v", view.LeafID)
		}
	})

	t.Run("marks the summary a checkout carried", func(t *testing.T) {
		tree := coresession.NewSessionTreeTracker(true)
		tree.Message("m1", nil, treeItem("user", "one"), "t1")
		tree.Message("m2", strPtr("m1"), treeItem("assistant", "brief"), "t2")
		tree.Checkout(strPtr("m2"))
		tree.MarkBranchSummary("m2")

		if !tree.View().Nodes[1].BranchSummary {
			t.Fatalf("node[1].BranchSummary = false, want true")
		}
	})

	t.Run("keeps only previews when items are not asked for", func(t *testing.T) {
		tree := coresession.NewSessionTreeTracker(false)
		tree.Message("m1", nil, treeItem("user", "one"), "t1")

		if tree.Item("m1") != nil {
			t.Fatalf("Item = %+v, want nil", tree.Item("m1"))
		}
		if _, ok := tree.HistoryAt(nil); ok {
			t.Fatalf("HistoryAt ok = true, want false")
		}
		if got := tree.View().Nodes[0].Preview; got != "one" {
			t.Fatalf("preview = %q", got)
		}
	})

	t.Run("collapses a chain at its compaction summary", func(t *testing.T) {
		tree := coresession.NewSessionTreeTracker(true)
		tree.Message("m1", nil, treeItem("user", "old"), "t1")
		tree.Message("m2", strPtr("m1"), treeItem("assistant", "older"), "t2")
		summary := treeItem("assistant", "brief")
		summary.ConversationSummary = "brief"
		tree.Message("m3", strPtr("m2"), summary, "t3")

		history, ok := tree.HistoryAt(nil)
		if !ok || len(history) != 1 || history[0].Message.Content != "brief" {
			t.Fatalf("HistoryAt = %+v, %v", history, ok)
		}
	})

	t.Run("answers parentsOf from a view", func(t *testing.T) {
		view := coresession.SessionTreeView{
			Nodes:  []coresession.SessionTreeNode{treeNode("root", nil, "user"), treeNode("a", strPtr("root"), "user")},
			LeafID: strPtr("a"),
		}
		parents := coresession.ParentsOf(view)
		if parent := parents["a"]; parent == nil || *parent != "root" {
			t.Fatalf("parents[a] = %v", parent)
		}
	})
}
