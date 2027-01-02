// 单条历史消息渲染：系统行、压缩边界、用户回合、助手 Markdown、思考块与工具组。
// 同时提供消息内容占位符格式化与工具状态签名（供 memo 比较使用）。
//
// 来源：extensions/cli/src/ui/components/MemoizedMessage.tsx
package ui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"
	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// uiBackgroundOpen 返回设置纯背景色的 ANSI 前缀；终端不支持颜色时为空。
func uiBackgroundOpen(bg string) string {
	styled := uiStyle("x", "", bg, false, false, false, false, false)
	if index := strings.Index(styled, "x"); index >= 0 {
		return styled[:index]
	}
	return ""
}

// padLineBackground 把整行铺到终端宽度并挂上背景色，内嵌样式重置后重新补背景。
func padLineBackground(line, bg string, width int) string {
	if width > 0 {
		if visible := ansi.StringWidth(line); visible < width {
			line += uiStyle(strings.Repeat(" ", width-visible), "", bg, false, false, false, false, false)
		}
	}
	open := uiBackgroundOpen(bg)
	if open == "" {
		return line
	}
	line = strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+open)
	line = strings.ReplaceAll(line, "\x1b[m", "\x1b[m"+open)
	return open + line + "\x1b[0m"
}

// FormatMessageContentForDisplay 把消息内容变回用户读到的文本：
// 图片与附件用 [Image #1]、[File: name] 之类的占位符，未知分片转成 JSON。
func FormatMessageContentForDisplay(content any) string {
	if content == nil {
		return ""
	}
	if text, ok := content.(string); ok {
		return text
	}

	var b strings.Builder
	imageCounter := 0
	writeAttachment := func(kind, name string) {
		if kind == "image" {
			imageCounter++
			if name != "" {
				fmt.Fprintf(&b, "[Image: %s]", name)
			} else {
				fmt.Fprintf(&b, "[Image #%d]", imageCounter)
			}
			return
		}
		if name != "" {
			fmt.Fprintf(&b, "[File: %s]", name)
		} else {
			b.WriteString("[File]")
		}
	}

	switch parts := content.(type) {
	case []core.MessagePart:
		for _, part := range parts {
			switch part.Type {
			case "text":
				b.WriteString(part.Text)
			case "imageUrl":
				imageCounter++
				fmt.Fprintf(&b, "[Image #%d]", imageCounter)
			case "attachment":
				if part.Attachment != nil {
					writeAttachment(part.Attachment.Kind, part.Attachment.Name)
				}
			default:
				b.WriteString(compMarshalJSON(part))
			}
		}
	case []any:
		for _, entry := range parts {
			if part, ok := entry.(core.MessagePart); ok {
				switch part.Type {
				case "text":
					b.WriteString(part.Text)
				case "imageUrl":
					imageCounter++
					fmt.Fprintf(&b, "[Image #%d]", imageCounter)
				case "attachment":
					if part.Attachment != nil {
						writeAttachment(part.Attachment.Kind, part.Attachment.Name)
					}
				default:
					b.WriteString(compMarshalJSON(part))
				}
				continue
			}
			m, ok := entry.(map[string]any)
			if !ok {
				b.WriteString(compMarshalJSON(entry))
				continue
			}
			kind, _ := m["type"].(string)
			switch kind {
			case "text":
				text, _ := m["text"].(string)
				b.WriteString(text)
			case "imageUrl":
				imageCounter++
				fmt.Fprintf(&b, "[Image #%d]", imageCounter)
			case "attachment":
				if attachment, ok := m["attachment"].(map[string]any); ok {
					attKind, _ := attachment["kind"].(string)
					attName, _ := attachment["name"].(string)
					writeAttachment(attKind, attName)
				}
			default:
				b.WriteString(compMarshalJSONOrdered(entry))
			}
		}
	default:
		return compMarshalJSON(content)
	}
	return b.String()
}

// compMarshalJSON 与 JSON.stringify 的紧凑输出一致（无 HTML 转义）。
func compMarshalJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	out := string(raw)
	out = strings.ReplaceAll(out, "\\u003c", "<")
	out = strings.ReplaceAll(out, "\\u003e", ">")
	out = strings.ReplaceAll(out, "\\u0026", "&")
	return out
}

