// 思考过程块：流式时展开显示，结束后默认折叠成提示行，点击单独块切换展开；
// Ctrl+O 的全局偏好默认为所有已结束块决定初始状态。
//
// 来源：extensions/cli/src/ui/components/ThinkingMessage.tsx
package ui

import (
	"strings"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

func formatThoughtDuration(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	return coreutil.FormatThinkingDuration(ms, "en")
}

// ThinkingMessageProps 是思考块的输入。
type ThinkingMessageProps struct {
	Thought     string
	IsStreaming bool
	// DurationMs 是思考耗时；折叠时显示 Thought for <duration>。
	DurationMs *int64
}

// NormalizeThoughtLines 规范化思考文本：去掉行尾空白、保留段落空行，
// 连续空行折叠为一行并去掉开头/结尾空行。
func NormalizeThoughtLines(raw string) []string {
	if raw == "" {
		return nil
	}
	lines := []string{}
	previousBlank := false
	for _, source := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		line := strings.TrimRight(source, " \t\r\n\v\f")
		if strings.TrimSpace(line) == "" {
			if len(lines) > 0 && !previousBlank {
				lines = append(lines, "")
			}
			previousBlank = true
			continue
		}
		lines = append(lines, line)
		previousBlank = false
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// ThinkingMessage 是思考块的视图状态。
type ThinkingMessage struct {
	Props    ThinkingMessageProps
	Override *bool
}

// NewThinkingMessage 创建思考块状态。
func NewThinkingMessage(props ThinkingMessageProps) *ThinkingMessage {
	return &ThinkingMessage{Props: props}
}

// Expanded 返回当前是否展开：单块覆盖优先，其次是流式或全局偏好。
func (m *ThinkingMessage) Expanded() bool {
	if m.Override != nil {
		return *m.Override
	}
	return m.Props.IsStreaming || IsReasoningExpanded()
}

// Click 切换当前块的展开状态。
func (m *ThinkingMessage) Click() {
	next := !m.Expanded()
	m.Override = &next
}

// Render 渲染思考块文本行；无内容时返回 nil。
func (m *ThinkingMessage) Render() []string {
	lines := NormalizeThoughtLines(uiutils.SanitizeTerminalText(m.Props.Thought))
	if len(lines) == 0 {
		return nil
	}
	if !m.Expanded() {
		label := i18n.T("ui.thought", nil)
		if m.Props.IsStreaming {
			label = i18n.T("ui.thinking", nil)
		} else if m.Props.DurationMs != nil {
			label = i18n.T("ui.thoughtFor", map[string]any{"duration": formatThoughtDuration(*m.Props.DurationMs)})
		}
		return []string{tuiStyle(label, tuiTheme().Text.Secondary, false, false, true)}
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			out = append(out, " ")
		} else {
			out = append(out, line)
		}
	}
	return out
}
