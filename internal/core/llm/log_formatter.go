// 文件用途：把 LLM 交互日志格式化为人类可读的多路交错输出流（时间戳、前缀、换行包裹）。
// 来源：core/llm/logFormatter.ts
package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core"
)

// logPrefixes 是多个并发交互交错时使用的前缀标记。
var logPrefixes = []string{" ", "|", "&", "%", "#"}

// DefaultWrapWidth 是默认换行宽度（取宽一些避免破坏代码）。
const DefaultWrapWidth = 100

type interactionData struct {
	prefix    string
	startItem *core.LLMInteractionItem
	lastItem  *core.LLMInteractionItem
}

// LLMLogFormatter 订阅 LLMLogger 并把日志项格式化为可读文本。
type LLMLogFormatter struct {
	output            io.Writer
	interactions      map[string]*interactionData
	lastItem          *core.LLMInteractionItem
	lastLineStartItem *core.LLMInteractionItem
	logger            *LLMLogger
	lastFreedPrefix   string
	openLineChars     int
	wrapWidth         int
	openLine          bool
	hasLastFreed      bool
}

// NewLLMLogFormatter 创建格式化器并订阅 logger。
func NewLLMLogFormatter(logger *LLMLogger, output io.Writer, wrapWidth int) *LLMLogFormatter {
	f := &LLMLogFormatter{
		interactions: map[string]*interactionData{},
		logger:       logger,
		output:       output,
		wrapWidth:    wrapWidth,
	}
	logger.OnLogItem(f.logItem)
	return f
}

func formatLogTimestamp(timestampMs int64) string {
	t := time.UnixMilli(timestampMs).UTC()
	seconds := fmt.Sprintf("%d.%d", t.Second(), t.Nanosecond()/100_000_000)
	return fmt.Sprintf("%02d:%02d:%s", t.Hour(), t.Minute(), padStart(seconds, 4, "0"))
}

func padStart(s string, width int, pad string) string {
	if len(s) >= width {
		return s
	}
	return strings.Repeat(pad, width-len(s)) + s
}

func (f *LLMLogFormatter) getInteractionData(item *core.LLMInteractionItem) *interactionData {
	if interaction, ok := f.interactions[item.InteractionID]; ok {
		return interaction
	}

	used := make([]string, 0, len(f.interactions))
	for _, interaction := range f.interactions {
		used = append(used, interaction.prefix)
	}

	prefix := ""
	for i := 0; ; i++ {
		candidate := "X"
		if i < len(logPrefixes) {
			candidate = logPrefixes[i]
		}
		isUsed := false
		for _, p := range used {
			if p == candidate {
				isUsed = true
				break
			}
		}
		if !isUsed && (candidate == " " || !f.hasLastFreed || candidate != f.lastFreedPrefix) {
			prefix = candidate
			break
		}
		// 所有前缀都被占用时复用 "X"，避免 TS 原实现里的死循环。
		if i >= len(logPrefixes) {
			prefix = candidate
			break
		}
	}

	f.interactions[item.InteractionID] = &interactionData{
		prefix:    prefix,
		startItem: item,
	}
	return f.interactions[item.InteractionID]
}

func (f *LLMLogFormatter) formatTimestamp(interaction *interactionData, item *core.LLMInteractionItem) string {
	if item != f.lastLineStartItem {
		if item == interaction.startItem {
			return formatLogTimestamp(item.Timestamp)
		}
		delta := float64(item.Timestamp-interaction.startItem.Timestamp) / 1000
		return padStart("+"+fmt.Sprintf("%.1f", delta), 10, " ")
	}
	return "          "
}