// compMarshalJSONOrdered 让对象以 "type" 开头输出，匹配 TS 里分片字面量的键顺序。
func compMarshalJSONOrdered(value any) string {
	m, ok := value.(map[string]any)
	if !ok {
		return compMarshalJSON(value)
	}
	keys := make([]string, 0, len(m))
	for key := range m {
		if key != "type" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	if _, hasType := m["type"]; hasType {
		keys = append([]string{"type"}, keys...)
	}
	var b strings.Builder
	b.WriteString("{")
	for i, key := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		keyJSON, _ := json.Marshal(key)
		b.Write(keyJSON)
		b.WriteString(":")
		b.WriteString(compMarshalJSON(m[key]))
	}
	b.WriteString("}")
	return b.String()
}

// ToolStateSignature 是工具状态里组件实际渲染部分的单一字符串。
//
// 输出只计数不读取内容：它是唯一无法限定大小的字段，而且结果只到达一次。
func ToolStateSignature(states []core.ToolCallState) string {
	if len(states) == 0 {
		return ""
	}
	var signature strings.Builder
	for _, state := range states {
		outputChars := 0
		for _, item := range state.Output {
			outputChars += len(item.Content)
		}
		args := compMarshalJSON(state.ParsedArgs)
		if state.ParsedArgs == nil {
			args = "null"
		}
		fmt.Fprintf(&signature, "%s:%s:%s:%s:%d;",
			state.ToolCallID,
			state.Status,
			state.ToolCall.Function.Name,
			args,
			outputChars,
		)
	}
	return signature.String()
}

// MemoizedMessageProps 是单条消息的属性。
type MemoizedMessageProps struct {
	Item       core.ChatHistoryItem
	Index      int
	HideBullet bool
	// ReasoningExpanded 覆盖思考块的折叠状态；nil 时按全局偏好。
	ReasoningExpanded *bool
	// ToolsExpanded 覆盖工具分组的展开状态；nil 时按全局偏好。
	ToolsExpanded *bool
	// Width 是终端宽度，用于给用户消息条与展开面板铺底色；0 表示不铺。
	Width int
}

// ToolThinking 是合并进工具聚合行的思考信息。
type ToolThinking struct {
	Text            string
	HasThinking     bool
	ThinkingActive  bool
	ThinkingStartAt *int64
	ThinkingMs      *int64
}

// MessageDisplay 是 buildMessageDisplay 的产物。
type MessageDisplay struct {
	ToolThinking      *ToolThinking
	FormattedContent  string
	UserEditSource    string
	ReasoningText     string
	ThinkingMs        *int64
	ThinkingMargin    int
	BottomMargin      int
	IsUser            bool
	IsStreaming       bool
	IsLiveStreaming   bool
	ThinkingStreaming bool
	HasContent        bool
	HasTools          bool
}

// buildToolThinking 在带工具的步骤上把思考并入聚合行；否则返回 nil。
func buildToolThinking(reasoning *core.Reasoning, hasTools bool, reasoningText string) *ToolThinking {
	if !hasTools || reasoningText == "" {
		return nil
	}
	streaming := reasoning != nil && reasoning.Active && reasoning.EndAt == nil
	thinking := &ToolThinking{
		Text:            reasoningText,
		HasThinking:     true,
		ThinkingActive:  streaming,
		ThinkingStartAt: nil,
		ThinkingMs:      nil,
	}
	if streaming && reasoning != nil {
		start := reasoning.StartAt
		thinking.ThinkingStartAt = &start
	}
	if reasoning != nil && reasoning.EndAt != nil && *reasoning.EndAt >= reasoning.StartAt {
		ms := *reasoning.EndAt - reasoning.StartAt
		thinking.ThinkingMs = &ms
	}
	return thinking
}

func memItemBottomMargin(hasTools, hasContent, hasReasoning bool) int {
	if hasTools && !hasContent && !hasReasoning {
		return 0
	}
	return 1
}

func memUserTurnText(item core.ChatHistoryItem) string {
	if item.UserText != "" {
		return item.UserText
	}
	userText, _ := utils.SplitServedPrompt(FormatMessageContentForDisplay(item.Message.Content))
	return userText
}

// chatMessageIsStreaming 对应 TS 运行时附加在 message 上的 isStreaming 标记。
// shortcut: Go 的 ChatMessage 没有 isStreaming 字段，这里读 Metadata 里的同名布尔值；
// core 结构体补字段后改为直接读取。
func chatMessageIsStreaming(message core.ChatMessage) bool {
	if message.Metadata == nil {
		return false
	}
	if value, ok := message.Metadata["isStreaming"].(bool); ok {
		return value
	}
	return false
}

