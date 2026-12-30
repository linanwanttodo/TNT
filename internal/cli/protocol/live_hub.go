// 共享会话的终端一侧：同一时刻只挂一个运行时句柄，/clear、/resume 与会话
// 选择器都会替换它，所以每次使用都重新查询会话信息而不是缓存。
//
// 来源：extensions/cli/src/protocol/liveHub.ts
package protocol

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LiveSessionInfo 是终端侧当前的会话信息。
type LiveSessionInfo struct {
	SessionID          string `json:"sessionId"`
	Title              string `json:"title"`
	WorkspaceDirectory string `json:"workspaceDirectory"`
}

// LiveRuntime 是 TUI 运行时句柄。回调为 nil 表示该能力不存在（对应 TS 可选方法）。
type LiveRuntime struct {
	// RuntimeID 在一个 TUI 进程内稳定；第二次绑定会替换第一次。
	RuntimeID string
	// HandleUserMessage 把浏览器的文字送入与键盘输入相同的输入路径。
	HandleUserMessage func(text string)
	// Session 每次使用时询问，绝不缓存。
	Session func() LiveSessionInfo
	// WorkingDir 返回工作目录。
	WorkingDir func() string
	// ProviderInfo 返回提供方与模型名。
	ProviderInfo func() (provider string, model string)
	// RunCommand 仅屏幕自己能回答的命令（可空）。
	RunCommand func(ctx context.Context, name string, args []string) (string, error)
	// SelectSession 浏览器从列表恢复会话时移动屏幕（可空）。
	SelectSession func(sessionID string) error
}

// screenCommands 是只有屏幕自己拥有、绝不发给模型的命令。
var screenCommands = map[string]bool{
	"status": true, "cost": true, "help": true, "model": true, "diff": true,
	"jobs": true, "theme": true, "clear": true, "compact": true,
}

// RemoteOutcome 是浏览器文字的处理结果。
type RemoteOutcome struct {
	Kind   string // "sent" | "command" | "unbound"
	Output string
}

// LiveHub 是浏览器与屏幕之间的接缝。
type LiveHub struct {
	mu          sync.Mutex
	live        *LiveRuntime
	eventSeq    int64
	turnCounter int
	turnID      string
	now         func() int64
}

// NewLiveHub 创建空 hub。
func NewLiveHub() *LiveHub {
	return &LiveHub{turnID: "live-0", now: func() int64 { return time.Now().UnixMilli() }}
}

// LiveHubSingleton 是每个进程唯一的 hub。
var LiveHubSingleton = NewLiveHub()

// Bind 绑定运行时并通知会话变化。
func (h *LiveHub) Bind(runtime *LiveRuntime) {
	h.mu.Lock()
	h.live = runtime
	h.mu.Unlock()
	h.publish(AgentEvent{Type: "session.changed"})
}

// Unbind 仅当 runtimeID 匹配当前绑定时解除。
func (h *LiveHub) Unbind(runtimeID string) {
	h.mu.Lock()
	if h.live != nil && h.live.RuntimeID == runtimeID {
		h.live = nil
	}
	h.mu.Unlock()
}

// Current 返回当前运行时。
func (h *LiveHub) Current() *LiveRuntime {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.live
}

// IsBound 报告是否有运行时。
func (h *LiveHub) IsBound() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.live != nil
}

// AcceptRemoteText 连接点 1：浏览器的文字变成一次 TUI 回合或屏幕命令。
func (h *LiveHub) AcceptRemoteText(text string) (RemoteOutcome, error) {
	h.mu.Lock()
	live := h.live
	h.mu.Unlock()
	if live == nil {
		return RemoteOutcome{Kind: "unbound"}, nil
	}
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "/") && live.RunCommand != nil {
		fields := strings.Fields(trimmed[1:])
		if len(fields) > 0 && screenCommands[strings.ToLower(fields[0])] {
			output, err := live.RunCommand(context.Background(), fields[0], fields[1:])
			if err != nil {
				output = ""
			}
			h.publishCommandOutput(trimmed, output)
			return RemoteOutcome{Kind: "command", Output: output}, nil
		}
	}
	if live.HandleUserMessage != nil {
		live.HandleUserMessage(text)
	}
	return RemoteOutcome{Kind: "sent"}, nil
}

// PublishTurnStarted 连接点 3：终端接受的输入成为事实。
func (h *LiveHub) PublishTurnStarted(userInput string) {
	h.mu.Lock()
	live := h.live
	if live == nil {
		h.mu.Unlock()
		return
	}
	h.turnCounter++
	h.turnID = "live-" + strconv.Itoa(h.turnCounter)
	h.eventSeq = 0
	h.mu.Unlock()
	model := ""
	if live.ProviderInfo != nil {
		_, model = live.ProviderInfo()
	}
	h.publish(AgentEvent{Type: "turn.started", Model: model, HistoryLength: 0, UserInput: userInput})
}

