// Package projection 把会话历史映射成 transcript 渲染用的行。
//
// One row the transcript renders. The projection is the only place that knows
// how a provider or a stored history item becomes something on screen; the
// components below render these rows and nothing else.
//
// Reasoning is carried separately from the answer so the view can fold it
// without editing the text the model produced. A row may carry both, which is
// what a turn with a reasoning block, an answer, and tool calls looks like.
//
// 来源：extensions/cli/src/ui/projection/transcript.ts
package projection

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core"
)

// TranscriptRow 是 transcript 渲染的一行。TS 的联合类型按 Kind 区分：
// "system" 用 Content；"compaction" 用 Summary；"message" 用 role/内容字段。
// JSON 字段名与 TS 对象字面量保持一致。
type TranscriptRow struct {
	Kind       string               `json:"kind"`
	Key        string               `json:"key"`
	Content    string               `json:"content,omitempty"`
	Summary    string               `json:"summary,omitempty"`
	Role       string               `json:"role,omitempty"`
	Reasoning  string               `json:"reasoning,omitempty"`
	ToolStates []core.ToolCallState `json:"toolStates,omitempty"`
	Streaming  bool                 `json:"streaming,omitempty"`
	HideBullet bool                 `json:"hideBullet,omitempty"`
}

// ProjectMessageOptions 是 projectMessage 的可选覆盖项。
type ProjectMessageOptions struct {
	HideBullet *bool
	// Streaming 强制流式标记，用于实时叠加项。
	Streaming *bool
}

// FormatMessageContentForDisplay 把消息内容转成用户读到的文本；
// 非文本部分（图片、粘贴的文件）变成稳定占位符而不是 JSON。
func FormatMessageContentForDisplay(content any) string {
	if content == nil {
		return ""
	}
	if text, ok := content.(string); ok {
		return text
	}
	parts, ok := content.([]any)
	if !ok {
		raw, err := json.Marshal(content)
		if err != nil {
			return ""
		}
		return string(raw)
	}

	var b strings.Builder
	imageCounter := 0
	for _, rawPart := range parts {
		part, ok := rawPart.(map[string]any)
		if !ok {
			encoded, _ := json.Marshal(rawPart)
			b.Write(encoded)
			continue
		}
		kind, _ := part["type"].(string)
		switch kind {
		case "text":
			text, _ := part["text"].(string)
			b.WriteString(text)
		case "imageUrl":
			imageCounter++
			fmt.Fprintf(&b, "[Image #%d]", imageCounter)
		case "attachment":
			attachment, _ := part["attachment"].(map[string]any)
			attachmentKind, _ := attachment["kind"].(string)
			name, _ := attachment["name"].(string)
			if attachmentKind == "image" {
				imageCounter++
				if name != "" {
					fmt.Fprintf(&b, "[Image: %s]", name)
				} else {
					fmt.Fprintf(&b, "[Image #%d]", imageCounter)
				}
			} else if name != "" {
				fmt.Fprintf(&b, "[File: %s]", name)
			} else {
				b.WriteString("[File]")
			}
		default:
			encoded, _ := json.Marshal(part)
			b.Write(encoded)
		}
	}
	return b.String()
}

// ProjectMessage 把一个历史项投影成一行；没有可显示内容时返回 nil，
// 例如空的 system 消息，调用方据此跳过而不重复规则。
func ProjectMessage(item core.ChatHistoryItem, index int, options ...ProjectMessageOptions) *TranscriptRow {
	if item.Hidden {
		return nil
	}
	opts := ProjectMessageOptions{}
	if len(options) > 0 {
		opts = options[0]
	}

	if item.ConversationSummary != "" {
		return &TranscriptRow{
			Kind:    "compaction",
			Key:     fmt.Sprintf("compaction-%d", index),
			Summary: item.ConversationSummary,
		}
	}

	rawText := FormatMessageContentForDisplay(item.Message.Content)

	if item.Message.Role == "system" {
		if rawText == "" {
			return nil
		}
		return &TranscriptRow{Kind: "system", Key: fmt.Sprintf("system-%d", index), Content: rawText}
	}

	// A provider that reports reasoning as its own message contributes only a
	// reasoning row; its text is the reasoning, not an answer.
	if item.Message.Role == "thinking" {
		reasoning := strings.TrimSpace(rawText)
		if reasoning == "" {
			return nil
		}
		hideBullet := opts.HideBullet != nil && *opts.HideBullet
		return &TranscriptRow{
			Kind:       "message",
			Key:        fmt.Sprintf("thinking-%d", index),
			Role:       "assistant",
			Content:    "",
			Reasoning:  reasoning,
			Streaming:  false,
			HideBullet: hideBullet,
		}
	}

	cleanedText := rawText
	thinking := ""
	if item.Message.Role == "assistant" {
		tagged := utils.ExtractThinkingContent(rawText)
		cleanedText = tagged.CleanedText
		thinking = tagged.Thinking
	}
	typedReasoning := ""
	if item.Reasoning != nil && strings.TrimSpace(item.Reasoning.Text) != "" {
		typedReasoning = strings.TrimSpace(item.Reasoning.Text)
	}

	var toolStates []core.ToolCallState
	if len(item.ToolCallStates) > 0 {
		toolStates = item.ToolCallStates
	}
	streaming := false
	if opts.Streaming != nil {
		streaming = *opts.Streaming
	} else {
		streaming = item.Message.Role == "assistant" && utf16Length(rawText) == 0 && toolStates == nil
	}
	reasoning := typedReasoning
	if reasoning == "" {
		reasoning = thinking
	}
	role := "assistant"
	if item.Message.Role == "user" {
		role = "user"
	}
	hideBullet := opts.HideBullet != nil && *opts.HideBullet
	return &TranscriptRow{
		Kind:       "message",
		Key:        fmt.Sprintf("%s-%d", item.Message.Role, index),
		Role:       role,
		Content:    cleanedText,
		Reasoning:  reasoning,
		ToolStates: toolStates,
		Streaming:  streaming,
		HideBullet: hideBullet,
	}
}

// ToolStateSignature 把组件实际渲染的 tool state 部分拼成一个字符串。
// 之前的 memo 比较器会序列化整个 state，使每个工具结果的大小都落在流式
// 每帧关键路径上；这里只计数输出长度（唯一无法设上限的字段）。
func ToolStateSignature(states []core.ToolCallState) string {
	if len(states) == 0 {
		return ""
	}
	var b strings.Builder
	for _, state := range states {
		outputChars := 0
		for _, item := range state.Output {
			outputChars += utf16Length(item.Content)
		}
		args := state.ParsedArgs
		if args == nil {
			args = nil
		}
		encodedArgs, err := json.Marshal(args)
		if err != nil {
			encodedArgs = []byte("null")
		}
		fmt.Fprintf(&b, "%s:%s:%s:%s:%d;",
			state.ToolCallID,
			state.Status,
			state.ToolCall.Function.Name,
			encodedArgs,
			outputChars,
		)
	}
	return b.String()
}

// utf16Length 与 JS 的 string.length 一致（按 UTF-16 码元计数）。
func utf16Length(text string) int {
	n := 0
	for _, r := range text {
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}