// BuildMessageDisplay 计算一条消息的显示字段。
func BuildMessageDisplay(item core.ChatHistoryItem) MessageDisplay {
	message := item.Message
	toolCallStates := item.ToolCallStates
	isUser := message.Role == "user"
	isAssistant := message.Role == "assistant"
	userText := ""
	if isUser {
		userText = memUserTurnText(item)
	}
	// 转录存的是模型看到的提示词（可能以 hook 注记开头）；界面展示用户敲的原文。
	rawFormattedContent := memRawFormattedContent(userText, message.Content, isUser)
	extractedThought := ""
	cleanedBody := rawFormattedContent
	if isAssistant {
		extracted := cliutils.ExtractThinkingContent(rawFormattedContent)
		extractedThought = extracted.Thinking
		cleanedBody = extracted.CleanedText
	}
	reasoningText := ""
	var reasoningMs *int64
	if item.Reasoning != nil {
		reasoningText = item.Reasoning.Text
		if item.Reasoning.EndAt != nil && item.Reasoning.StartAt > 0 && *item.Reasoning.EndAt >= item.Reasoning.StartAt {
			elapsed := *item.Reasoning.EndAt - item.Reasoning.StartAt
			reasoningMs = &elapsed
		}
	}
	if reasoningText == "" {
		reasoningText = extractedThought
	}
	reasoningText = compSanitizeTerminalText(tuiStripReminders(reasoningText))

	formattedContent := rawFormattedContent
	if isAssistant {
		formattedContent = strings.TrimSpace(cleanedBody)
	}
	userEditSource := ""
	if isUser {
		userEditSource = userText
	}
	hasContent := len(formattedContent) > 0
	hasTools := len(toolCallStates) > 0
	toolThinking := buildToolThinking(item.Reasoning, hasTools, reasoningText)
	isStreaming := isAssistant && !hasContent && !hasTools && reasoningText == ""
	isLiveStreaming := isAssistant && chatMessageIsStreaming(message)
	thinkingStreaming := chatMessageIsStreaming(message) || (item.Reasoning != nil && item.Reasoning.Active)
	thinkingMarginBottom := 0
	if hasContent || hasTools {
		thinkingMarginBottom = 1
	}
	return MessageDisplay{
		IsUser:            isUser,
		FormattedContent:  formattedContent,
		UserEditSource:    userEditSource,
		ReasoningText:     reasoningText,
		ThinkingMs:        reasoningMs,
		ToolThinking:      toolThinking,
		IsStreaming:       isStreaming,
		IsLiveStreaming:   isLiveStreaming,
		ThinkingStreaming: thinkingStreaming,
		ThinkingMargin:    thinkingMarginBottom,
		BottomMargin:      memItemBottomMargin(hasTools, hasContent, reasoningText != ""),
		HasContent:        hasContent,
		HasTools:          hasTools,
	}
}

func memRawFormattedContent(userText string, content any, isUser bool) string {
	if isUser {
		if userText == "" {
			userText, _ = utils.SplitServedPrompt(FormatMessageContentForDisplay(content))
		}
		return compSanitizeTerminalText(strings.TrimSpace(tuiStripReminders(userText)))
	}
	return compSanitizeTerminalText(tuiStripReminders(FormatMessageContentForDisplay(content)))
}

// renderThinkingMessage 渲染思考块（使用 ThinkingMessage 组件）。
func renderThinkingMessage(thought string, isStreaming bool, expanded *bool, durationMs *int64) string {
	message := NewThinkingMessage(ThinkingMessageProps{Thought: thought, IsStreaming: isStreaming, DurationMs: durationMs})
	if expanded != nil {
		message.Override = expanded
	}
	lines := message.Render()
	if len(lines) == 0 {
		return ""
	}
	theme := tuiTheme()
	rendered := make([]string, 0, len(lines))
	for _, line := range lines {
		if line == " " || line == "" {
			rendered = append(rendered, " ")
			continue
		}
		rendered = append(rendered, compStyle(line, theme.Text.Secondary, "", false, true, false, false, false))
	}
	return strings.Join(rendered, "\n")
}

// renderToolGroupDisplay 渲染工具分组（使用 ToolGroupDisplay 组件）。
func renderToolGroupDisplay(toolStates []core.ToolCallState, thinking *ToolThinking, expanded *bool, width int) string {
	var groupThinking *ToolGroupThinking
	if thinking != nil {
		groupThinking = &ToolGroupThinking{
			Text:            thinking.Text,
			HasThinking:     thinking.HasThinking,
			ThinkingMs:      thinking.ThinkingMs,
			ThinkingStartAt: thinking.ThinkingStartAt,
			ThinkingActive:  thinking.ThinkingActive,
		}
	}
	group := NewToolGroupDisplay(ToolGroupDisplayProps{ToolStates: toolStates, Thinking: groupThinking, Width: width})
	if expanded != nil {
		group.Override = expanded
	}
	return strings.Join(group.Render(), "\n")
}

