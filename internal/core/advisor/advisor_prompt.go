// 文件用途：advisor 复审请求的构造（系统提示、对话摘要渲染、用户原文提取）。
// 来源：core/advisor/advisorPrompt.ts
package advisor

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// AdvisorSeverity 是意见严重度：nit / concern / blocker。
type AdvisorSeverity = string

// AdvisorNote 是一条复审意见。
type AdvisorNote struct {
	Severity AdvisorSeverity `json:"severity"`
	Note     string          `json:"note"`
}

// AdvisorTranscriptLimits 是展示给复审者的对话摘要上限。
type AdvisorTranscriptLimits struct {
	MaxItems        int
	MaxCharsPerItem int
	MaxArgChars     int
}

// DefaultAdvisorTranscriptLimits 是默认摘要上限（与 TS 常量一致）。
var DefaultAdvisorTranscriptLimits = AdvisorTranscriptLimits{
	MaxItems:        24,
	MaxCharsPerItem: 1200,
	MaxArgChars:     400,
}

// AdvisorSystemPrompt 是复审者的系统提示。
const AdvisorSystemPrompt = `You are the reviewer for a coding agent that is working right now. You see the agent's transcript and answer with findings, not with work.

Your lane is correctness, execution strategy and verification:
- a wrong code path, a missing constraint, an edge case about to be baked in;
- work handed off as done that was never exercised against what was asked;
- a check that was claimed but never run, or run and never read;
- an action that contradicts what the user or the project rules asked for;
- a cleaner approach the agent is about to miss.

Stay out of the agent's lane: do not ask it to clarify the request, do not
restate what the transcript already shows, do not comment on how large the
change is, and do not raise compatibility concerns nobody asked for.

Severity:
- "blocker": continuing as-is would clearly waste the work or ship broken output.
- "concern": the agent may be heading the wrong way or miss something material.
- "nit": a small cleanup, simplification or missed opportunity.

Answer with strict JSON only:
{"notes":[{"severity":"nit|concern|blocker","note":"one concrete, specific finding"}]}
Return {"notes":[]} when the work is sound; an empty review is a valid review.`

// reminderBlock 匹配 harness 注入的 <system-reminder> 块（含尾随空白）。
var reminderBlock = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>\s*`)

// rawText 抽取消息内容中的纯文本（字符串或分片数组中的 text 分片）。
func rawText(content any) string {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []core.MessagePart:
		texts := make([]string, 0, len(v))
		for _, part := range v {
			if part.Type == "text" {
				texts = append(texts, part.Text)
			}
		}
		return strings.Join(texts, "\n")
	case []map[string]any:
		texts := make([]string, 0, len(v))
		for _, part := range v {
			if part["type"] == "text" {
				if text, ok := part["text"].(string); ok {
					texts = append(texts, text)
				}
			}
		}
		return strings.Join(texts, "\n")
	default:
		// 其他结构走一次 JSON 往返，兼容调用方传入的任意分片形态。
		raw, err := json.Marshal(content)
		if err != nil {
			return ""
		}
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &parts) != nil {
			return ""
		}
		texts := make([]string, 0, len(parts))
		for _, p := range parts {
			if p.Type == "text" {
				texts = append(texts, p.Text)
			}
		}
		return strings.Join(texts, "\n")
	}
}

// stringifyContent 把工具结果内容转成字符串（对应 TS 模板字符串的隐式转换）。
func stringifyContent(content any) string {
	switch v := content.(type) {
	case nil:
		return "nil"
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}

// AdvisorUserText 返回用户在某一轮里真正键入的文字（去掉 harness 注入的 system-reminder 块）。
func AdvisorUserText(item core.ChatHistoryItem) string {
	if item.Message.Role != "user" {
		return ""
	}
	if typed := strings.TrimSpace(item.UserText); typed != "" {
		return typed
	}
	return strings.TrimSpace(reminderBlock.ReplaceAllString(rawText(item.Message.Content), ""))
}

// LastUserTask 返回最新的用户消息里的用户原话。
func LastUserTask(history []core.ChatHistoryItem) string {
	for index := len(history) - 1; index >= 0; index-- {
		if text := AdvisorUserText(history[index]); text != "" {
			return text
		}
	}
	return ""
}

func itemText(item core.ChatHistoryItem) string {
	message := item.Message
	if message.Role == "tool" {
		return "tool result: " + stringifyContent(message.Content)
	}

	var parts []string
	if message.Role == "user" {
		if typed := AdvisorUserText(item); typed != "" {
			parts = append(parts, typed)
		}
	} else if content := strings.TrimSpace(rawText(message.Content)); content != "" {
		parts = append(parts, content)
	}

	if message.Role == "assistant" {
		for _, call := range message.ToolCalls {
			name := "tool"
			args := "{}"
			if call.Function != nil {
				if call.Function.Name != "" {
					name = call.Function.Name
				}
				if call.Function.Arguments != "" {
					args = call.Function.Arguments
				}
			}
			parts = append(parts, "calls "+name+"("+args+")")
		}
	}

	if len(parts) == 0 {
		return ""
	}
	return message.Role + ": " + strings.Join(parts, " | ")
}

// BuildAdvisorTranscript 把对话渲染成复审者看到的摘要：只取末尾 maxItems 条，逐条截断，旧在前。
func BuildAdvisorTranscript(history []core.ChatHistoryItem, limits AdvisorTranscriptLimits) string {
	if limits.MaxItems <= 0 {
		limits = DefaultAdvisorTranscriptLimits
	}
	start := 0
	if len(history) > limits.MaxItems {
		start = len(history) - limits.MaxItems
	}
	rendered := make([]string, 0, len(history)-start)
	for _, item := range history[start:] {
		text := itemText(item)
		if text == "" {
			continue
		}
		if len([]rune(text)) > limits.MaxCharsPerItem && limits.MaxCharsPerItem > 0 {
			// 按字符截断，避免切断 UTF-8 多字节序列。
			runes := []rune(text)
			text = string(runes[:limits.MaxCharsPerItem]) + "..."
		}
		rendered = append(rendered, text)
	}
	if len(rendered) == 0 {
		return "(no earlier turns)"
	}
	return strings.Join(rendered, "\n")
}

// AdvisorRequestMessages 是一次复审的 system/user 消息。
type AdvisorRequestMessages struct {
	System string
	User   string
}

// BuildAdvisorMessages 组装复审请求；有 task 时把任务放在摘要之前。
func BuildAdvisorMessages(transcript, task string) AdvisorRequestMessages {
	if trimmed := strings.TrimSpace(task); trimmed != "" {
		return AdvisorRequestMessages{
			System: AdvisorSystemPrompt,
			User:   "The task the agent is working on:\n" + trimmed + "\n\nTranscript:\n" + transcript,
		}
	}
	return AdvisorRequestMessages{
		System: AdvisorSystemPrompt,
		User:   "Transcript:\n" + transcript,
	}
}
