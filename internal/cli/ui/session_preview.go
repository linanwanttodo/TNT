// 会话预览面板：完整展示一段对话历史，按视口高度裁剪并支持 PageUp/PageDown 滚动。
// 同时包含终端控制序列清理与滚动条几何计算（TS 在 utils/ 下，Go 侧合并为同包私有 helper）。
//
// 来源：extensions/cli/src/ui/SessionPreview.tsx
package ui

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ScrollbarGeometry 是滚动条在单列轨道上的位置。
type ScrollbarGeometry struct {
	Scrollable  bool
	TrackHeight int
	ThumbTop    int
	ThumbHeight int
}

// scrollbarGeometry 按视口/内容比例计算滑块长度与位置，与 TS 实现一致。
func scrollbarGeometry(scrollTop, viewportHeight, contentHeight int) ScrollbarGeometry {
	if viewportHeight <= 0 || contentHeight <= viewportHeight {
		track := viewportHeight
		if track < 0 {
			track = 0
		}
		return ScrollbarGeometry{Scrollable: false, TrackHeight: track}
	}
	trackHeight := viewportHeight
	thumbHeight := (viewportHeight * viewportHeight) / contentHeight
	if (viewportHeight*viewportHeight)%contentHeight*2 >= contentHeight {
		thumbHeight++
	}
	if thumbHeight < 1 {
		thumbHeight = 1
	}
	maxScroll := contentHeight - viewportHeight
	scroll := scrollTop
	if scroll < 0 {
		scroll = 0
	}
	unclamped := ((trackHeight - thumbHeight) * scroll) / maxScroll
	thumbTop := unclamped
	if thumbTop < 0 {
		thumbTop = 0
	}
	if thumbTop > trackHeight-thumbHeight {
		thumbTop = trackHeight - thumbHeight
	}
	return ScrollbarGeometry{Scrollable: true, TrackHeight: trackHeight, ThumbTop: thumbTop, ThumbHeight: thumbHeight}
}

// renderScrollBarColumn 把几何转成单列字符轨道；不可滚动时返回空串。
func renderScrollBarColumn(geometry ScrollbarGeometry) string {
	if !geometry.Scrollable {
		return ""
	}
	var builder strings.Builder
	for row := 0; row < geometry.TrackHeight; row++ {
		if row >= geometry.ThumbTop && row < geometry.ThumbTop+geometry.ThumbHeight {
			builder.WriteString("█")
		} else {
			builder.WriteString("│")
		}
	}
	return builder.String()
}

// sanitizeTerminalText 去掉会操纵终端的控制序列，只保留 SGR 颜色与换行/制表符。
func sanitizeTerminalText(text string) string {
	var out strings.Builder
	runes := []rune(text)
	index := 0
	for index < len(runes) {
		code := runes[index]
		if code == 0x1b {
			index = consumeEscapeSequence(runes, index, &out)
			continue
		}
		if code == '\n' || code == '\t' {
			out.WriteRune(code)
			index++
			continue
		}
		if code < 0x20 || code == 0x7f {
			index++
			continue
		}
		out.WriteRune(code)
		index++
	}
	return out.String()
}

func isCSIParameter(code rune) bool    { return code >= 0x30 && code <= 0x3f }
func isCSIIntermediate(code rune) bool { return code >= 0x20 && code <= 0x2f }

func consumeEscapeSequence(runes []rune, start int, out *strings.Builder) int {
	length := len(runes)
	if start+1 >= length {
		return length
	}
	kind := runes[start+1]
	if kind == '[' {
		index := start + 2
		for index < length && isCSIParameter(runes[index]) {
			index++
		}
		for index < length && isCSIIntermediate(runes[index]) {
			index++
		}
		if index >= length {
			return length
		}
		if runes[index] == 'm' {
			out.WriteString(string(runes[start : index+1]))
		}
		return index + 1
	}
	if kind == ']' || kind == 'P' || kind == '_' || kind == '^' || kind == 'X' {
		index := start + 2
		for index < length {
			if runes[index] == 0x07 {
				return index + 1
			}
			if runes[index] == 0x1b {
				if index+1 < length && runes[index+1] == '\\' {
					return index + 2
				}
				return length
			}
			index++
		}
		return length
	}
	if kind == '(' || kind == ')' || kind == '#' || kind == '%' {
		if start+3 < length {
			return start + 3
		}
		return length
	}
	return start + 2
}

