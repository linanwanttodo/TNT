// Package contexts 提供 TUI 各视图之间共享的轻量状态控制器。
//
// The live agent bar sits right above the composer, so its rows are reachable
// from the same keys the composer already owns: arrows move the highlight and
// Enter opens the row. The bar knows which rows exist and what opening one
// means; the composer knows when the input is empty enough to lend the keys.
// This controller is the hand-off between the two.
//
// 来源：extensions/cli/src/ui/contexts/SubagentBarContext.tsx
package contexts

import (
	"errors"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// SubagentBarController 是 TS 的 SubagentBarController 接口在 Go 里的状态对象。
type SubagentBarController struct {
	mu        sync.Mutex
	selected  string
	hasSelect bool
	rows      []string
	open      func(id string)
}

// NewSubagentBarController 创建一个未选中任何行的控制器（对应 Provider 内部状态）。
func NewSubagentBarController() *SubagentBarController {
	return &SubagentBarController{}
}

// SelectedID 返回当前高亮行 id；没有高亮时 ok 为 false（对应 selectedId === null）。
func (c *SubagentBarController) SelectedID() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hasSelect {
		return "", false
	}
	return c.selected, true
}

// SetRows 设置当前绘制的行（自上而下）；选中的行消失时清除高亮。
func (c *SubagentBarController) SetRows(ids []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rows = append([]string(nil), ids...)
	if c.hasSelect {
		found := false
		for _, id := range c.rows {
			if id == c.selected {
				found = true
				break
			}
		}
		if !found {
			c.hasSelect = false
			c.selected = ""
		}
	}
}

// SetOpenHandler 替换打开某行的处理函数，可为 nil。
func (c *SubagentBarController) SetOpenHandler(open func(id string)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.open = open
}

// Move 把高亮移动一行；没有行可移动时返回 false。
func (c *SubagentBarController) Move(delta int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.rows) == 0 {
		return false
	}
	at := -1
	if c.hasSelect {
		for i, id := range c.rows {
			if id == c.selected {
				at = i
				break
			}
		}
	}
	var next int
	if at < 0 {
		// Starting from nothing, Down lands on the first row and Up on the last,
		// which is how a list under a cursor behaves.
		if delta > 0 {
			next = 0
		} else {
			next = len(c.rows) - 1
		}
	} else {
		n := len(c.rows)
		next = ((at+delta)%n + n) % n
	}
	c.selected = c.rows[next]
	c.hasSelect = true
	return true
}

// Confirm 打开当前高亮行；没有高亮时返回 false。
func (c *SubagentBarController) Confirm() bool {
	c.mu.Lock()
	if !c.hasSelect {
		c.mu.Unlock()
		return false
	}
	current := c.selected
	open := c.open
	c.mu.Unlock()
	if open != nil {
		open(current)
	}
	return true
}

// Clear 丢弃高亮，把按键交还输入框。
func (c *SubagentBarController) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hasSelect = false
	c.selected = ""
}

// UseSubagentBar 对应 TS 的 useSubagentBar：控制器缺失时返回 i18n 错误。
func UseSubagentBar(controller *SubagentBarController) (*SubagentBarController, error) {
	if controller == nil {
		return nil, errors.New(i18n.T("ui.subagentBarProvider", nil))
	}
	return controller, nil
}

// UseSubagentBarOptional 对应 TS 的 useSubagentBarOptional：缺失时返回 nil。
func UseSubagentBarOptional(controller *SubagentBarController) *SubagentBarController {
	return controller
}
