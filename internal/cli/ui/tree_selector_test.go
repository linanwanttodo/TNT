// 会话树选择器测试：条目渲染、当前标记、说明标签、Enter/d 选择与 Esc 关闭。
// 来源：extensions/cli/src/ui/TreeSelector.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/session"
)

func treeTestNode(id string, parentID *string, overrides session.SessionTreeNode) session.SessionTreeNode {
	node := session.SessionTreeNode{
		ID:       id,
		ParentID: parentID,
		Role:     "user",
		Preview:  "preview " + id,
	}
	if overrides.Role != "" {
		node.Role = overrides.Role
	}
	if overrides.Preview != "" {
		node.Preview = overrides.Preview
	}
	node.Compaction = overrides.Compaction
	node.BranchSummary = overrides.BranchSummary
	node.Hidden = overrides.Hidden
	return node
}

func strPtr(s string) *string { return &s }

func treeFixture() session.SessionTreeView {
	leafID := "a2"
	return session.SessionTreeView{
		Nodes: []session.SessionTreeNode{
			treeTestNode("root", nil, session.SessionTreeNode{Preview: "first question"}),
			treeTestNode("a1", strPtr("root"), session.SessionTreeNode{Role: "assistant", Preview: "first answer"}),
			treeTestNode("a2", strPtr("a1"), session.SessionTreeNode{Preview: "follow-up"}),
			treeTestNode("b1", strPtr("root"), session.SessionTreeNode{Role: "assistant", Preview: "the other answer"}),
		},
		LeafID: &leafID,
	}
}

func rowWith(lines []string, substr string) string {
	for _, line := range lines {
		if strings.Contains(line, substr) {
			return line
		}
	}
	return ""
}

func TestTreeSelectorDrawsEntries(t *testing.T) {
	sel := NewTreeSelector(TreeSelectorOptions{
		LoadTree:        func() *session.SessionTreeView { v := treeFixture(); return &v },
		OnExit:          func() {},
		OnSelect:        func(string, BranchMove) {},
		TerminalRows:    24,
		TerminalColumns: 80,
	})
	lines := sel.Lines()
	frame := strings.Join(lines, "\n")
	for _, want := range []string{"Session tree", "first answer", "follow-up", "the other answer", "(current)"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
	marker := tuiSymbols().selected
	currentLine := rowWith(lines, "(current)")
	if currentLine == "" || !strings.Contains(currentLine, marker) {
		t.Fatalf("cursor not on current line: %q", currentLine)
	}
}

func TestTreeSelectorLabelsCompactionAndBranchSummary(t *testing.T) {
	view := session.SessionTreeView{
		Nodes: []session.SessionTreeNode{
			treeTestNode("root", nil, session.SessionTreeNode{Compaction: true, Role: "assistant"}),
			treeTestNode("b", strPtr("root"), session.SessionTreeNode{BranchSummary: true, Role: "assistant"}),
		},
	}
	sel := NewTreeSelector(TreeSelectorOptions{
		LoadTree:        func() *session.SessionTreeView { return &view },
		TerminalRows:    24,
		TerminalColumns: 80,
	})
	frame := strings.Join(sel.Lines(), "\n")
	if !strings.Contains(frame, "branch summary") || !strings.Contains(frame, "compaction summary") {
		t.Fatalf("frame:\n%s", frame)
	}
}

func TestTreeSelectorEnterAndKeys(t *testing.T) {
	selected := []string{}
	mode := []BranchMove{}
	exited := 0
	sel := NewTreeSelector(TreeSelectorOptions{
		LoadTree:        func() *session.SessionTreeView { v := treeFixture(); return &v },
		OnExit:          func() { exited++ },
		OnSelect:        func(id string, m BranchMove) { selected = append(selected, id); mode = append(mode, m) },
		TerminalRows:    24,
		TerminalColumns: 80,
	})
	// 初始选中当前条目 a2。
	sel.HandleKey("", InputKey{Name: "enter"})
	if len(selected) != 1 || selected[0] != "a2" || mode[0] != BranchMoveSwitch {
		t.Fatalf("select = %v %v", selected, mode)
	}
	// 下移后应落在兄弟回答 b1。
	sel.HandleKey("", InputKey{Name: "down"})
	sel.HandleKey("", InputKey{Name: "enter"})
	if len(selected) != 2 || selected[1] != "b1" {
		t.Fatalf("select = %v", selected)
	}
	// d 派生。
	sel.HandleKey("d", InputKey{Name: "d", Insertable: true})
	if len(selected) != 3 || selected[2] != "b1" || mode[2] != BranchMoveDerive {
		t.Fatalf("select = %v %v", selected, mode)
	}
	sel.HandleKey("", InputKey{Name: "escape"})
	if exited != 1 {
		t.Fatalf("exited = %d", exited)
	}
}

func TestTreeSelectorEmptyAndBroken(t *testing.T) {
	empty := session.SessionTreeView{Nodes: []session.SessionTreeNode{}}
	sel := NewTreeSelector(TreeSelectorOptions{
		LoadTree:        func() *session.SessionTreeView { return &empty },
		TerminalRows:    24,
		TerminalColumns: 80,
	})
	if !strings.Contains(strings.Join(sel.Lines(), "\n"), "no entries") {
		t.Fatalf("frame:\n%s", strings.Join(sel.Lines(), "\n"))
	}

	broken := NewTreeSelector(TreeSelectorOptions{
		LoadTree: func() *session.SessionTreeView {
			panic("transcript is gone")
		},
		TerminalRows:    24,
		TerminalColumns: 80,
	})
	if !strings.Contains(strings.Join(broken.Lines(), "\n"), "no entries") {
		t.Fatalf("frame:\n%s", strings.Join(broken.Lines(), "\n"))
	}
}
