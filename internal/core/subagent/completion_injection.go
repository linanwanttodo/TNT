// 后台子 agent 在自己的轮次里结束，远晚于派发它的父轮次。
// 仅靠 UI 通知，父模型除非记得轮询 TaskOutput，否则无法得知结果；
// 所以完成也作为一条用户消息注入父会话。标记让模型和持久历史都能把注入的完成
// 与用户真的输入区分开。
//
// 来源：core/subagent/completionInjection.ts
package subagent

import (
	"context"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
)

const SUBAGENT_COMPLETION_MARKER = "[subagent-completion]"

const COMPLETION_SUMMARY_LIMIT = 1000

const MAX_INJECTED_RUN_IDS = 200

var (
	injectedMu   sync.Mutex
	injectedRuns = map[string]bool{}
	injectedSeq  []string
)

func rememberInjected(runID string) {
	injectedMu.Lock()
	defer injectedMu.Unlock()
	if injectedRuns[runID] {
		return
	}
	injectedRuns[runID] = true
	injectedSeq = append(injectedSeq, runID)
	if len(injectedSeq) > MAX_INJECTED_RUN_IDS {
		oldest := injectedSeq[0]
		injectedSeq = injectedSeq[1:]
		delete(injectedRuns, oldest)
	}
}

func wasInjected(runID string) bool {
	injectedMu.Lock()
	defer injectedMu.Unlock()
	return injectedRuns[runID]
}

// ClearInjectedSubagentCompletions 是测试缝：忘掉本进程已投递的完成。
func ClearInjectedSubagentCompletions() {
	injectedMu.Lock()
	defer injectedMu.Unlock()
	injectedRuns = map[string]bool{}
	injectedSeq = nil
}

func utf16Len(text string) int {
	return len(utf16.Encode([]rune(text)))
}

func utf16Slice(text string, limit int) string {
	units := utf16.Encode([]rune(text))
	if len(units) <= limit {
		return text
	}
	return string(utf16.Decode(units[:limit]))
}

func completionSummaryOf(result SubAgentResult) (string, bool) {
	raw := result.Error
	if result.Success {
		raw = result.Response
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		if result.Success {
			return "(no report text)", false
		}
		return "Subagent failed.", false
	}
	if utf16Len(raw) <= COMPLETION_SUMMARY_LIMIT {
		return raw, false
	}
	return strings.TrimRight(utf16Slice(raw, COMPLETION_SUMMARY_LIMIT), " \t\r\n"), true
}

// FormatSubagentCompletion 生成注入父会话的用户消息：自包含，run id 定位子会话，
// 摘要足够决定下一步，并点名 TaskOutput 获取完整报告。
func FormatSubagentCompletion(run *SubagentRun, result SubAgentResult) string {
	summary, clipped := completionSummaryOf(result)
	status := "failed"
	if result.Success {
		status = "finished"
	}
	lines := []string{
		SUBAGENT_COMPLETION_MARKER,
		"Background subagent \"" + run.AgentType + "\" " + status + ".",
		"run_id: " + run.RunID,
		"session_id: " + run.SessionID,
		"result:",
		summary,
	}
	if clipped {
		lines = append(lines, "[summary truncated to 1000 characters]")
	}
	lines = append(lines, "", "Use TaskOutput with run_id "+run.RunID+" for the full report.")
	return strings.Join(lines, "\n")
}

func messageContentText(content any) string {
	if content == nil {
		return ""
	}
	if text, ok := content.(string); ok {
		return text
	}
	parts, ok := content.([]any)
	if !ok {
		return ""
	}
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		entry, ok := part.(map[string]any)
		if !ok || entry["type"] != "text" {
			continue
		}
		text, _ := entry["text"].(string)
		texts = append(texts, text)
	}
	return strings.Join(texts, "\n")
}

func historyHasCompletion(parentSessionID, runID string) bool {
	session := LoadSessionHook(parentSessionID)
	if session == nil {
		return false
	}
	marker := "run_id: " + runID
	for _, item := range session.History {
		text := messageContentText(item.Message.Content)
		if strings.Contains(text, SUBAGENT_COMPLETION_MARKER) && strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// InjectSubagentCompletion 把已结束的后台运行作为用户消息投递到父会话并唤醒轮次运行器。
// 运行被停止、本进程已投递、或父历史里已有该完成时返回 false。
func InjectSubagentCompletion(ctx context.Context, run *SubagentRun, result SubAgentResult) bool {
	if run.Status == RunStatusCancelled {
		return false
	}
	if wasInjected(run.RunID) {
		return false
	}
	if historyHasCompletion(run.ParentSessionID, run.RunID) {
		rememberInjected(run.RunID)
		return false
	}
	message := FormatSubagentCompletion(run, result)
	var services *engine.EngineServices
	if engine.HasEngineServices(ctx) {
		services = engine.GetEngineServices(ctx)
	}
	activeSessionID := ""
	if services != nil && services.SessionID != nil {
		activeSessionID = services.SessionID()
	}
	sameSession := activeSessionID == "" || activeSessionID == run.ParentSessionID
	if services == nil || services.QueueMessage == nil || !sameSession {
		// 另一个会话处于活动状态：排队会把完成投递到那个对话里，
		// 所以写入父会话历史，用户回来时它就在那里。
		if !appendToParentHistory(run.ParentSessionID, message) {
			return false
		}
		rememberInjected(run.RunID)
		return true
	}
	rememberInjected(run.RunID)
	go func() { _ = services.QueueMessage(message) }()
	return true
}

func appendToParentHistory(parentSessionID, message string) bool {
	session := LoadSessionHook(parentSessionID)
	if session == nil {
		return false
	}
	if UpdateSubagentSessionHook == nil {
		return false
	}
	history := append(append([]core.ChatHistoryItem{}, session.History...), core.ChatHistoryItem{
		Message: core.ChatMessage{
			Role:    "user",
			Content: message,
		},
		ContextItems: []core.ContextItemWithID{},
	})
	updated := UpdateSubagentSessionHook(parentSessionID, SubagentSessionPatch{History: history})
	return updated != nil
}
