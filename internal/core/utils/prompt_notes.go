// 提示词注记：harness 注记与用户原话在存储的会话里必须可区分。
// 每段未经用户输入的内容（hook 输出、变更文件提醒、模型预算等）都以
// <system-reminder> 标记包裹后前置到用户消息；这里负责合成与拆回。
//
// 来源：core/utils/promptNotes.ts
package utils

import (
	"encoding/json"
	"regexp"
	"strings"
)

const (
	reminderOpen  = "<system-reminder>"
	reminderClose = "</system-reminder>"
)

var servedReminderPattern = regexp.MustCompile(`(?s)<system-reminder>(.*?)</system-reminder>\s*`)

func isMarked(note string) bool {
	return strings.HasPrefix(strings.TrimLeft(note, " \t\r\n"), reminderOpen)
}

// ComposeServedPrompt 合成模型看到的提示词：每条 harness 注记各自成标记块，
// 用户原文不加标记排在最后。
func ComposeServedPrompt(userText string, notes []string) string {
	marked := make([]string, 0, len(notes))
	for _, note := range notes {
		if !isMarked(note) {
			note = unwrapHookJSON(strings.TrimSpace(note))
		}
		if strings.TrimSpace(note) == "" {
			continue
		}
		if isMarked(note) {
			marked = append(marked, note)
		} else {
			marked = append(marked, reminderOpen+"\n"+strings.TrimRight(note, " \t\r\n")+"\n"+reminderClose)
		}
	}
	if len(marked) == 0 {
		return userText
	}
	return strings.Join(marked, "\n\n") + "\n\n" + userText
}

// StripServedReminders 去掉消息里的 harness 注记，只留用户原话。
func StripServedReminders(text string) string {
	return strings.TrimSpace(servedReminderPattern.ReplaceAllString(text, ""))
}

// SplitServedPrompt 把持久化的用户消息拆回用户原话与其前面的 harness 注记。
func SplitServedPrompt(text string) (userText string, notes []string) {
	notes = make([]string, 0)
	rest := servedReminderPattern.ReplaceAllStringFunc(text, func(match string) string {
		body := servedReminderPattern.FindStringSubmatch(match)[1]
		notes = append(notes, unwrapHookJSON(strings.TrimSpace(body)))
		return ""
	})
	trimmed := strings.TrimSpace(rest)
	// 只有标记的消息也确实发生过；空气泡不如把收到的内容展示出来。
	if trimmed == "" && len(notes) > 0 {
		return text, notes
	}
	return trimmed, notes
}

// unwrapHookJSON 从 hook 的 JSON 信封中剥出 additionalContext，非 JSON 原样返回。
func unwrapHookJSON(note string) string {
	if !strings.HasPrefix(note, "{") || !strings.HasSuffix(note, "}") {
		return note
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(note), &parsed); err != nil {
		return note
	}
	if context, ok := parsed["additionalContext"].(string); ok {
		return context
	}
	if hookOutput, ok := parsed["hookSpecificOutput"].(map[string]any); ok {
		if context, ok := hookOutput["additionalContext"].(string); ok {
			return context
		}
	}
	return note
}
