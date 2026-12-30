// TranscriptContent 测试：顺序、提示行、流式段落/代码块/表格布局、聚合工具行与间距。
// 来源：extensions/cli/src/ui/components/TranscriptContent.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
)

func transcriptItem(role, content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: role, Content: content}}
}

func transcriptFrame(history []core.ChatHistoryItem, patch func(*MainContentProps)) string {
	props := MainContentProps{
		ChatHistory: history,
		RenderMessage: func(item core.ChatHistoryItem, _ int, _ []core.ChatHistoryItem) string {
			if text, ok := item.Message.Content.(string); ok {
				return text
			}
			return ""
		},
	}
	if patch != nil {
		patch(&props)
	}
	return RenderTranscriptContent(props)
}

func TestTranscriptContentRendersReasoningWhileArriving(t *testing.T) {
	frame := transcriptFrame(nil, func(p *MainContentProps) {
		p.StreamingReasoning = "Looking at the files"
	})
	if !strings.Contains(frame, "Looking at the files") {
		t.Fatalf("frame = %q", frame)
	}
}

func TestTranscriptContentBanner(t *testing.T) {
	frame := transcriptFrame(nil, func(p *MainContentProps) { p.ShowIntroMessage = true })
	if !strings.Contains(frame, "TNT banner") {
		t.Fatalf("frame = %q", frame)
	}

	frame = transcriptFrame([]core.ChatHistoryItem{transcriptItem("user", "first question")}, func(p *MainContentProps) {
		p.ShowIntroMessage = true
	})
	if strings.Index(frame, "TNT banner") >= strings.Index(frame, "first question") {
		t.Fatalf("frame = %q", frame)
	}
}

func TestTranscriptContentOrdering(t *testing.T) {
	frame := transcriptFrame([]core.ChatHistoryItem{
		transcriptItem("user", "first question"),
		transcriptItem("assistant", "streaming answer"),
	}, nil)
	if strings.Index(frame, "first question") >= strings.Index(frame, "streaming answer") {
		t.Fatalf("frame = %q", frame)
	}

	frame = transcriptFrame([]core.ChatHistoryItem{transcriptItem("assistant", "last answer")}, func(p *MainContentProps) {
		p.QueuedMessages = []stream.QueuedMessage{{Message: "queued follow-up"}}
	})
	if strings.Index(frame, "last answer") >= strings.Index(frame, "queued follow-up") {
		t.Fatalf("frame = %q", frame)
	}

	frame = transcriptFrame(nil, func(p *MainContentProps) { p.ShowIntroMessage = true })
	for _, line := range strings.Split(frame, "\n") {
		if strings.TrimSpace(line) != "" {
			if !strings.Contains(line, "TNT banner") {
				t.Fatalf("first non-empty line = %q", line)
			}
			break
		}
	}
}