// logFragment 是 logLines 与 logMessageText 的底层输出实现；返回 -1 表示本行已写完。
func (f *LLMLogFormatter) logFragment(
	item *core.LLMInteractionItem,
	fragment string,
	startAt int,
	marker string,
	joinBefore bool,
	joinAfter bool,
	wrap bool,
) int {
	interaction := f.getInteractionData(item)

	if f.openLine && (!joinBefore || f.lastItem == nil || item.InteractionID != f.lastItem.InteractionID) {
		f.openLine = false
		f.openLineChars = 0
		_, _ = io.WriteString(f.output, "\n")
	}

	runes := []rune(fragment)
	continueAt := -1
	if wrap && len(runes)-startAt > f.wrapWidth-f.openLineChars {
		continueAt = startAt + f.wrapWidth - f.openLineChars
		if continueAt > len(runes) {
			continueAt = len(runes)
		}
		searchBackwardLimit := continueAt - 20
		if searchBackwardLimit < startAt {
			searchBackwardLimit = startAt
		}
		for i := continueAt; i > searchBackwardLimit && i < len(runes); i-- {
			if unicode.IsSpace(runes[i]) {
				continueAt = i + 1
				break
			}
		}
		if continueAt > len(runes) {
			continueAt = len(runes)
		}
		fragment = strings.TrimRightFunc(string(runes[startAt:continueAt]), unicode.IsSpace)
		joinAfter = false
	} else if startAt > 0 {
		if startAt > len(runes) {
			startAt = len(runes)
		}
		fragment = string(runes[startAt:])
	}

	if !f.openLine {
		timestamp := f.formatTimestamp(interaction, item)
		_, _ = io.WriteString(f.output, interaction.prefix+timestamp+" "+marker)
		f.lastLineStartItem = item
	}

	_, _ = io.WriteString(f.output, fragment)
	f.openLine = joinAfter
	f.lastItem = item
	if !f.openLine {
		_, _ = io.WriteString(f.output, "\n")
		f.openLineChars = 0
	} else {
		f.openLineChars += len([]rune(fragment))
	}

	return continueAt
}

func (f *LLMLogFormatter) logLines(item *core.LLMInteractionItem, content string, marker string) {
	for _, line := range strings.Split(content, "\n") {
		f.logFragment(item, line, 0, marker, false, false, false)
	}
}

func (f *LLMLogFormatter) logMessageText(item *core.LLMInteractionItem, content string) {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		startAt := 0
		marker := "| "
		for startAt != -1 {
			startAt = f.logFragment(item, line, startAt, marker, true, i == len(lines)-1, true)
			marker = ". "
		}
	}
}

func (f *LLMLogFormatter) logToolcalls(item *core.LLMInteractionItem, toolCalls []core.ToolCallDelta) {
	for _, toolCall := range toolCalls {
		data, _ := json.MarshalIndent(toolCall, "", "  ")
		f.logLines(item, "Tool call: "+string(data), "")
	}
}

func (f *LLMLogFormatter) logMessageContent(item *core.LLMInteractionItem, message core.ChatMessage) {
	if content, ok := message.Content.(string); ok {
		f.logMessageText(item, content)
		return
	}
	parts, ok := messageParts(message.Content)
	if !ok {
		return
	}
	for _, part := range parts {
		switch part.Type {
		case "text":
			f.logMessageText(item, part.Text)
		case "imageUrl":
			if part.ImageURL != nil {
				f.logLines(item, "Image: "+part.ImageURL.URL, "")
			}
		case "audio":
			f.logLines(item, "Audio attachment", "")
		case "attachment":
			if part.Attachment != nil {
				ref := part.Attachment
				name := ref.Name
				if name == "" {
					name = ref.Path
				}
				if name == "" {
					name = ref.Ref
				}
				f.logLines(item, fmt.Sprintf("Attachment: %s %s (%s, %d bytes)", ref.Kind, name, ref.Mime, ref.Size), "")
			}
		}
	}
}

