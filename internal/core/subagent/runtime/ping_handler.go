// 子代理向父代理请求输入：把运行置为 waiting_input、中止当前执行，并广播
// `subagent.ping` 事件让父会话的界面亮起输入请求。
//
// 事件总线由其它批次移植；这里以可注入钩子表达，未接线时只做状态迁移。
//
// 来源：core/subagent/runtime/pingHandler.ts
package runtime

import (
	"errors"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// PublishAgentEventHook 对应 protocol.PublishAgentEvent。
var PublishAgentEventHook func(event map[string]any)

// RequestParentInput 让运行进入等待父输入状态并发事件；消息为空时报错。
func RequestParentInput(run *SubagentRun, message string) error {
	content := strings.TrimSpace(message)
	if content == "" {
		text := i18n.T("subagent.parentInputMessageRequired", nil)
		if !i18n.HasKey("subagent.parentInputMessageRequired") {
			text = "A parent-input request needs a message."
		}
		return errors.New(text)
	}
	status := RunStatusWaitingInput
	UpdateSubagentRun(run.RunID, SubagentRunUpdate{Status: &status})
	if run.AbortController != nil {
		run.AbortController.Abort()
	}
	if PublishAgentEventHook != nil {
		PublishAgentEventHook(map[string]any{
			"type":           "subagent.ping",
			"sessionId":      run.ParentSessionID,
			"turnId":         run.RunID,
			"seq":            1,
			"timestamp":      time.Now().UnixMilli(),
			"agentName":      run.AgentType,
			"childSessionId": run.SessionID,
			"content":        content,
		})
	}
	return nil
}