// probeRenderMessage 近似 useMessageRenderer 的输出：去掉围栏标记与表格分隔行，
// 段落之间保留一个空行，并折叠非流式思考块为 Thinking 标签。
func probeRenderMessage(item core.ChatHistoryItem, _ int, _ []core.ChatHistoryItem) string {
	text, _ := item.Message.Content.(string)
	normalized := strings.TrimSpace(strings.ReplaceAll(text, "\r", ""))
	compact := strings.TrimLeft(normalized, "\n")
	var out []string
	if item.Reasoning != nil && strings.TrimSpace(item.Reasoning.Text) != "" {
		out = append(out, "Thinking")
	}
	for _, line := range strings.Split(compact, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			continue
		}
		if strings.HasPrefix(trimmed, "|---") {
			continue
		}
		out = append(out, line)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

func probeFrame(streaming string, finished bool, patch func(*MainContentProps)) string {
	props := MainContentProps{
		ShowIntroMessage: false,
		RenderMessage:    probeRenderMessage,
		StreamingText:    streaming,
	}
	if finished {
		props.ChatHistory = []core.ChatHistoryItem{transcriptItem("assistant", streaming)}
		props.StreamingText = ""
	}
	if patch != nil {
		patch(&props)
	}
	return RenderTranscriptContent(props)
}

func padProbeFrame(final string) string {
	lines := strings.Split(final, "\n")
	for len(lines) < 29 {
		lines = append(lines, "")
	}
	lines = append(lines[:29], "COMPOSER_DRAFT")
	return strings.Join(lines, "\n")
}

func TestTranscriptStreamingParagraphLayout(t *testing.T) {
	frames := []string{}
	for _, streaming := range []string{"alpha", "alpha\n\nbe", "alpha\n\nbeta\n\nga", "alpha\n\nbeta\n\ngamma"} {
		frames = append(frames, padProbeFrame(probeFrame(streaming, false, nil)))
	}
	frames = append(frames, padProbeFrame(probeFrame("alpha\n\nbeta\n\ngamma", true, nil)))

	completeFrames := 0
	for _, frame := range frames[1:] {
		lines := strings.Split(frame, "\n")
		alpha := -1
		beta := -1
		gamma := -1
		for index, line := range lines {
			if strings.Contains(line, "alpha") && alpha == -1 {
				alpha = index
			}
			if strings.Contains(line, "beta") && beta == -1 {
				beta = index
			}
			if strings.Contains(line, "gamma") && gamma == -1 {
				gamma = index
			}
		}
		if lines[29] != "COMPOSER_DRAFT" {
			t.Fatalf("composer draft moved: %q", lines[29])
		}
		if beta >= 0 && beta-alpha != 2 {
			t.Fatalf("beta-alpha = %d in %q", beta-alpha, frame)
		}
		if gamma >= 0 {
			completeFrames++
			if gamma-beta != 2 {
				t.Fatalf("gamma-beta = %d in %q", gamma-beta, frame)
			}
		}
	}
	if completeFrames <= 1 {
		t.Fatalf("completeFrames = %d", completeFrames)
	}
}

func TestTranscriptStreamingTableAndCodeFence(t *testing.T) {
	frame := probeFrame("| File | Size |\n|---|---|\n| alpha | 1 |\n| beta | 2 |\n\nDone", false, nil)
	for _, want := range []string{"File", "alpha", "beta", "Done"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame = %q missing %q", frame, want)
		}
	}
	if strings.Contains(frame, "|---|") {
		t.Fatalf("separator leaked: %q", frame)
	}

	frame = probeFrame("```ts\nconst first = 1;\n\nconst second = 2;\n```\n\nDone", false, nil)
	if strings.Contains(frame, "```") || !strings.Contains(frame, "Done") {
		t.Fatalf("fence frame = %q", frame)
	}

	frame = probeFrame("```ts\nconst answer = 42;\n```\n\nDone", false, nil)
	if !strings.Contains(frame, "const answer = 42;") || strings.Contains(frame, "```ts") {
		t.Fatalf("fence frame = %q", frame)
	}
}

func TestTranscriptBoundaryWhitespaceTrimmed(t *testing.T) {
	frame := probeFrame("\n\nalpha\n\nbeta\n\n", false, nil)
	lines := strings.Split(frame, "\n")
	if strings.TrimSpace(lines[0]) != "alpha" || strings.TrimSpace(lines[2]) != "beta" {
		t.Fatalf("frame = %q", frame)
	}
}

func TestTranscriptContentFirstExchangeCountsOnce(t *testing.T) {
	history := []core.ChatHistoryItem{
		transcriptItem("user", "hi,您是什么模型?"),
		transcriptItem("assistant", "你好！"),
		transcriptItem("user", "你会写代码吗?"),
		transcriptItem("assistant", "会的。"),
	}
	frame := RenderTranscriptContent(MainContentProps{
		ChatHistory:   history,
		RenderMessage: probeRenderMessage,
	})
	if strings.Count(frame, "hi,您是什么模型?") != 1 {
		t.Fatalf("first message count in %q", frame)
	}
	if strings.Count(frame, "你会写代码吗?") != 1 {
		t.Fatalf("second message count in %q", frame)
	}
}

func TestTranscriptReasoningGap(t *testing.T) {
	history := []core.ChatHistoryItem{
		transcriptItem("user", "你会写代码吗?"),
		transcriptItem("assistant", "会的。我可以帮你:"),
	}
	frame := RenderTranscriptContent(MainContentProps{
		ChatHistory:          history,
		RenderMessage:        probeRenderMessage,
		StreamingReasoning:   "The user is asking whether I can write code.",
		IsWaitingForResponse: true,
	})
	lines := strings.Split(frame, "\n")
	contentLine := -1
	thoughtLine := -1
	for index, line := range lines {
		if strings.Contains(line, "我可以帮你") && contentLine == -1 {
			contentLine = index
		}
		if strings.Contains(line, "The user is asking") && thoughtLine == -1 {
			thoughtLine = index
		}
	}
	if contentLine == -1 || thoughtLine == -1 {
		t.Fatalf("missing lines in %q", frame)
	}
	blank := 0
	for _, line := range lines[contentLine+1 : thoughtLine] {
		if strings.TrimSpace(line) == "" {
			blank++
		}
	}
	if blank > 2 {
		t.Fatalf("gap = %d in %q", blank, frame)
	}

	// 已结束的附加思考块折叠为 Thinking 标签，间距同样不超过两行。
	history = []core.ChatHistoryItem{
		transcriptItem("user", "你会写代码吗?"),
		transcriptItem("assistant", "会的。我可以帮你:"),
		{
			Message:   core.ChatMessage{Role: "assistant", Content: "- 写代码"},
			Reasoning: &core.Reasoning{Text: "The user is asking whether I can write code."},
		},
	}
	frame = RenderTranscriptContent(MainContentProps{ChatHistory: history, RenderMessage: probeRenderMessage})
	lines = strings.Split(frame, "\n")
	contentLine, thoughtLine = -1, -1
	for index, line := range lines {
		if strings.Contains(line, "我可以帮你") && contentLine == -1 {
			contentLine = index
		}
		if strings.Contains(line, "Thinking") && thoughtLine == -1 {
			thoughtLine = index
		}
	}
	if contentLine == -1 || thoughtLine == -1 {
		t.Fatalf("missing attached reasoning lines in %q", frame)
	}
}