// memToolGroupKey 是一次工具分组的点击键（聊天主屏用它记录展开覆盖）。
func memToolGroupKey(index int, states []core.ToolCallState) string {
	id := ""
	if len(states) > 0 {
		id = states[0].ToolCallID
	}
	return itoa(index) + ":0:" + id
}

// Render 渲染单条历史消息。
func (m MemoizedMessageProps) Render() string {
	rendered := m.RenderLines()
	texts := make([]string, 0, len(rendered))
	for _, line := range rendered {
		texts = append(texts, line.text)
	}
	return strings.Join(texts, "\n")
}

// RenderLines 渲染单条历史消息并标注每行的点击键：思考块行归到
// "reasoning:<index>"，工具分组行归到分组的展开键。
func (m MemoizedMessageProps) RenderLines() []tuiTranscriptLine {
	item := m.Item
	if item.Hidden {
		return nil
	}
	theme := tuiTheme()
	message := item.Message
	lines := make([]tuiTranscriptLine, 0, 4)
	if message.Role == "system" {
		content := strings.TrimSpace(tuiStripReminders(FormatMessageContentForDisplay(message.Content)))
		if content == "" {
			return nil
		}
		for _, part := range strings.Split(content, "\n") {
			lines = append(lines, tuiTranscriptLine{text: compStyle(part, theme.Text.Primary, "", false, false, false, false, false)})
		}
		lines = append(lines, tuiTranscriptLine{})
		return lines
	}
	if item.ConversationSummary != "" {
		// 摘要只作为模型上下文；转录只显示边界线。
		return []tuiTranscriptLine{{text: RenderCompactionBoundary()}}
	}
	view := BuildMessageDisplay(item)
	reasoningKey := "reasoning:" + itoa(m.Index)
	if view.ReasoningText != "" && view.ToolThinking == nil {
		thinking := renderThinkingMessage(view.ReasoningText, view.ThinkingStreaming, m.ReasoningExpanded, view.ThinkingMs)
		if thinking != "" {
			for _, line := range strings.Split(thinking, "\n") {
				lines = append(lines, tuiTranscriptLine{text: line, clickKey: reasoningKey})
			}
			if view.ThinkingMargin > 0 {
				lines = append(lines, tuiTranscriptLine{})
			}
		}
	}
	if view.HasContent || view.IsUser || view.IsStreaming {
		if view.IsUser {
			for partIndex, part := range strings.Split(view.FormattedContent, "\n") {
				text := compStyle(part, theme.Text.Primary, theme.Background.Composer, false, false, false, false, false)
				if partIndex == 0 {
					text = compStyle("  > ", theme.Text.Subtle, theme.Background.Composer, false, false, false, false, false) + text
				} else {
					text = compStyle("    ", theme.Text.Primary, theme.Background.Composer, false, false, false, false, false) + text
				}
				text = padLineBackground(text, theme.Background.Composer, m.Width)
				lines = append(lines, tuiTranscriptLine{text: text})
			}
		} else {
			var rendered string
			if view.IsLiveStreaming {
				cursorColor := ""
				if view.IsStreaming {
					cursorColor = theme.Text.Secondary
				}
				rendered = RenderStreamingMarkdown(view.FormattedContent, markdownSyntaxTheme(tuiTheme()), cursorColor)
			} else {
				rendered = RenderMarkdownString(view.FormattedContent, markdownSyntaxTheme(tuiTheme()))
			}
			for _, line := range strings.Split(rendered, "\n") {
				lines = append(lines, tuiTranscriptLine{text: " " + line})
			}
		}
	}
	if view.HasTools {
		toolKey := memToolGroupKey(m.Index, item.ToolCallStates)
		rendered := renderToolGroupDisplay(item.ToolCallStates, view.ToolThinking, m.ToolsExpanded, m.Width)
		for _, line := range strings.Split(rendered, "\n") {
			lines = append(lines, tuiTranscriptLine{text: line, clickKey: toolKey})
		}
	}
	if view.BottomMargin > 0 {
		lines = append(lines, tuiTranscriptLine{})
	}
	return lines
}

// ClickUserTurn 处理用户回合点击：把原始输入交回编辑器（对应 ClickableUserTurn 的点击）。
func (m MemoizedMessageProps) ClickUserTurn() {
	if m.Item.Message.Role != "user" {
		return
	}
	view := BuildMessageDisplay(m.Item)
	if view.UserEditSource != "" {
		RequestComposerDraft(view.UserEditSource)
	}
}
