// 对话转录内容：历史过滤、工具聚合分段、流式实时尾部、排队消息与状态行。
//
// 来源：extensions/cli/src/ui/components/TranscriptContent.tsx
package components

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// transcriptIntroRenderer 是启动页头部渲染器；应用层可注入真实 IntroMessage。
var transcriptIntroRenderer = func() string { return "TNT banner" }

// WrappedRows 返回一段文本在给定列宽下占用的行数。
func WrappedRows(text string, width int) int {
	if text == "" {
		return 0
	}
	explicit := strings.Count(text, "\n") + 1
	if width < 1 {
		width = 1
	}
	length := utf16Len(text)
	wrapped := (length + width - 1) / width
	if wrapped > explicit {
		return wrapped
	}
	return explicit
}

func transcriptContentRows(content any) int {
	switch typed := content.(type) {
	case string:
		return utf16Len(typed)
	case []any:
		total := 0
		for _, part := range typed {
			if record, ok := part.(map[string]any); ok {
				if record["type"] == "text" {
					if text, ok := record["text"].(string); ok {
						total += utf16Len(text)
						continue
					}
				}
			}
			total++
		}
		return total
	}
	return 0
}

// EstimateRows 是消息高度的廉价初估。
func EstimateRows(item core.ChatHistoryItem, width int) int {
	chars := transcriptContentRows(item.Message.Content)
	reasoning := ""
	if item.Reasoning != nil {
		reasoning = item.Reasoning.Text
	}
	rows := 2 + WrappedRows(strings.Repeat("x", chars), width) + WrappedRows(reasoning, width)
	if width < 1 {
		width = 1
	}
	for _, state := range item.ToolCallStates {
		output := 0
		for _, part := range state.Output {
			output += len(part.Content)
		}
		extra := (output + width - 1) / width
		if extra > 12 {
			extra = 12
		}
		rows += 1 + extra
	}
	if rows < 1 {
		return 1
	}
	if rows > 4000 {
		return 4000
	}
	return rows
}