func (f *LLMLogFormatter) logMessage(item *core.LLMInteractionItem, message core.ChatMessage, forceRole bool) {
	showRole := true
	if !forceRole && (message.Role == "assistant" || message.Role == "thinking") {
		interaction := f.getInteractionData(item)
		var lastMessage *core.ChatMessage
		if interaction.lastItem != nil && interaction.lastItem.Kind == "message" {
			lastMessage = interaction.lastItem.Message
		}
		if lastMessage != nil && message.Role == lastMessage.Role {
			showRole = false
		}
	}

	if showRole {
		f.logLines(item, "Role: "+message.Role, "")
	}

	switch message.Role {
	case "assistant":
		if len(message.ToolCalls) > 0 {
			f.logToolcalls(item, message.ToolCalls)
		}
		f.logMessageContent(item, message)
	case "thinking":
		if len(message.ToolCalls) > 0 {
			f.logToolcalls(item, message.ToolCalls)
		}
		f.logMessageContent(item, message)
		if message.RedactedThinking != "" {
			f.logLines(item, "Redacted Thinking: "+message.RedactedThinking, "")
		}
		if message.Signature != "" {
			f.logLines(item, "Signature: "+message.Signature, "")
		}
	case "user":
		f.logMessageContent(item, message)
	case "system":
		if content, ok := message.Content.(string); ok {
			f.logMessageText(item, content)
		} else {
			f.logMessageText(item, renderMessageContentText(message.Content))
		}
	case "tool":
		f.logLines(item, "Tool Call ID: "+message.ToolCallID, "")
		if content, ok := message.Content.(string); ok {
			f.logMessageText(item, content)
		} else {
			f.logMessageText(item, renderMessageContentText(message.Content))
		}
	}
}

func (f *LLMLogFormatter) logTokens(item *core.LLMInteractionItem) {
	f.logLines(item, fmt.Sprintf("Prompt Tokens: %d", item.PromptTokens), "")
	f.logLines(item, fmt.Sprintf("Generated Tokens: %d", item.GeneratedTokens), "")
	if item.ThinkingTokens > 0 {
		f.logLines(item, fmt.Sprintf("Thinking Tokens: %d", item.ThinkingTokens), "")
	}
}

func (f *LLMLogFormatter) logOptions(item *core.LLMInteractionItem) {
	data := []byte("null")
	if item.Options != nil {
		data, _ = json.MarshalIndent(item.Options, "", "  ")
	}
	f.logLines(item, "Options: "+string(data), "")
}

// logItem 处理一条交互日志项。
func (f *LLMLogFormatter) logItem(raw core.LLMInteractionItem) {
	item := &raw
	interaction := f.getInteractionData(item)

	switch item.Kind {
	case "startChat":
		f.logLines(item, "[Chat]", "")
		f.logOptions(item)
		for _, message := range item.Messages {
			f.logMessage(item, message, true)
		}
	case "startComplete":
		f.logLines(item, "[Complete]", "")
		f.logOptions(item)
		f.logLines(item, "Prompt:", "")
		f.logLines(item, item.Prompt, "| ")
	case "startFim":
		f.logLines(item, "[Fim]", "")
		f.logOptions(item)
		f.logLines(item, "Prefix:", "")
		f.logLines(item, item.Prefix, "| ")
		f.logLines(item, "Suffix:", "")
		f.logLines(item, item.Suffix, "| ")
	case "chunk":
		if interaction.lastItem == nil || interaction.lastItem.Kind != "chunk" {
			f.logLines(item, "Result:", "")
		}
		f.logMessageText(item, item.Chunk)
	case "message":
		if item.Message != nil {
			f.logMessage(item, *item.Message, false)
		}
	case "cancel":
		f.logLines(item, "Cancelled", "")
		f.logTokens(item)
	case "error":
		f.logLines(item, "Error", "")
		f.logTokens(item)
	case "success":
		f.logLines(item, "Success", "")
		f.logTokens(item)
	}

	if item.Kind == "cancel" || item.Kind == "error" || item.Kind == "success" {
		if interaction.prefix != " " {
			f.lastFreedPrefix = interaction.prefix
			f.hasLastFreed = true
		}
		delete(f.interactions, item.InteractionID)
	} else {
		interaction.lastItem = item
	}
}

// renderMessageContentText 提取消息内容里的纯文本部分（用于非字符串内容的 system/tool 消息）。
func renderMessageContentText(content core.MessageContent) string {
	if text, ok := content.(string); ok {
		return text
	}
	parts, _ := messageParts(content)
	var b strings.Builder
	for _, part := range parts {
		if part.Type == "text" {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}
