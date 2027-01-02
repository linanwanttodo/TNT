// 单条消息内工具结果的总预算：合计超限时按最旧优先把结果落盘并换成 2KB 预览，
// 替换只取决于调用顺序与单条长度，因此可用同一组记录确定性重建（回放与缓存稳定）。
package stream

import (
	"os"

	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DEFAULT_MAX_MESSAGE_TOOL_RESULT_CHARS 是单条消息内工具结果合计的默认字符预算。
const DEFAULT_MAX_MESSAGE_TOOL_RESULT_CHARS = 120_000

// MaxMessageToolResultChars 返回单条消息内工具结果合计预算，随窗口缩放并可由环境变量覆盖。
func MaxMessageToolResultChars(contextWindow *int) int {
	return util.EnvOrScaledOutputChars(os.Getenv("TNT_MAX_MESSAGE_TOOL_RESULT_CHARS"), DEFAULT_MAX_MESSAGE_TOOL_RESULT_CHARS, contextWindow)
}

// ToolResultReplacementRecord 记录一次消息级预算替换，可用于按同一规则重建预览。
type ToolResultReplacementRecord struct {
	ToolCallID    string `json:"toolCallId"`
	ToolName      string `json:"toolName"`
	StoredID      string `json:"storedId,omitempty"`
	StoredPath    string `json:"storedPath,omitempty"`
	OriginalChars int    `json:"originalChars"`
	ReplacedChars int    `json:"replacedChars"`
}

// ApplyToolResultBudget 按最旧优先把超出单条消息总预算的工具结果落盘替换为预览。
// entries 按工具调用顺序排列；返回替换后的副本与替换记录。
func ApplyToolResultBudget(
	entries []ToolResultWithStatus,
	toolNames map[string]string,
	contextWindow *int,
) ([]ToolResultWithStatus, []ToolResultReplacementRecord) {
	if !compaction.ToolResultCompressionEnabled() {
		return entries, nil
	}
	budget := MaxMessageToolResultChars(contextWindow)
	total := 0
	for i := range entries {
		total += stringUTF16Length(resultContentText(entries[i]))
	}
	if total <= budget {
		return entries, nil
	}

	result := make([]ToolResultWithStatus, len(entries))
	copy(result, entries)
	records := make([]ToolResultReplacementRecord, 0)
	for i := range result {
		if total <= budget {
			break
		}
		content := resultContentText(result[i])
		// 已经足够短的结果落盘也省不出空间，跳过以免替换反而变长。
		if stringUTF16Length(content) <= PREVIEW_CHARS {
			continue
		}
		toolName := toolNames[result[i].ToolCallID]
		if toolName == "" {
			toolName = "Tool"
		}
		outcome := SpillToolResultForced(SpillOversizedToolResultOptions{
			ToolName:      toolName,
			CallID:        result[i].ToolCallID,
			Content:       content,
			ContextWindow: contextWindow,
		})
		if !outcome.Spilled || len(outcome.Text) >= len(content) {
			continue
		}
		total += stringUTF16Length(outcome.Text) - stringUTF16Length(content)
		result[i].Content = outcome.Text
		records = append(records, ToolResultReplacementRecord{
			ToolCallID:    result[i].ToolCallID,
			ToolName:      toolName,
			StoredID:      outcome.StoredID,
			StoredPath:    outcome.StoredPath,
			OriginalChars: stringUTF16Length(content),
			ReplacedChars: stringUTF16Length(outcome.Text),
		})
	}
	return result, records
}

// RebuildToolResultReplacement 按记录从落盘文件重建同一段预览文本（回放与缓存校验用）。
func RebuildToolResultReplacement(record ToolResultReplacementRecord, contextWindow *int) string {
	if record.StoredPath == "" {
		return ""
	}
	content, err := os.ReadFile(record.StoredPath)
	if err != nil {
		return ""
	}
	callID := record.ToolCallID
	if record.StoredID != "" {
		callID = record.StoredID
	}
	outcome := SpillToolResultForced(SpillOversizedToolResultOptions{
		ToolName:      record.ToolName,
		CallID:        callID,
		Content:       string(content),
		ContextWindow: contextWindow,
	})
	return outcome.Text
}

// resultContentText 取工具结果条目的文本内容；非字符串内容不参与预算替换。
func resultContentText(entry ToolResultWithStatus) string {
	text, _ := entry.Content.(string)
	return text
}