// PublishContent 发布回答增量。
func (h *LiveHub) PublishContent(delta string) {
	if delta != "" {
		h.publish(AgentEvent{Type: "content.delta", Delta: delta})
	}
}

// PublishReasoning 发布推理增量。
func (h *LiveHub) PublishReasoning(delta string) {
	if delta != "" {
		h.publish(AgentEvent{Type: "reasoning.delta", Delta: delta})
	}
}

// PublishToolStarted 发布工具开始事件。
func (h *LiveHub) PublishToolStarted(toolName string, args any, toolCallID string) {
	h.publish(AgentEvent{Type: "tool.started", ToolName: toolName, Args: args, ToolCallID: toolCallID})
}

// PublishToolFinished 发布工具结束事件。
func (h *LiveHub) PublishToolFinished(toolName, status, result, toolCallID string) {
	h.publish(AgentEvent{Type: "tool.finished", ToolName: toolName, Status: status, Result: result, ToolCallID: toolCallID})
}

// TurnCompletedOptions 是回合完成事件的选项。
type TurnCompletedOptions struct {
	Interrupted bool
	Content     string
	Usage       *TurnUsageProjection
}

// PublishTurnCompleted 发布回合完成或中断事件。
func (h *LiveHub) PublishTurnCompleted(options TurnCompletedOptions) {
	if options.Interrupted {
		h.publish(AgentEvent{Type: "turn.interrupted", Reason: "user_abort", TurnTotals: options.Usage})
		return
	}
	content := options.Content
	h.publish(AgentEvent{Type: "turn.completed", Content: &content, TurnTotals: options.Usage})
}

// PublishTurnFailed 发布回合失败事件。
func (h *LiveHub) PublishTurnFailed(message string) {
	h.publish(AgentEvent{Type: "turn.failed", Message: message})
}

// PublishCommandOutput 用一段短回合投影命令行答案，不触碰共享会话历史。
func (h *LiveHub) PublishCommandOutput(command, output string) {
	h.publishCommandOutput(command, output)
}

func (h *LiveHub) publishCommandOutput(command, output string) {
	h.mu.Lock()
	live := h.live
	if live == nil {
		h.mu.Unlock()
		return
	}
	h.turnCounter++
	h.turnID = "live-cmd-" + strconv.Itoa(h.turnCounter)
	h.eventSeq = 0
	h.mu.Unlock()
	model := ""
	if live.ProviderInfo != nil {
		_, model = live.ProviderInfo()
	}
	h.publish(AgentEvent{Type: "turn.started", Model: model, HistoryLength: 0, UserInput: command})
	h.publish(AgentEvent{Type: "content.delta", Delta: output})
	content := output
	h.publish(AgentEvent{Type: "turn.completed", Content: &content})
}

// NotifySessionChanged 让浏览器视图失效（/clear、/resume、选择器切换）。
func (h *LiveHub) NotifySessionChanged() {
	h.mu.Lock()
	live := h.live
	h.mu.Unlock()
	if live == nil {
		return
	}
	h.publish(AgentEvent{Type: "session.changed"})
}

func (h *LiveHub) publish(partial AgentEvent) {
	h.mu.Lock()
	live := h.live
	if live == nil {
		h.mu.Unlock()
		return
	}
	h.eventSeq++
	seq := h.eventSeq
	turnID := h.turnID
	now := h.now
	h.mu.Unlock()
	sessionID := ""
	if live.Session != nil {
		sessionID = live.Session().SessionID
	}
	event := partial
	event.SessionID = sessionID
	event.TurnID = turnID
	event.Seq = seq
	event.Timestamp = now()
	PublishAgentEvent(event)
}

// AcceptRemoteTextViaBridge 是宿主引擎的浏览器到屏幕接缝：未绑定返回 false。
func AcceptRemoteTextViaBridge(text string) (bool, error) {
	if !LiveHubSingleton.IsBound() {
		return false, nil
	}
	outcome, err := LiveHubSingleton.AcceptRemoteText(text)
	if err != nil {
		return false, err
	}
	return outcome.Kind != "unbound", nil
}

// ResetLiveHubForTesting 测试用：清空单例状态。
func ResetLiveHubForTesting() {
	if current := LiveHubSingleton.Current(); current != nil {
		LiveHubSingleton.Unbind(current.RuntimeID)
	}
	LiveHubSingleton.mu.Lock()
	LiveHubSingleton.eventSeq = 0
	LiveHubSingleton.turnCounter = 0
	LiveHubSingleton.mu.Unlock()
}
