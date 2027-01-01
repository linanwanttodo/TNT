// 按键命令匹配：把 lo18Key 转成 key.Key，用 KeyMatchers 判断命令。
// 来源：extensions/cli/src/ui/hooks/useKeyMatchers.tsx、UserInput.tsx 的按键分发
package ui

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui/key"
)

func (c *TUIChat) matchers() key.KeyMatchers {
	if c.KeyMatchers != nil {
		return c.KeyMatchers
	}
	return key.DefaultKeyMatchers
}

// keyObject 把内部按键结构还原成匹配器使用的 key.Key。
func (c *TUIChat) keyObject(input string, k lo18Key) key.Key {
	name := ""
	switch {
	case k.Escape:
		name = "escape"
	case k.Return:
		name = "enter"
	case k.UpArrow:
		name = "up"
	case k.DownArrow:
		name = "down"
	case k.LeftArrow:
		name = "left"
	case k.RightArrow:
		name = "right"
	case k.Home:
		name = "home"
	case k.End:
		name = "end"
	case k.PageUp:
		name = "pageup"
	case k.PageDown:
		name = "pagedown"
	case k.Tab:
		name = "tab"
	case k.Backspace:
		name = "backspace"
	case k.Delete:
		name = "delete"
	case input == " ":
		name = "space"
	case input != "":
		name = strings.ToLower(input)
	}
	return key.Key{
		Name:       name,
		Shift:      k.Shift,
		Alt:        k.Meta,
		Ctrl:       k.Ctrl,
		Insertable: !k.Ctrl && !k.Meta && input != "",
		Sequence:   input,
	}
}

func (c *TUIChat) matchesCommand(command key.Command, input string, k lo18Key) bool {
	matcher, ok := c.matchers()[command]
	if !ok || matcher == nil {
		return false
	}
	return matcher(c.keyObject(input, k))
}

// historySearchStart 打开增量历史搜索，用当前输入作为初始查询。
func (c *TUIChat) historySearchStart() {
	query := c.InputBuffer
	c.historySearchActive = true
	c.historySearchOriginal = query
	c.historySearchQuery = query
	c.historySearchRefresh(query)
}

func (c *TUIChat) historySearchRefresh(fallback string) {
	entries := c.inputHistory().SearchMatches(c.historySearchQuery)
	matches := make([]string, 0, len(entries))
	for _, entry := range entries {
		matches = append(matches, entry.Text)
	}
	c.historySearchMatches = matches
	c.historySearchIndex = 0
	if len(matches) > 0 {
		c.setInput(matches[0])
		c.inputBuffer().SetCursor(len([]rune(matches[0])))
	} else {
		c.setInput(fallback)
	}
}

func (c *TUIChat) historySearchClose(kept string) {
	c.historySearchActive = false
	c.historySearchQuery = ""
	c.historySearchMatches = nil
	c.historySearchOriginal = ""
	c.setInput(kept)
}

// handleHistorySearchKey 处理搜索模式下的按键；返回 true 表示已消费。
func (c *TUIChat) handleHistorySearchKey(input string, k lo18Key) bool {
	if !c.historySearchActive {
		return false
	}
	switch {
	case k.Escape:
		c.historySearchClose(c.historySearchOriginal)
	case k.Return:
		c.historySearchClose(c.InputBuffer)
	case k.UpArrow:
		if c.historySearchIndex > 0 {
			c.historySearchIndex--
			c.setInput(c.historySearchMatches[c.historySearchIndex])
		}
	case k.DownArrow:
		if c.historySearchIndex < len(c.historySearchMatches)-1 {
			c.historySearchIndex++
			c.setInput(c.historySearchMatches[c.historySearchIndex])
		}
	case k.Backspace:
		runes := []rune(c.historySearchQuery)
		if len(runes) > 0 {
			c.historySearchQuery = string(runes[:len(runes)-1])
			c.historySearchRefresh(c.historySearchOriginal)
		}
	case !k.Ctrl && !k.Meta && input != "":
		c.historySearchQuery += input
		c.historySearchRefresh(c.historySearchOriginal)
	}
	return true
}
