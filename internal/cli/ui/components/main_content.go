// 转录区容器：把对话历史、流式文本、队列消息与提示行交给 TranscriptContent。
// 它只占停靠区留下的高度，工作指示器属于转录内容，紧跟最新一行。
//
// 来源：extensions/cli/src/ui/components/MainContent.tsx
package components

import (
	"github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/core"
)

// ScrollViewMetrics 是转录内容高度与视口高度（镜像 ScrollView 的度量）。
type ScrollViewMetrics struct {
	ContentHeight  int
	ViewportHeight int
}

// SessionNotice 是只在终端显示、写入会话历史之外的提示行。
type SessionNotice struct {
	ID            int
	Text          string
	HistoryLength int
}

// SelectionRows 是选区覆盖的对话行范围。
type SelectionRows struct {
	Start int
	End   int
}

// MainContentProps 是转录区容器的属性。
type MainContentProps struct {
	ShowIntroMessage     bool
	ChatHistory          []core.ChatHistoryItem
	QueuedMessages       []stream.QueuedMessage
	RenderMessage        func(item core.ChatHistoryItem, index int, all []core.ChatHistoryItem) string
	StreamingText        string
	StreamingReasoning   string
	TurnSummary          string
	IsWaitingForResponse bool
	ResponseStartTime    *int64
	IsCompacting         bool
	CompactionStartTime  *int64
	IsBashToolRunning    bool
	Verbose              bool
	ScrollTop            int
	OnScrollMetrics      func(metrics ScrollViewMetrics)
	OnContentShift       func(rows int)
	ShowScrollbar        bool
	Notices              []SessionNotice
	Geometry             any
	SelectionRows        *SelectionRows
}

// MainContent 是转录区容器模型。
type MainContent struct {
	Props MainContentProps
	// RenderTranscriptContent 由 TranscriptContent（19.3）注入。
	RenderTranscriptContent func(props MainContentProps) string
}

// Render 渲染转录区。
func (m *MainContent) Render() string {
	if m.RenderTranscriptContent == nil {
		return ""
	}
	return m.RenderTranscriptContent(m.Props)
}