func TestTranscriptToolRoundGapAndAggregation(t *testing.T) {
	toolItem := func(id, name, output string) core.ChatHistoryItem {
		return core.ChatHistoryItem{
			Message: core.ChatMessage{Role: "assistant", Content: ""},
			ToolCallStates: []core.ToolCallState{{
				ToolCallID: id,
				Status:     "done",
				ToolCall:   core.ToolCall{ID: id, Function: core.ToolCallFunction{Name: name, Arguments: "{}"}},
				ParsedArgs: map[string]any{},
				Output:     []core.ContextItem{{Content: output}},
			}},
		}
	}
	history := []core.ChatHistoryItem{
		transcriptItem("user", "看看文件"),
		transcriptItem("assistant", "我来查看。"),
		toolItem("t1", "Bash", "file one"),
		toolItem("t2", "Read", "file two"),
	}
	frame := RenderTranscriptContent(MainContentProps{ChatHistory: history, RenderMessage: probeRenderMessage})
	if !strings.Contains(frame, "Ran 1 shell command, read 1 file") {
		t.Fatalf("missing aggregate line in %q", frame)
	}
	if strings.Contains(frame, "file one") {
		t.Fatalf("collapsed tools leaked: %q", frame)
	}

	thoughtStep := core.ChatHistoryItem{
		Message:   core.ChatMessage{Role: "assistant", Content: ""},
		Reasoning: &core.Reasoning{Text: "Check the branches first.", StartAt: 1000, EndAt: transcriptInt64Ptr(1000 + 216000)},
		ToolCallStates: []core.ToolCallState{
			{
				ToolCallID: "t1",
				Status:     "done",
				ToolCall:   core.ToolCall{ID: "t1", Function: core.ToolCallFunction{Name: "Read", Arguments: "{}"}},
				ParsedArgs: map[string]any{"file_path": "a.ts"},
				Output:     []core.ContextItem{{Content: "file one"}},
			},
			{
				ToolCallID: "t2",
				Status:     "errored",
				ToolCall:   core.ToolCall{ID: "t2", Function: core.ToolCallFunction{Name: "Bash", Arguments: "{}"}},
				ParsedArgs: map[string]any{"command": "git nope"},
				Output:     []core.ContextItem{{Content: "boom"}},
			},
		},
	}
	history = []core.ChatHistoryItem{
		transcriptItem("user", "看看"),
		thoughtStep,
		toolItem("t3", "Bash", "file three"),
		transcriptItem("assistant", "Halfway there."),
		toolItem("t4", "Search", "file four"),
		toolItem("t5", "Bash", "file five"),
	}
	frame = RenderTranscriptContent(MainContentProps{ChatHistory: history, RenderMessage: probeRenderMessage})
	for _, want := range []string{
		"Thought for 3m 36s, read 1 file, ran 2 shell commands",
		"1 failed",
		"Searched for 1 pattern, ran 1 shell command",
	} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
	if strings.Index(frame, "Halfway there.") >= strings.Index(frame, "Searched for 1 pattern") {
		t.Fatalf("split ordering wrong:\n%s", frame)
	}
}

func transcriptInt64Ptr(v int64) *int64 { return &v }

func TestTranscriptLiveThinkingClickOverride(t *testing.T) {
	utils.ClearClickRegions()
	defer utils.ClearClickRegions()
	box := &utils.LayoutBox{Width: 40, Height: 5}
	clicked := false
	unregister := utils.RegisterClickRegion(func() utils.ClickNode { return box }, func(x, y int) {
		clicked = true
	})
	defer unregister()
	message := NewThinkingMessage(ThinkingMessageProps{Thought: "inspect the cache", IsStreaming: true})
	if !message.Expanded() {
		t.Fatal("streaming thought must be expanded")
	}
	if !utils.DispatchClick(1, 3) || !clicked {
		t.Fatal("click should hit the thinking region")
	}
	message.Click()
	if message.Expanded() {
		t.Fatal("click must collapse")
	}
	message.Props = ThinkingMessageProps{Thought: "inspect the cache plus more", IsStreaming: true}
	if message.Expanded() {
		t.Fatal("override must survive new streaming content")
	}
}
