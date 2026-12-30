// 历史中旧工具结果的压缩：保留最近若干条，其余用确定性摘录替换。
//
// 来源：core/util/toolResultCompaction.ts
package util

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ToolResultTruncationMarker 是旧版截断标记，用于识别老构建的结果。
const ToolResultTruncationMarker = "\n[... middle of tool result omitted ...]\n"

// DefaultToolResultKeepRecent 是默认保留最近工具结果的数量。
const DefaultToolResultKeepRecent = 5

// DefaultToolResultExcerptChars 是旧工具结果摘录的内联总预算。
const DefaultToolResultExcerptChars = 5120

// DefaultToolResultHeadChars 是旧工具结果保留的头部字符数。
const DefaultToolResultHeadChars = 4096

// DefaultToolResultTailChars 是旧工具结果保留的尾部字符数。
const DefaultToolResultTailChars = 1024

const readSkillToolName = "read_skill"

var recoveryActions = map[string]struct{}{
	"fetch": {}, "get": {}, "load": {}, "read": {}, "recover": {}, "restore": {}, "retrieve": {},
}

var protectedToolNameSplitRe = regexp.MustCompile(`([a-z0-9])([A-Z])`)
var nonAlnumSplitRe = regexp.MustCompile(`[^a-z0-9]+`)

// ToolResultCompactionResult 是消息列表压缩结果。
type ToolResultCompactionResult struct {
	Messages       []core.ChatMessage
	TruncatedCount int
}

// ToolHistoryCompactionResult 是历史压缩结果。
type ToolHistoryCompactionResult struct {
	History        []core.ChatHistoryItem
	TruncatedCount int
}

// ToolHistoryCompactionOptions 是历史压缩选项。
type ToolHistoryCompactionOptions struct {
	// MaxExcerptCharsForTool 返回某个工具的摘录预算；返回 nil 时用默认值。
	MaxExcerptCharsForTool func(toolName string) *int
}

func excerptBudget(value *int) int {
	if value != nil && *value >= 1 {
		return *value
	}
	return DefaultToolResultExcerptChars
}

func isProtectedToolName(name string) bool {
	normalized := protectedToolNameSplitRe.ReplaceAllString(name, "$1 $2")
	words := nonAlnumSplitRe.Split(strings.ToLower(normalized), -1)
	if strings.Join(words, "_") == readSkillToolName {
		return true
	}
	hasArtifact := false
	for _, word := range words {
		if word == "artifact" {
			hasArtifact = true
			break
		}
	}
	if !hasArtifact {
		return false
	}
	for _, word := range words {
		if _, ok := recoveryActions[word]; ok {
			return true
		}
	}
	return false
}

func truncateToolResultContent(content string, budgetChars *int) *string {
	// 摘录是确定性且幂等的，重复压缩同一份历史不会改写已裁剪的结果。
	excerpt := ExcerptToolOutput(content, excerptBudget(budgetChars))
	if !excerpt.Excerpted {
		return nil
	}
	if len([]rune(excerpt.Text)) < len([]rune(content)) {
		text := excerpt.Text
		return &text
	}
	return nil
}

func getProtectedToolCallIDs(messages []core.ChatMessage) map[string]struct{} {
	protected := make(map[string]struct{})
	for _, message := range messages {
		if message.Role != "assistant" {
			continue
		}
		for _, toolCall := range message.ToolCalls {
			if toolCall.ID != "" && toolCall.Function != nil && isProtectedToolName(toolCall.Function.Name) {
				protected[toolCall.ID] = struct{}{}
			}
		}
	}
	return protected
}

func messageContentString(content any) (string, bool) {
	text, ok := content.(string)
	return text, ok
}

// CompactToolResults 压缩消息列表中的旧工具结果。
func CompactToolResults(messages []core.ChatMessage, keepRecent int) ToolResultCompactionResult {
	remaining := max(0, keepRecent)
	truncatedCount := 0
	result := make([]core.ChatMessage, len(messages))
	copy(result, messages)
	protectedIDs := getProtectedToolCallIDs(messages)

	for i := len(messages) - 1; i >= 0; i-- {
		message := messages[i]
		if message.Role != "tool" {
			continue
		}
		if remaining > 0 {
			remaining--
			continue
		}
		content, ok := messageContentString(message.Content)
		if !ok {
			continue
		}
		if _, isProtected := protectedIDs[message.ToolCallID]; isProtected {
			continue
		}
		if preserve, _ := message.Metadata["preserveForCompaction"].(bool); preserve {
			continue
		}
		if strings.HasPrefix(content, "skill://") {
			continue
		}

		truncated := truncateToolResultContent(content, nil)
		if truncated == nil {
			continue
		}
		updated := message
		updated.Content = *truncated
		result[i] = updated
		truncatedCount++
	}

	return ToolResultCompactionResult{Messages: result, TruncatedCount: truncatedCount}
}

// CompactToolCallOutputs 压缩历史条目中的旧工具调用输出。
func CompactToolCallOutputs(history []core.ChatHistoryItem, keepRecent int, options *ToolHistoryCompactionOptions) ToolHistoryCompactionResult {
	remaining := max(0, keepRecent)
	truncatedCount := 0
	result := make([]core.ChatHistoryItem, len(history))
	copy(result, history)

	var budgetFor func(string) *int
	if options != nil {
		budgetFor = options.MaxExcerptCharsForTool
	}

	for i := len(history) - 1; i >= 0; i-- {
		item := history[i]
		states := item.ToolCallStates
		if len(states) == 0 {
			continue
		}

		var nextStates []core.ToolCallState
		changed := false
		for j := len(states) - 1; j >= 0; j-- {
			state := states[j]
			output := state.Output
			if len(output) == 0 {
				continue
			}
			if remaining > 0 {
				remaining--
				continue
			}
			if isProtectedToolName(state.ToolCall.Function.Name) || outputHasSkillURI(output) {
				continue
			}

			contents := make([]string, len(output))
			for idx, entry := range output {
				contents[idx] = entry.Content
			}
			var budget *int
			if budgetFor != nil {
				budget = budgetFor(state.ToolCall.Function.Name)
			}
			truncated := truncateToolResultContent(strings.Join(contents, "\n"), budget)
			if truncated == nil {
				continue
			}
			if !changed {
				nextStates = make([]core.ToolCallState, len(states))
				copy(nextStates, states)
				changed = true
			}
			newOutput := make([]core.ContextItem, len(output))
			copy(newOutput, output)
			for idx := range newOutput {
				if idx == 0 {
					newOutput[idx].Content = *truncated
				} else {
					newOutput[idx].Content = ""
				}
			}
			updatedState := state
			updatedState.Output = newOutput
			nextStates[j] = updatedState
			truncatedCount++
		}

		if changed {
			updatedItem := item
			updatedItem.ToolCallStates = nextStates
			result[i] = updatedItem
		}
	}

	return ToolHistoryCompactionResult{History: result, TruncatedCount: truncatedCount}
}

func outputHasSkillURI(output []core.ContextItem) bool {
	for _, entry := range output {
		if strings.HasPrefix(entry.Content, "skill://") {
			return true
		}
		if entry.URI != nil && strings.HasPrefix(entry.URI.Value, "skill://") {
			return true
		}
	}
	return false
}