// formatMessageContentText 从消息内容里取文本：字符串原样，数组取第一个 text 片段。
func formatMessageContentText(content any) string {
	switch typed := content.(type) {
	case nil:
		return i18n.T("session.unknownContent", nil)
	case string:
		return typed
	case []any:
		for _, part := range typed {
			if partMap, ok := part.(map[string]any); ok {
				if partMap["type"] == "text" {
					if text, ok := partMap["text"].(string); ok {
						return text
					}
				}
			}
		}
		return i18n.T("ui.multimodalMessage", nil)
	default:
		return i18n.T("session.unknownContent", nil)
	}
}

// SessionPreview 是会话预览的状态与渲染。
type SessionPreview struct {
	ChatHistory    []core.ChatHistoryItem
	SessionTitle   string
	ViewportHeight int
	scrollTop      int
}

type previewMessage struct {
	role    string
	content string
}

func (p *SessionPreview) previewMessages() []previewMessage {
	messages := make([]previewMessage, 0, len(p.ChatHistory))
	for _, item := range p.ChatHistory {
		if item.Hidden {
			continue
		}
		if item.Message.Role == "system" {
			continue
		}
		content := sanitizeTerminalText(formatMessageContentText(item.Message.Content))
		if item.Message.Role == "assistant" && strings.TrimSpace(content) == "" {
			continue
		}
		messages = append(messages, previewMessage{role: item.Message.Role, content: content})
	}
	return messages
}

// Reset 用于切换选中会话时从顶部开始读。
func (p *SessionPreview) Reset() { p.scrollTop = 0 }

// contentLines 生成预览内容行：每个消息是角色标题 + 内容行，末尾留一行间隔。
func (p *SessionPreview) contentLines() []string {
	lines := make([]string, 0, len(p.ChatHistory)*2)
	roleLabel := func(role string) string {
		if role == "user" {
			return i18n.T("session.you", nil)
		}
		return i18n.T("session.assistant", nil)
	}
	for _, message := range p.previewMessages() {
		lines = append(lines, roleLabel(message.role)+":")
		for _, line := range strings.Split(message.content, "\n") {
			lines = append(lines, line)
		}
		lines = append(lines, "")
	}
	return lines
}

// HandleKey 处理翻页键；离开焦点的处理由上层负责。
func (p *SessionPreview) HandleKey(_ string, key lo18Key) {
	viewport := p.ViewportHeight
	if viewport <= 0 {
		viewport = 20
	}
	contentHeight := len(p.contentLines())
	maxScrollTop := maxInt(0, contentHeight-viewport)
	page := maxInt(1, viewport-1)
	if key.PageUp {
		p.scrollTop = maxInt(0, p.scrollTop-page)
	} else if key.PageDown {
		p.scrollTop = minInt(maxScrollTop, p.scrollTop+page)
	}
}

// View 渲染预览面板文本。
func (p *SessionPreview) View() string {
	messages := p.previewMessages()
	if len(messages) == 0 {
		return strings.Join([]string{
			i18n.T("session.preview", nil),
			i18n.T("session.noMessages", nil),
		}, "\n")
	}
	viewport := p.ViewportHeight
	if viewport <= 0 {
		viewport = 20
	}
	lines := p.contentLines()
	contentHeight := len(lines)
	maxScrollTop := maxInt(0, contentHeight-viewport)
	if p.scrollTop > maxScrollTop {
		p.scrollTop = maxScrollTop
	}
	if p.scrollTop < 0 {
		p.scrollTop = 0
	}
	geometry := scrollbarGeometry(p.scrollTop, viewport, contentHeight)
	bar := renderScrollBarColumn(geometry)

	out := []string{p.SessionTitle, ""}
	window := lines
	if contentHeight > viewport {
		window = lines[p.scrollTop:minInt(contentHeight, p.scrollTop+viewport)]
	}
	for index := 0; index < viewport; index++ {
		line := ""
		if index < len(window) {
			line = window[index]
		}
		if index < len(bar) {
			line += " " + string(bar[index])
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// String 仅用于调试输出。
func (p *SessionPreview) String() string { return fmt.Sprintf("SessionPreview(%s)", p.SessionTitle) }