func transcriptTextOf(item core.ChatHistoryItem) string {
	switch content := item.Message.Content.(type) {
	case string:
		return content
	case []any:
		parts := make([]string, 0)
		for _, part := range content {
			if record, ok := part.(map[string]any); ok && record["type"] == "text" {
				if text, ok := record["text"].(string); ok {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "")
	}
	return ""
}

func transcriptSegmentEntry(item core.ChatHistoryItem) coreutil.ToolSegmentEntry {
	text := transcriptTextOf(item)
	var thinkingMs *int64
	var thinkingStartAt *int64
	reasoning := item.Reasoning
	thinkingActive := reasoning != nil && reasoning.Active && reasoning.EndAt == nil
	hasThinking := false
	if reasoning != nil && strings.TrimSpace(reasoning.Text) != "" {
		hasThinking = true
		if reasoning.EndAt != nil && *reasoning.EndAt > reasoning.StartAt {
			diff := *reasoning.EndAt - reasoning.StartAt
			thinkingMs = &diff
		}
		if thinkingActive {
			start := reasoning.StartAt
			thinkingStartAt = &start
		}
	}
	return coreutil.ToolSegmentEntry{
		Role:            item.Message.Role,
		HasText:         (item.Message.Role == "assistant" || item.Message.Role == "user") && strings.TrimSpace(text) != "",
		HasThinking:     hasThinking,
		ThinkingMs:      thinkingMs,
		ThinkingStartAt: thinkingStartAt,
		ToolCount:       len(item.ToolCallStates),
	}
}

func transcriptProcessedHistory(history []core.ChatHistoryItem) []core.ChatHistoryItem {
	out := make([]core.ChatHistoryItem, 0, len(history))
	for _, item := range history {
		if item.Hidden {
			continue
		}
		if item.Message.Role == "system" && item.Message.Content == nil {
			continue
		}
		if item.Message.Role == "system" {
			if text, ok := item.Message.Content.(string); ok && text == "" {
				continue
			}
		}
		out = append(out, item)
	}
	return out
}

func transcriptStreamingTokens(streamingText, streamingReasoning string) int {
	if streamingText == "" && streamingReasoning == "" {
		return 0
	}
	total := utf16Len(streamingText) + utf16Len(streamingReasoning)
	return int(math.Round(float64(total) / 4))
}

func transcriptNoticesBucketed(notices []SessionNotice, historyLength int) map[int][]SessionNotice {
	buckets := map[int][]SessionNotice{}
	for _, notice := range notices {
		index := notice.HistoryLength
		if index > historyLength {
			index = historyLength
		}
		if index < 0 {
			index = 0
		}
		buckets[index] = append(buckets[index], notice)
	}
	return buckets
}

func listIndices(indexes []int, history []core.ChatHistoryItem) []core.ChatHistoryItem {
	out := make([]core.ChatHistoryItem, 0, len(indexes))
	for _, index := range indexes {
		if index >= 0 && index < len(history) {
			out = append(out, history[index])
		}
	}
	return out
}

// BuildTranscriptItems 构造转录的虚拟条目列表（不含滚动窗口裁剪）。
func BuildTranscriptItems(props MainContentProps, now int64) []VirtualItem {
	history := transcriptProcessedHistory(props.ChatHistory)
	width := 80 - 4
	if width < 20 {
		width = 20
	}
	list := make([]VirtualItem, 0, len(history)+4)
	introEstimate := 8
	if props.ShowIntroMessage {
		list = append(list, VirtualItem{Key: "intro", Node: transcriptIntroRenderer(), Estimate: &introEstimate})
	}
	buckets := transcriptNoticesBucketed(props.Notices, len(history))
	appendNotices := func(index int) {
		for _, notice := range buckets[index] {
			estimate := 1 + WrappedRows(notice.Text, width)
			list = append(list, VirtualItem{
				Key:      fmt.Sprintf("notice-%d", notice.ID),
				Node:     utils.SanitizeTerminalText(notice.Text),
				Estimate: &estimate,
			})
		}
	}
	appendNotices(0)
	entries := make([]coreutil.ToolSegmentEntry, len(history))
	for i, item := range history {
		entries[i] = transcriptSegmentEntry(item)
	}
	blocks := coreutil.SegmentToolEntries(entries)
	for _, block := range blocks {
		if block.Type == "entry" {
			item := history[block.Index]
			key := item.MessageID
			if key == "" {
				key = fmt.Sprintf("history-%d", block.Index)
			}
			estimate := EstimateRows(item, width)
			node := ""
			if props.RenderMessage != nil {
				node = props.RenderMessage(item, block.Index, history)
			}
			list = append(list, VirtualItem{Key: key, Node: node, Estimate: &estimate})
			appendNotices(block.Index + 1)
			continue
		}
		states := make([]core.ToolCallState, 0)
		for _, index := range block.Indexes {
			if index >= 0 && index < len(history) {
				states = append(states, history[index].ToolCallStates...)
			}
		}
		thinkingParts := make([]string, 0)
		for _, index := range block.Indexes {
			if index >= 0 && index < len(history) && history[index].Reasoning != nil {
				text := history[index].Reasoning.Text
				if strings.TrimSpace(text) != "" {
					thinkingParts = append(thinkingParts, text)
				}
			}
		}
		visibleRows := 0
		for _, state := range states {
			switch state.Status {
			case "generating", "generated", "calling", "errored":
				visibleRows++
			}
		}
		thinking := &ToolGroupThinking{
			Text:            strings.Join(thinkingParts, "\n\n"),
			HasThinking:     block.HasThinking,
			ThinkingMs:      block.ThinkingMs,
			ThinkingStartAt: block.ThinkingStartAt,
			ThinkingActive:  block.ThinkingStartAt != nil,
		}
		node := strings.Join(RenderToolGroupDisplay(ToolGroupDisplayProps{
			ToolStates: states,
			Thinking:   thinking,
		}), "\n")
		estimate := 2 + visibleRows
		firstIndex := 0
		if len(block.Indexes) > 0 {
			firstIndex = block.Indexes[0]
		}
		list = append(list, VirtualItem{Key: fmt.Sprintf("tool-segment-%d", firstIndex), Node: node, Estimate: &estimate})
		for _, index := range block.Indexes {
			appendNotices(index + 1)
		}
	}
	return list
}

// BuildLiveTranscriptLines 构造实时尾部（思考、流式答案、队列与状态行）的行。
func BuildLiveTranscriptLines(props MainContentProps, now int64) []string {
	lines := make([]string, 0)
	if props.StreamingReasoning != "" {
		thinking := NewThinkingMessage(ThinkingMessageProps{Thought: props.StreamingReasoning, IsStreaming: true})
		lines = append(lines, thinking.Render()...)
	}
	if props.StreamingText != "" && props.RenderMessage != nil {
		liveItem := core.ChatHistoryItem{
			Message: core.ChatMessage{Role: "assistant", Content: props.StreamingText},
		}
		history := transcriptProcessedHistory(props.ChatHistory)
		rendered := props.RenderMessage(liveItem, len(history), history)
		if rendered != "" {
			lines = append(lines, strings.Split(rendered, "\n")...)
		}
	}
	if len(props.QueuedMessages) > 0 {
		rendered := RenderQueuedMessages(QueuedMessagesProps{Messages: props.QueuedMessages})
		if rendered != "" {
			lines = append(lines, strings.Split(rendered, "\n")...)
		}
	}
	if props.IsWaitingForResponse && props.ResponseStartTime != nil {
		tokens := transcriptStreamingTokens(props.StreamingText, props.StreamingReasoning)
		status := RenderActionStatus(ActionStatusProps{
			Visible:        true,
			StartTime:      *props.ResponseStartTime,
			Message:        i18n.T("action.thinking", nil),
			ShowSpinner:    true,
			LoadingColor:   "gray",
			TokenCount:     &tokens,
			Verbose:        props.Verbose,
			HasActiveTools: props.IsBashToolRunning,
			CancelHint:     i18n.T("composer.interruptHint", nil),
			AdditionalHint: func() string {
				if props.IsBashToolRunning {
					return i18n.T("action.background", nil)
				}
				return ""
			}(),
		}, now)
		if status != "" {
			lines = append(lines, strings.Split(status, "\n")...)
		}
	}
	if props.TurnSummary != "" {
		lines = append(lines, utils.SanitizeTerminalText(props.TurnSummary))
	}
	if props.IsCompacting && props.CompactionStartTime != nil {
		status := RenderActionStatus(ActionStatusProps{
			Visible:      true,
			StartTime:    *props.CompactionStartTime,
			Message:      i18n.T("action.compacting", nil),
			ShowSpinner:  true,
			LoadingColor: "grey",
			CancelHint:   i18n.T("composer.interruptHint", nil),
		}, now)
		if status != "" {
			lines = append(lines, strings.Split(status, "\n")...)
		}
	}
	return lines
}

// RenderTranscriptContent 渲染整个转录区域为文本。
func RenderTranscriptContent(props MainContentProps) string {
	now := NowMillisForTranscript()
	items := BuildTranscriptItems(props, now)
	lines := make([]string, 0)
	for _, item := range items {
		if item.Node != "" {
			lines = append(lines, strings.Split(item.Node, "\n")...)
		}
	}
	lines = append(lines, BuildLiveTranscriptLines(props, now)...)
	return strings.Join(lines, "\n")
}

// NowMillisForTranscript 是可替换的时钟（测试固定时间）。
var NowMillisForTranscript = func() int64 { return time.Now().UnixMilli() }

// TranscriptContent 包装 MainContentProps，提供与 TS 组件同名的渲染入口。
type TranscriptContent struct {
	Props MainContentProps
}

// Render 返回转录文本。
func (t *TranscriptContent) Render() string {
	return RenderTranscriptContent(t.Props)
}
