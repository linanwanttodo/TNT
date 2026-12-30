// 命令输入提示：命令等待标准输入时替换输入框，Enter 回传、Esc 取消；密码提示遮蔽输入。
//
// 来源：extensions/cli/src/ui/components/CommandInputPrompt.tsx
package components

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// Key 是归一化后的按键，字段语义与 Ink 的 Key 对象一致。
// 同一包内多个交互组件共用。
type Key struct {
	Escape     bool
	Ctrl       bool
	Meta       bool
	Return     bool
	Backspace  bool
	Delete     bool
	UpArrow    bool
	DownArrow  bool
	LeftArrow  bool
	RightArrow bool
	Tab        bool
	ShiftTab   bool
	Shift      bool
}

// CommandInputPromptProps 是命令输入提示的属性。
type CommandInputPromptProps struct {
	Request  coreservices.CommandInputRequest
	OnAnswer func(requestId string, value string)
	OnCancel func(requestId string)
}

// CommandInputPrompt 是命令输入提示的状态模型。
type CommandInputPrompt struct {
	Props     CommandInputPromptProps
	Value     string
	submitted bool
	requestID string
}

// NewCommandInputPrompt 创建提示模型。
func NewCommandInputPrompt(props CommandInputPromptProps) *CommandInputPrompt {
	return &CommandInputPrompt{Props: props, requestID: props.Request.RequestID}
}

// Submitted 报告是否已提交/取消（提交后组件返回 null）。
func (c *CommandInputPrompt) Submitted() bool { return c.submitted }

// syncRequest 在 requestId 变化时清空输入与提交状态（对应 useEffect）。
func (c *CommandInputPrompt) syncRequest() {
	if c.requestID != c.Props.Request.RequestID {
		c.requestID = c.Props.Request.RequestID
		c.Value = ""
		c.submitted = false
	}
}

// HandleKey 处理一次按键。
func (c *CommandInputPrompt) HandleKey(input string, key Key) {
	c.syncRequest()
	if c.submitted {
		return
	}
	if key.Escape || (key.Ctrl && input == "c") {
		c.submitted = true
		if c.Props.OnCancel != nil {
			c.Props.OnCancel(c.Props.Request.RequestID)
		}
		return
	}
	if key.Return {
		c.submitted = true
		if c.Props.OnAnswer != nil {
			c.Props.OnAnswer(c.Props.Request.RequestID, c.Value)
		}
		return
	}
	if key.Backspace || key.Delete {
		runes := []rune(c.Value)
		if len(runes) > 0 {
			c.Value = string(runes[:len(runes)-1])
		}
		return
	}
	if key.Ctrl || key.Meta || key.Tab || key.UpArrow || key.DownArrow || key.LeftArrow || key.RightArrow {
		return
	}
	if input != "" {
		c.Value += input
	}
}

// Render 渲染命令输入提示；已提交时返回空串。
func (c *CommandInputPrompt) Render() string {
	c.syncRequest()
	if c.submitted {
		return ""
	}
	theme := compDefaultTheme
	syms := compSymbols()
	request := c.Props.Request
	shown := compSanitizeTerminalText(c.Value)
	if request.Masked {
		shown = strings.Repeat("\u2022", compRuneLen(c.Value))
	}
	title := i18n.T("commandInput.title", nil)
	hint := i18n.T("commandInput.hint", nil)
	if request.Masked {
		title = i18n.T("commandInput.secretTitle", nil)
		hint = i18n.T("commandInput.secretHint", nil)
	}
	lines := make([]string, 0, 8)
	lines = append(lines, compStyle("? ", theme.Accent, "", true, false, false, false, false)+compStyle(title, "", "", true, false, false, false, false))
	lines = append(lines, "")
	lines = append(lines, "  "+compStyle(syms.Selected+" ", theme.Accent, "", false, false, false, false, false)+compStyle(compSanitizeTerminalText(request.Prompt), "", "", true, false, false, false, false))
	if request.Command != "" {
		lines = append(lines, "")
		lines = append(lines, "  "+compStyle(i18n.T("commandInput.command", map[string]any{"command": compSanitizeTerminalText(request.Command)}), "gray", "", false, false, false, false, true))
	}
	lines = append(lines, "")
	lines = append(lines, "  "+compStyle("> ", theme.Accent, "", false, false, false, false, false)+shown+compStyle("▊", "gray", "", false, false, false, false, false))
	lines = append(lines, "")
	lines = append(lines, "  "+compStyle(hint, "gray", "", false, false, false, false, true))
	return strings.Join(lines, "\n")
}
