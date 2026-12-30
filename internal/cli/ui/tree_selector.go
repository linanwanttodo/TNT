// 会话树选择器：列出 transcript 的全部条目（包括不在当前对话上的分叉），
// Enter 从所选条目继续，d 在该处派生新分支。
//
// 来源：extensions/cli/src/ui/TreeSelector.tsx
package ui

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// BranchMove 是继续会话的方式。
type BranchMove string

const (
	BranchMoveSwitch BranchMove = "switch"
	BranchMoveDerive BranchMove = "derive"
)

// TreeSelectorOptions 注入加载器、回调与终端尺寸。
type TreeSelectorOptions struct {
	LoadTree        func() *session.SessionTreeView
	OnExit          func()
	OnSelect        func(entryID string, mode BranchMove)
	TerminalRows    int
	TerminalColumns int
}

// TreeSelector 是会话树选择器模型。
type TreeSelector struct {
	opts TreeSelectorOptions

	rows          []session.SessionTreeRow
	loading       bool
	selectedIndex int
	busy          bool
}

// NewTreeSelector 创建选择器并立即加载树；读取失败时按空树处理。
func NewTreeSelector(opts TreeSelectorOptions) *TreeSelector {
	s := &TreeSelector{opts: opts, loading: true}
	if opts.LoadTree != nil {
		func() {
			defer func() {
				if recover() != nil {
					s.rows = nil
				}
			}()
			loaded := opts.LoadTree()
			if loaded != nil {
				s.rows = session.TreeRows(*loaded)
			}
		}()
	}
	current := -1
	for i, row := range s.rows {
		if row.Current {
			current = i
			break
		}
	}
	if current >= 0 {
		s.selectedIndex = current
	} else {
		s.selectedIndex = len(s.rows) - 1
	}
	if s.selectedIndex < 0 {
		s.selectedIndex = 0
	}
	s.loading = false
	return s
}

// Rows 返回已加载的行（测试用）。
func (s *TreeSelector) Rows() []session.SessionTreeRow { return s.rows }

// SelectedIndex 返回当前选中下标。
func (s *TreeSelector) SelectedIndex() int { return s.selectedIndex }

// IsLoading 报告是否仍在加载。
func (s *TreeSelector) IsLoading() bool { return s.loading }

func (s *TreeSelector) visibleRows() int {
	v := s.opts.TerminalRows - 8
	if v < 3 {
		v = 3
	}
	return v
}

func (s *TreeSelector) scrollOffset() int {
	visible := s.visibleRows()
	if len(s.rows) <= visible {
		return 0
	}
	offset := s.selectedIndex - visible + 1
	if offset < 0 {
		offset = 0
	}
	max := len(s.rows) - visible
	if offset > max {
		offset = max
	}
	return offset
}

func (s *TreeSelector) move(mode BranchMove) {
	if s.selectedIndex < 0 || s.selectedIndex >= len(s.rows) || s.busy {
		return
	}
	row := s.rows[s.selectedIndex]
	s.busy = true
	defer func() { s.busy = false }()
	if s.opts.OnSelect != nil {
		s.opts.OnSelect(row.ID, mode)
	}
}

// HandleKey 处理一个按键；返回是否消费。
func (s *TreeSelector) HandleKey(input string, key InputKey) bool {
	if s.busy {
		return false
	}
	if key.Name == "escape" || (key.Ctrl && input == "c") {
		if s.opts.OnExit != nil {
			s.opts.OnExit()
		}
		return true
	}
	if key.Name == "up" || input == "k" {
		if s.selectedIndex > 0 {
			s.selectedIndex--
		} else {
			s.selectedIndex = len(s.rows) - 1
		}
		if s.selectedIndex < 0 {
			s.selectedIndex = 0
		}
		return true
	}
	if key.Name == "down" || input == "j" {
		if s.selectedIndex < len(s.rows)-1 {
			s.selectedIndex++
		} else {
			s.selectedIndex = 0
		}
		return true
	}
	if key.Name == "enter" {
		s.move(BranchMoveSwitch)
		return true
	}
	if input == "d" {
		s.move(BranchMoveDerive)
		return true
	}
	return false
}

func treeRowLabel(row session.SessionTreeRow) string {
	if row.Node.BranchSummary {
		return i18n.T("tree.branchSummary", nil)
	}
	if row.Node.Compaction {
		return i18n.T("tree.compaction", nil)
	}
	return row.Node.Role
}

// Lines 返回当前帧的逐行文本。
func (s *TreeSelector) Lines() []string {
	if s.loading {
		return []string{i18n.T("tree.loading", nil)}
	}
	if len(s.rows) == 0 {
		return []string{i18n.T("tree.empty", nil), i18n.T("session.pressEsc", nil)}
	}
	marker := tuiSymbols().selected
	offset := s.scrollOffset()
	end := offset + s.visibleRows()
	if end > len(s.rows) {
		end = len(s.rows)
	}
	shown := s.rows[offset:end]

	lines := []string{
		fmt.Sprintf("%s (%d/%d)", i18n.T("tree.title", nil), s.selectedIndex+1, len(s.rows)),
		i18n.T("tree.hint", nil),
		" ",
	}
	for _, row := range shown {
		selected := row.ID == s.rows[s.selectedIndex].ID
		cursor := "  "
		if selected {
			cursor = marker + " "
		}
		preview := row.Node.Preview
		if preview == "" {
			preview = "-"
		}
		line := cursor + row.Prefix + "[" + treeRowLabel(row) + "] " + preview
		if row.Current {
			line += " (" + i18n.T("tree.current", nil) + ")"
		}
		lines = append(lines, line)
	}
	return lines
}
