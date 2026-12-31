// 子 agent 结果引用：复用运行账本，给父会话提供 list_subagents / read_subagent_result
// 同类的按引用恢复入口（按 UTF-8 字节分页）与取消入口。
package subagent

import (
	"fmt"
	"strings"

	subagentruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

const (
	// SubagentResultDefaultBytes 是单次读取的默认字节数。
	SubagentResultDefaultBytes = 12 * 1024
	// SubagentResultMaxBytes 是单次读取的字节上限。
	SubagentResultMaxBytes = 24 * 1024
)

// SubagentResultRecord 是列表行里展示的子运行摘要。
type SubagentResultRecord struct {
	Ref             string `json:"ref"`
	Status          string `json:"status"`
	AgentType       string `json:"agentType"`
	ParentSessionID string `json:"parentSessionId,omitempty"`
	SessionID       string `json:"sessionId,omitempty"`
	CreatedAt       int64  `json:"createdAt"`
	UpdatedAt       int64  `json:"updatedAt"`
	Bytes           int    `json:"bytes"`
	Error           string `json:"error,omitempty"`
}

func recordFromLedger(entry subagentruntime.SubagentRunLedgerEntry) SubagentResultRecord {
	record := SubagentResultRecord{
		Ref:             entry.RunID,
		Status:          string(entry.Status),
		AgentType:       entry.AgentType,
		ParentSessionID: entry.ParentSessionID,
		SessionID:       entry.SessionID,
		CreatedAt:       entry.CreatedAt,
		UpdatedAt:       entry.UpdatedAt,
	}
	if entry.Result != nil {
		record.Bytes = len(entry.Result.Response)
		record.Error = entry.Result.Error
	}
	return record
}

// ListSubagentResults 列出账本中的子运行，可按父会话与状态过滤，最新的在前。
func ListSubagentResults(parentSessionID, status string) []SubagentResultRecord {
	status = strings.TrimSpace(status)
	entries := subagentruntime.ListSubagentLedger(parentSessionID)
	out := make([]SubagentResultRecord, 0, len(entries))
	for _, entry := range entries {
		if status != "" && string(entry.Status) != status {
			continue
		}
		out = append(out, recordFromLedger(entry))
	}
	return out
}

// ReadSubagentResult 按引用读取已完成运行的最终回答，返回分页文本与记录。
func ReadSubagentResult(ref string, offsetBytes, limitBytes int) (string, SubagentResultRecord, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", SubagentResultRecord{}, fmt.Errorf("ref is required")
	}
	if offsetBytes < 0 {
		return "", SubagentResultRecord{}, fmt.Errorf("offset_bytes must be non-negative")
	}
	if limitBytes == 0 {
		limitBytes = SubagentResultDefaultBytes
	}
	if limitBytes < 1 || limitBytes > SubagentResultMaxBytes {
		return "", SubagentResultRecord{}, fmt.Errorf("limit_bytes must be between 1 and %d", SubagentResultMaxBytes)
	}
	var found *subagentruntime.SubagentRunLedgerEntry
	for _, entry := range subagentruntime.ListSubagentLedger("") {
		if entry.RunID == ref {
			candidate := entry
			found = &candidate
			break
		}
	}
	if found == nil {
		return "", SubagentResultRecord{}, fmt.Errorf("no subagent run with ref %q", ref)
	}
	record := recordFromLedger(*found)
	answer := ""
	if found.Result != nil {
		answer = found.Result.Response
	}
	if offsetBytes > len(answer) {
		return "", record, fmt.Errorf("offset_bytes %d exceeds result size %d", offsetBytes, len(answer))
	}
	if offsetBytes < len(answer) && !isUTF8RuneStart(answer[offsetBytes]) {
		return "", record, fmt.Errorf("offset_bytes %d is not at a UTF-8 character boundary", offsetBytes)
	}
	end := offsetBytes + limitBytes
	if end > len(answer) {
		end = len(answer)
	}
	for end > offsetBytes && end < len(answer) && !isUTF8RuneStart(answer[end]) {
		end--
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Subagent result %s (status=%s, bytes %d-%d of %d):\n", ref, record.Status, offsetBytes, end, len(answer))
	b.WriteString(answer[offsetBytes:end])
	if end < len(answer) {
		fmt.Fprintf(&b, "\n\nMore remains. Read with ref=%q and offset_bytes=%d.", ref, end)
	} else {
		b.WriteString("\n\nEnd of subagent result.")
	}
	return b.String(), record, nil
}

// CancelSubagentRun 取消指定运行：本进程内存中的运行会中止并标记取消，
// 只存在于账本里的未结算条目也会被标记取消。返回是否发生了状态变化。
func CancelSubagentRun(ref string) (bool, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return false, fmt.Errorf("ref is required")
	}
	if live := subagentruntime.GetSubagentRun(ref); live != nil {
		if isSettledRunStatus(live.Status) {
			return false, nil
		}
		if live.AbortController != nil {
			live.AbortController.Abort()
		}
		status := subagentruntime.RunStatusCancelled
		subagentruntime.UpdateSubagentRun(ref, subagentruntime.SubagentRunUpdate{Status: &status})
		return true, nil
	}
	for _, entry := range subagentruntime.ListSubagentLedger("") {
		if entry.RunID != ref {
			continue
		}
		if isSettledRunStatus(entry.Status) {
			return false, nil
		}
		status := subagentruntime.RunStatusCancelled
		subagentruntime.UpdateSubagentLedgerEntry(ref, subagentruntime.SubagentLedgerUpdate{Status: &status})
		return true, nil
	}
	return false, fmt.Errorf("no subagent run with ref %q", ref)
}

func isSettledRunStatus(status subagentruntime.SubagentRunStatus) bool {
	return status == subagentruntime.RunStatusDone ||
		status == subagentruntime.RunStatusFailed ||
		status == subagentruntime.RunStatusCancelled
}
