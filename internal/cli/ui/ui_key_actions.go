// 控制键动作：清屏、退出、队列消息与行尾删除。
// 来源：extensions/cli/src/ui/hooks/useUserInput.ts 与 components/text-buffer.ts
package ui

import "os"

func (c *TUIChat) clearScreen() {
	_, _ = os.Stdout.WriteString("\x1b[2J\x1b[H")
}

func (c *TUIChat) requestExit() {
	if c.OnExit != nil {
		c.OnExit()
		return
	}
	c.exitRequested = true
}

// ConsumeExitRequest 返回并清除退出请求。
func (c *TUIChat) ConsumeExitRequest() bool {
	requested := c.exitRequested
	c.exitRequested = false
	return requested
}

func (c *TUIChat) dropQueuedMessage() {
	if len(c.QueuedMessages) == 0 {
		return
	}
	c.QueuedMessages = c.QueuedMessages[:len(c.QueuedMessages)-1]
}

func (c *TUIChat) restoreQueuedMessage() {
	if len(c.QueuedMessages) == 0 {
		return
	}
	last := c.QueuedMessages[len(c.QueuedMessages)-1]
	c.QueuedMessages = c.QueuedMessages[:len(c.QueuedMessages)-1]
	c.setInput(last)
}

// deleteToLineEnd 删除光标到当前行行尾的内容（Ctrl+K）。
func (c *TUIChat) deleteToLineEnd() {
	runes := []rune(c.InputBuffer)
	cursor := c.inputBuffer().Cursor()
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(runes) {
		cursor = len(runes)
	}
	end := cursor
	for end < len(runes) && runes[end] != '\n' {
		end++
	}
	if end == cursor {
		return
	}
	updated := string(runes[:cursor]) + string(runes[end:])
	c.setInput(updated)
	c.inputBuffer().SetCursor(cursor)
}
