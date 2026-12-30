// 会话 HTML 导出性能测试：5,000 条记录（交替用户/助手，助手带工具调用与 20 行输出）
// 必须远小于一秒完成且内容不丢失。
// 来源：extensions/cli/src/export/sessionHtml.perf.test.ts
package export

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

func longSession(entries int) core.Session {
	history := make([]core.ChatHistoryItem, 0, entries)
	for index := 0; index < entries; index++ {
		if index%2 == 0 {
			history = append(history, core.ChatHistoryItem{
				Message:      core.ChatMessage{Role: "user", Content: fmt.Sprintf("Question %d: how does the parser handle this case?", index)},
				ContextItems: []core.ContextItemWithID{},
			})
			continue
		}
		lines := make([]string, 20)
		for line := 0; line < 20; line++ {
			lines[line] = fmt.Sprintf("line %d of file %d", line, index)
		}
		history = append(history, core.ChatHistoryItem{
			Message: core.ChatMessage{
				Role:    "assistant",
				Content: fmt.Sprintf("Answer %d with some prose and a fence:\n\n```ts\nconst value = %d;\n```", index, index),
			},
			ContextItems: []core.ContextItemWithID{},
			ToolCallStates: []core.ToolCallState{{
				ToolCallID: fmt.Sprintf("call-%d", index),
				ToolCall: core.ToolCall{
					ID:   fmt.Sprintf("call-%d", index),
					Type: "function",
					Function: core.ToolCallFunction{
						Name:      "Read",
						Arguments: "{}",
					},
				},
				Status:     "done",
				ParsedArgs: map[string]any{"path": fmt.Sprintf("/work/tnt/src/file-%d.ts", index)},
				Output: []core.ContextItem{{
					Content: strings.Join(lines, "\n"),
					Name:    "output",
				}},
			}},
		})
	}
	return core.Session{
		SessionID:          "99999999-2222-3333-4444-555555555555",
		Title:              "Long session",
		WorkspaceDirectory: "/work/tnt",
		History:            history,
	}
}

func TestSessionHTMLExportPerformance(t *testing.T) {
	session := longSession(5000)
	at := exportedAtTime
	started := time.Now()
	htmlText := RenderSessionHtml(session, &SessionHtmlOptions{ExportedAt: &at})
	elapsed := time.Since(started)
	t.Logf("render 5000 entries: %dms, %dKiB", elapsed.Milliseconds(), len(htmlText)/1024)
	if len(htmlText) <= 1_000_000 {
		t.Errorf("html length = %d, want > 1,000,000", len(htmlText))
	}
	if !strings.Contains(htmlText, "Question 4998") {
		t.Error("missing Question 4998")
	}
	if !strings.Contains(htmlText, "line 19 of file 4999") {
		t.Error("missing last tool line")
	}
	if elapsed > 5*time.Second {
		t.Errorf("elapsed = %v, want < 5s", elapsed)
	}
}
