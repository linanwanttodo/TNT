// TUI 聊天的副作用：bash 运行状态提示、MCP 失败的一次性提示、子代理转录的标签。
//
// 来源：extensions/cli/src/ui/hooks/useTUIChatEffects.ts
package hooks

import (
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// BashToolRunningState 跟踪 Bash 工具是否正在运行（useBashToolRunning）。
type BashToolRunningState struct {
	mu      sync.Mutex
	running bool
	unsub   []func()
}

// UseBashToolRunning 订阅 Bash 工具开始/结束事件。
func UseBashToolRunning() *BashToolRunningState {
	state := &BashToolRunningState{}
	state.unsub = append(state.unsub,
		coreutils.BashToolEvents.On("started", func(args ...any) {
			state.mu.Lock()
			state.running = true
			state.mu.Unlock()
		}),
		coreutils.BashToolEvents.On("ended", func(args ...any) {
			state.mu.Lock()
			state.running = false
			state.mu.Unlock()
		}),
	)
	return state
}

// Running 报告 Bash 工具当前是否运行中。
func (s *BashToolRunningState) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Close 退订事件（对应组件卸载清理）。
func (s *BashToolRunningState) Close() {
	for _, unsub := range s.unsub {
		unsub()
	}
	s.unsub = nil
}

// ChatHistorySetter 是往聊天历史追加消息的更新器。
type ChatHistorySetter func(updater func(prev []core.ChatHistoryItem) []core.ChatHistoryItem)

// McpFailureNoticeState 对应 useMcpFailureNotice：只在 transcript 里提示一次。
type McpFailureNoticeState struct {
	mu       sync.Mutex
	reported bool
}

// UseMcpFailureNotice 创建并执行一次检查；返回的状态可在后续渲染继续调用 Report。
func UseMcpFailureNotice(mcp *coreservices.MCPServiceState, setChatHistory ChatHistorySetter) *McpFailureNoticeState {
	state := &McpFailureNoticeState{}
	state.Report(mcp, setChatHistory)
	return state
}

// Report 检查 MCP 连接失败并追加一条系统消息（多次调用只提示一次）。
func (s *McpFailureNoticeState) Report(mcp *coreservices.MCPServiceState, setChatHistory ChatHistorySetter) {
	var connections []coreservices.MCPConnectionInfo
	if mcp != nil {
		connections = mcp.Connections
	}
	names := utils.CollectFailedMcpServerNames(connections)
	if len(names) == 0 {
		return
	}
	s.mu.Lock()
	if s.reported {
		s.mu.Unlock()
		return
	}
	s.reported = true
	s.mu.Unlock()
	if setChatHistory == nil {
		return
	}
	joined := strings.Join(names, ", ")
	content := i18n.T("mcp.failed", map[string]any{"servers": joined}) + "\n" + i18n.T("mcp.failedHint", nil)
	setChatHistory(func(prev []core.ChatHistoryItem) []core.ChatHistoryItem {
		return append(prev, core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "system", Content: content},
			ContextItems: []core.ContextItemWithID{},
		})
	})
}

// SubagentViewSession 是子代理查看所需的最小会话信息。
type SubagentViewSession struct {
	ParentSessionID string
	SubagentType    string
}

// SubagentView 是子代理转录的标签。
type SubagentView struct {
	ParentSessionID string
	SubagentType    string
}

// UseSubagentView 为委托转录生成标签，让 composer 可以锁定并显示标题；
// 不是子代理会话时返回 nil。
func UseSubagentView(session *SubagentViewSession) *SubagentView {
	if session == nil {
		return nil
	}
	if session.ParentSessionID == "" {
		return nil
	}
	subagentType := session.SubagentType
	if subagentType == "" {
		subagentType = i18n.T("subagent.unlabeled", nil)
	}
	return &SubagentView{ParentSessionID: session.ParentSessionID, SubagentType: subagentType}
}
