// TUIChat 备用屏对话视口测试：裁剪、翻页/滚轮、位置保持、工具面板点击展开与流式渲染。
//
// 来源：extensions/cli/src/ui/TUIChat.transcript.test.tsx
package ui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func t18TranscriptChat() *TUIChat {
	props := TUIChatProps{Columns: 80, Rows: 12}
	chat := NewTUIChat(props)
	chat.ShowIntroMessage = false
	chat.Mode = "auto"
	return chat
}

func t18Conversation(turns int) []core.ChatHistoryItem {
	history := make([]core.ChatHistoryItem, 0, turns*2)
	for index := 0; index < turns; index++ {
		history = append(history,
			t18HistoryItem("user", "question "+itoa(index+1)),
			t18HistoryItem("assistant", "answer "+itoa(index+1)),
		)
	}
	return history
}

func TestTUIChatTranscript(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_ALT_SCREEN", "1")
	t.Setenv("TNT_ENABLE_MOUSE", "1")

	t.Run("clips transcript to viewport", func(t *testing.T) {
		chat := t18TranscriptChat()
		chat.ChatHistory = t18Conversation(20)
		frame := chat.View()
		if !strings.Contains(frame, "answer 20") {
			t.Fatalf("frame missing answer 20: %s", frame)
		}
		if regexp.MustCompile(`\bquestion 1\b`).MatchString(frame) {
			t.Fatalf("frame should not contain question 1: %s", frame)
		}
	})

	t.Run("pins composer below newest answer", func(t *testing.T) {
		chat := t18TranscriptChat()
		chat.ChatHistory = t18Conversation(20)
		lines := strings.Split(chat.View(), "\n")
		answerIndex, composerIndex := -1, -1
		for i, line := range lines {
			if answerIndex < 0 && strings.Contains(line, "answer 20") {
				answerIndex = i
			}
			if composerIndex < 0 && strings.Contains(line, "Ask anything") {
				composerIndex = i
			}
		}
		if answerIndex < 0 || composerIndex <= answerIndex {
			t.Fatalf("composer not below answer: answer=%d composer=%d", answerIndex, composerIndex)
		}
		rule := regexp.MustCompile(`^─+$`)
		if !rule.MatchString(lines[composerIndex-1]) || !rule.MatchString(lines[composerIndex+1]) {
			t.Fatalf("composer rules missing: %q / %q", lines[composerIndex-1], lines[composerIndex+1])
		}
		if !strings.Contains(lines[composerIndex+2], "Auto") {
			t.Fatalf("footer missing Auto: %q", lines[composerIndex+2])
		}
		// 内容超出视口时对话区右侧画出滚动条列（ScrollBarColumn），
		// 输入区仍无侧栏：竖线只允许出现在对话区窗口内。
		composerRule := composerIndex - 1
		transcriptText := strings.Join(lines[:composerRule], "\n")
		if strings.Contains(transcriptText, "█") || strings.Contains(transcriptText, "│") {
			t.Fatalf("scrollable transcript should not carry a scrollbar column")
		}
		if strings.Contains(strings.Join(lines[composerRule:], "\n"), "│") {
			t.Fatalf("composer area should not contain box rails")
		}
		if len(lines) > 12 {
			t.Fatalf("frame exceeded 12 rows: %d", len(lines))
		}
	})

	t.Run("shows jump hint and older rows after scrolling back", func(t *testing.T) {
		chat := t18TranscriptChat()
		chat.ChatHistory = t18Conversation(20)
		t18Send(chat, "\x1b[5~")
		frame := chat.View()
		if !strings.Contains(frame, "Jump to latest message") {
			t.Fatalf("frame missing jump hint: %s", frame)
		}
		lines := strings.Split(frame, "\n")
		for i, line := range lines {
			if !strings.Contains(line, "Jump to latest message") {
				continue
			}
			left := len(line) - len(strings.TrimLeft(line, " "))
			if want := (chat.Props.Columns - compRunewidth(strings.TrimSpace(line))) / 2; left != want {
				t.Fatalf("jump hint left pad = %d, want %d: %q", left, want, line)
			}
			if i+1 >= len(lines) || !regexp.MustCompile(`^─+$`).MatchString(lines[i+1]) {
				t.Fatalf("jump hint not directly above composer: %q", line)
			}
		}
		if !regexp.MustCompile(`answer (1[0-9]|[1-9])\b`).MatchString(frame) {
			t.Fatalf("frame missing older answer: %s", frame)
		}
		t18Send(chat, "\x1b[4;5~")
		if strings.Contains(chat.View(), "Jump to latest message") {
			t.Fatalf("jump hint should disappear at tail")
		}
	})

	t.Run("fills viewport with real rows after scrolling back", func(t *testing.T) {
		chat := t18TranscriptChat()
		chat.ChatHistory = t18Conversation(20)
		t18Send(chat, "\x1b[5~")
		lines := strings.Split(chat.View(), "\n")
		hintIndex := -1
		for i, line := range lines {
			if strings.Contains(line, "Jump to latest message") {
				hintIndex = i
				break
			}
		}
		end := len(lines)
		if hintIndex >= 0 {
			end = hintIndex
		}
		rows := 0
		for _, line := range lines[:end] {
			if strings.TrimSpace(line) != "" {
				rows++
			}
		}
		if rows < 3 {
			t.Fatalf("scrolled back rows = %d, want >= 3", rows)
		}
	})

	t.Run("moves one row per wheel notch", func(t *testing.T) {
		chat := t18TranscriptChat()
		chat.ChatHistory = t18Conversation(20)
		if !strings.Contains(chat.View(), "answer 20") {
			t.Fatalf("initial frame missing answer 20")
		}
		chat.wheelUp()
		frame := chat.View()
		if !strings.Contains(frame, "Jump to latest message") {
			t.Fatalf("wheel did not leave bottom: %s", frame)
		}
		if !strings.Contains(frame, "answer 19") {
			t.Fatalf("one wheel notch hid the previous answer: %s", frame)
		}
		if !strings.Contains(frame, "Ask anything") {
			t.Fatalf("footer must stay pinned while scrolled: %s", frame)
		}
	})

	t.Run("scrolls inside one tall answer", func(t *testing.T) {
		chat := t18TranscriptChat()
		rows := make([]string, 0, 60)
		for i := 1; i <= 60; i++ {
			rows = append(rows, "answer-row-"+itoa(i))
		}
		chat.ChatHistory = []core.ChatHistoryItem{
			t18HistoryItem("user", "tall question"),
			t18HistoryItem("assistant", strings.Join(rows, "\n")),
		}
		if !strings.Contains(chat.View(), "answer-row-60") {
			t.Fatalf("initial frame missing answer-row-60")
		}
		t18Send(chat, "\x1b[5~")
		frame := chat.View()
		if !regexp.MustCompile(`answer-row-(4[0-9]|5[0-9])`).MatchString(frame) {
			t.Fatalf("frame missing expected rows after page up: %s", frame)
		}
		if strings.Count(frame, "answer-row-") < 3 {
			t.Fatalf("expected at least 3 answer rows: %s", frame)
		}
		if strings.Contains(frame, "tall question") {
			t.Fatalf("frame should not include tall question: %s", frame)
		}
	})

	t.Run("expands a finished tool panel on click and folds it on next click", func(t *testing.T) {
		chat := t18TranscriptChat()
		outputLines := make([]string, 0, 10)
		for i := 1; i <= 10; i++ {
			outputLines = append(outputLines, "output-line-"+itoa(i))
		}
		chat.ChatHistory = []core.ChatHistoryItem{{
			Message: core.ChatMessage{Role: "assistant", Content: ""},
			ToolCallStates: []core.ToolCallState{{
				ToolCallID: "call-1",
				ToolCall: core.ToolCall{
					ID:       "call-1",
					Type:     "function",
					Function: core.ToolCallFunction{Name: "Bash", Arguments: `{"command":"echo hi"}`},
				},
				Status: "done",
				Output: []core.ContextItem{{
					Name:        "Bash",
					Description: "",
					Content:     strings.Join(outputLines, "\n"),
				}},
			}},
		}}
		clickRow := func(needle string) {
			lines := strings.Split(chat.View(), "\n")
			row := -1
			for i, line := range lines {
				if strings.Contains(line, needle) {
					row = i + 1
					break
				}
			}
			if row <= 0 {
				t.Fatalf("row %q not found in frame:\n%s", needle, chat.View())
			}
			chat.ClickRow(row)
		}
		if !strings.Contains(chat.View(), "earlier lines, click to expand") {
			t.Fatalf("initial tool panel should be collapsed:\n%s", chat.View())
		}
		clickRow("click to expand")
		if !strings.Contains(chat.View(), "click to collapse") {
			t.Fatalf("tool panel did not expand:\n%s", chat.View())
		}
		clickRow("click to collapse")
		if !strings.Contains(chat.View(), "earlier lines, click to expand") {
			t.Fatalf("tool panel did not fold:\n%s", chat.View())
		}
	})

	t.Run("keeps fast typing while answer streams", func(t *testing.T) {
		chat := t18TranscriptChat()
		chat.IsWaitingForResponse = true
		chat.StreamingText = "working"
		word := "fasttyping"
		for index := 0; index < len(word); index++ {
			t18Send(chat, string(word[index]))
			chat.StreamingText = "working " + itoa(index)
			_ = chat.View()
		}
		if !strings.Contains(chat.View(), word) {
			t.Fatalf("typed text lost during streaming: %s", chat.View())
		}
	})

	t.Run("holds reader position while answer streams", func(t *testing.T) {
		chat := t18TranscriptChat()
		chat.ChatHistory = t18Conversation(20)
		t18Send(chat, "\x1b[5~")
		marker := ""
		for _, line := range strings.Split(chat.View(), "\n") {
			if regexp.MustCompile(`answer (1[0-9]|[1-9])\b`).MatchString(line) {
				marker = line
				break
			}
		}
		if marker == "" {
			t.Fatalf("no older answer marker in scrolled frame")
		}
		chat.StreamingText = "streaming tail marker"
		frame := chat.View()
		if !strings.Contains(frame, marker) {
			t.Fatalf("scrolled position lost after streaming update: %s", frame)
		}
		if strings.Contains(frame, "streaming tail marker") {
			t.Fatalf("streaming tail should be outside viewport: %s", frame)
		}
		t18Send(chat, "\x1b[4;5~")
		if !strings.Contains(chat.View(), "streaming tail marker") {
			t.Fatalf("tail not visible after Ctrl+End: %s", chat.View())
		}
	})

	t.Run("renders the working spinner directly below the newest message", func(t *testing.T) {
		chat := t18TranscriptChat()
		chat.ChatHistory = t18Conversation(1)
		chat.IsWaitingForResponse = true
		chat.ResponseStartTime = time.Now()
		frame := chat.View()
		lines := strings.Split(frame, "\n")
		messageIndex, spinnerIndex := -1, -1
		for index, line := range lines {
			if messageIndex < 0 && strings.Contains(line, "answer 1") {
				messageIndex = index
			}
			if spinnerIndex < 0 && strings.Contains(line, "Thinking") {
				spinnerIndex = index
			}
		}
		if messageIndex < 0 || spinnerIndex <= messageIndex {
			t.Fatalf("spinner should follow the newest message: %s", frame)
		}
		if spinnerIndex-messageIndex > 2 {
			t.Fatalf("spinner should sit directly below the newest message (delta=%d): %s", spinnerIndex-messageIndex, frame)
		}
		if !strings.Contains(frame, "esc to interrupt") {
			t.Fatalf("footer missing interrupt hint: %s", frame)
		}
	})

	t.Run("shows streaming answer while it arrives", func(t *testing.T) {
		chat := t18TranscriptChat()
		chat.ChatHistory = t18Conversation(1)
		chat.StreamingText = "half written answer"
		lines := strings.Split(chat.View(), "\n")
		streamIndex, composerIndex := -1, -1
		for i, line := range lines {
			if streamIndex < 0 && strings.Contains(line, "half written answer") {
				streamIndex = i
			}
			if composerIndex < 0 && strings.Contains(line, "Ask anything") {
				composerIndex = i
			}
		}
		if streamIndex < 0 || streamIndex >= composerIndex {
			t.Fatalf("streaming answer not above composer: stream=%d composer=%d", streamIndex, composerIndex)
		}
	})
}
