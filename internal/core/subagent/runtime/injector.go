// 读取子 agent 的转录（给父会话/界面查看），并附带该子会话的运行状态。
//
// 来源：core/subagent/runtime/injector.ts
package runtime

import "github.com/linanwanttodo/TNT/internal/core"

// SubagentSession 是会话存储的最小镜像。
type SubagentSession struct {
	SessionID               string
	ParentSessionID         string
	SubagentType            string
	History                 []core.ChatHistoryItem
	PendingSubagentMessages []string
}

// LoadSessionByID 由 session 包注入；未注入时读取返回 nil。
var LoadSessionByID func(sessionID string) *SubagentSession

// ReadSubagentTranscriptResult 是读到的子转录。
type ReadSubagentTranscriptResult struct {
	SessionID string
	Messages  []core.ChatHistoryItem
	Status    string
}

// ReadSubagentTranscript 读取子会话转录；无权控制或会话不存在时返回 nil。
func ReadSubagentTranscript(sessionID, parentSessionID string) *ReadSubagentTranscriptResult {
	if LoadSessionByID == nil {
		return nil
	}
	session := LoadSessionByID(sessionID)
	if session == nil {
		return nil
	}
	target := &SubagentSessionIdentity{
		ParentSessionID: session.ParentSessionID,
		SubagentType:    session.SubagentType,
	}
	if !CanControlSubagentSession(target, parentSessionID, "", nil) {
		return nil
	}
	messages := append([]core.ChatHistoryItem{}, session.History...)
	for _, content := range session.PendingSubagentMessages {
		messages = append(messages, core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "user", Content: content},
			ContextItems: []core.ContextItemWithID{},
		})
	}
	status := "persisted"
	if run := FindSubagentRunBySessionID(sessionID); run != nil && run.Status != "" {
		status = string(run.Status)
	}
	return &ReadSubagentTranscriptResult{SessionID: sessionID, Messages: messages, Status: status}
}
