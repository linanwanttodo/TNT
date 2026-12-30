// 文件用途：已运行子代理的消息队列：排队转向消息并在恢复时一次性取走。
//
// 来源：extensions/cli/src/subagent/runtime/resumer.ts
package runtime

import (
	"strings"

	coreruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

// QueueSubagentMessage 追加一条非空转向消息并同步账本。
func QueueSubagentMessage(run *coreruntime.SubagentRun, message string) {
	content := strings.TrimSpace(message)
	if content == "" {
		return
	}
	run.PendingMessages = append(run.PendingMessages, content)
	coreruntime.UpdateSubagentRun(run.RunID, coreruntime.SubagentRunUpdate{PendingMessages: run.PendingMessages})
}

// TakePendingMessages 取走全部排队消息（返回顺序副本并清空原队列）。
func TakePendingMessages(run *coreruntime.SubagentRun) []string {
	pending := append([]string{}, run.PendingMessages...)
	run.PendingMessages = []string{}
	coreruntime.UpdateSubagentRun(run.RunID, coreruntime.SubagentRunUpdate{PendingMessages: run.PendingMessages})
	return pending
}
