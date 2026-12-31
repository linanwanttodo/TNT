// 文件说明：实现 Hub 的单回合执行流程，支持模拟回复与真实 ACP 提供方，并将过程事件广播给客户端。
package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/acp"
	"github.com/linanwanttodo/TNT/internal/server/obs"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
	"github.com/linanwanttodo/TNT/internal/server/providers"
)

// ACP 初始化与会话操作的超时时间。
const (
	acpInitTimeout    = 30 * time.Second
	acpSessionTimeout = 30 * time.Second
)

// runTurn 执行一轮对话：根据环境变量或会话智能体配置选择 ACP 提供方，不可用时按情况报错或走模拟回复。
func (h *Hub) runTurn(ctx context.Context, chatID, turnID string, turnIndex int, prompt string) {
	// 无论回合正常完成、失败还是被取消，退出时都计入完成次数。
	defer obs.AddTurnCompleted()
	// 回合结束后移除运行标记并清理基线快照。
	defer func() {
		h.mu.Lock()
		if run := h.runs[chatID]; run != nil && run.turnID == turnID {
			delete(h.runs, chatID)
		}
		h.mu.Unlock()
		// 回合结束（包括异常与取消）后清理尚未消费的基线快照。
		h.dropTurnBaseline(turnID)
	}()
	// 测试环境变量优先于提供方解析，便于注入假的 ACP 进程。
	if cmd := strings.TrimSpace(os.Getenv("BAREZEN_ACP_CMD")); cmd != "" {
		h.runTurnACP(ctx, cmd, chatID, turnID, prompt)
		return
	}
	// 读取会话选中的智能体，解析对应提供方命令。
	agentID, explicit := h.sessionAgent(chatID)
	provider, known := providers.Resolve(agentID)
	if known && provider.Available {
		h.runTurnACP(ctx, provider.CommandLine(), chatID, turnID, prompt)
		return
	}
	// 显式选择了智能体但二进制缺失时，明确上报创建失败并结束本轮。
	if explicit {
		message := fmt.Sprintf("provider %q is not available: binary %q not found in PATH", agentID, provider.Binary)
		if !known {
			message = fmt.Sprintf("unknown provider %q", agentID)
		}
		h.failProvider(chatID, turnID, agentID, message)
		return
	}
	// 未显式选择智能体且没有可用提供方时，保持原有模拟回复行为。
	h.runTurnSimulated(ctx, chatID, turnID, prompt)
}

// sessionAgent 返回会话当前使用的智能体及其是否由调用方显式选择。
// 会话不存在时返回空标识与 false，交由调用方走模拟回复路径。
func (h *Hub) sessionAgent(chatID string) (string, bool) {
	// 加锁读取会话字段，避免与并发更新冲突。
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[chatID]
	if s == nil {
		return "", false
	}
	return s.Agent, s.AgentExplicit
}

// failProvider 在提供方可执行文件缺失时广播创建失败事件。
// 事件同时携带会话和聊天频道标识，并随后以错误方式结束当前回合。
func (h *Hub) failProvider(chatID, turnID, providerID, message string) {
	// 广播 session/creationFailed，供前端立即提示缺少提供方。
	h.broadcast(protocol.EventMessage("session/creationFailed", map[string]any{
		"session": chatID,
		"chat":    chatID,
		"turnId":  turnID,
		"agent":   providerID,
		"message": message,
		"error":   map[string]any{"code": "provider_unavailable", "message": message},
	}))
	// 复用失败收尾逻辑，发出 chat/error 与 chat/turnComplete，避免界面卡住。
	h.failTurn(chatID, turnID, message)
}

// runTurnSimulated 在未配置真实提供方时生成模拟回复，并分段广播工具调用与增量文本事件。
func (h *Hub) runTurnSimulated(ctx context.Context, chatID, turnID, prompt string) {
	reply := fmt.Sprintf("Working on: %s. I inspected the workspace, drafted a plan and applied the first change.", prompt)
	partID := turnID + "-part-1"
	// 先广播模拟的工具调用开始与完成事件。
	h.broadcast(protocol.EventMessage("chat/toolCallStart", map[string]any{"chat": chatID, "turnId": turnID, "toolCallId": turnID + "-tc1", "toolName": "terminal", "displayName": "Run command"}))
	if !sleepCtx(ctx, 350*time.Millisecond) {
		return
	}
	h.broadcast(protocol.EventMessage("chat/toolCallComplete", map[string]any{"chat": chatID, "turnId": turnID, "toolCallId": turnID + "-tc1", "result": map[string]any{"title": "ls -la", "output": "app/ server/ go/ README.md"}}))
	// 将回复按每 6 个字符切片，逐步作为 chat/delta 事件推送以模拟流式输出。
	runes := []rune(reply)
	for i := 0; i < len(runes); i += 6 {
		end := i + 6
		if end > len(runes) {
			end = len(runes)
		}
		h.broadcast(protocol.EventMessage("chat/delta", map[string]any{"chat": chatID, "turnId": turnID, "partId": partID, "content": string(runes[i:end])}))
		if !sleepCtx(ctx, 60*time.Millisecond) {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	// 所有片段发送完成后正常结束回合。
	h.finishTurn(chatID, turnID, reply)
}

// runTurnACP 启动 ACP 子进程执行真实回合，并把增量、推理、工具调用与权限请求转换为协议事件。
func (h *Hub) runTurnACP(ctx context.Context, cmdLine, chatID, turnID, prompt string) {
	start := time.Now()
	partID := turnID + "-part-1"
	reasoningPartID := turnID + "-reasoning-1"
	var reply strings.Builder
	seenTools := map[string]bool{}
	parentACP := ""
	subagentIDs := map[string]bool{}
	// 记录各类响应片段是否已经发出起始的 chat/responsePart 事件。
	partStarted := map[string]bool{}
	// startPart 在片段首次出现时广播 chat/responsePart 起始事件。
	startPart := func(kind, id string, extra map[string]any) {
		if partStarted[id] {
			return
		}
		partStarted[id] = true
		part := map[string]any{"kind": kind, "id": id}
		for k, v := range extra {
			part[k] = v
		}
		h.broadcast(protocol.EventMessage("chat/responsePart", map[string]any{
			"chat": chatID, "turnId": turnID, "part": part,
		}))
	}

	client, err := acp.Start(acp.Options{
		Command:     cmdLine,
		Dir:         h.workspaceDir,
		AutoApprove: envBool("BAREZEN_ACP_AUTO_APPROVE"),
		OnUpdate: func(u acp.Update) {
			if ctx.Err() != nil {
				return
			}
			// 记录父会话 id，并识别子会话事件（子会话外层 sessionId 为其自身 id）。
			if u.SessionID != "" && (parentACP == "" || u.Kind == "subagent") {
				parentACP = u.SessionID
			}
			if u.Kind == "subagent" {
				if u.SubagentID != "" {
					subagentIDs[u.SubagentID] = true
					h.broadcast(protocol.EventMessage("chat/subagent", map[string]any{
						"chat": chatID, "turnId": turnID,
						"subagent": map[string]any{
							"id": u.SubagentID, "title": u.SubagentTitle,
							"description": u.SubagentDescription, "status": "running",
						},
					}))
				}
				return
			}
			if u.SessionID != "" && u.SessionID != parentACP && subagentIDs[u.SessionID] {
				h.handleSubagentUpdate(chatID, turnID, u.SessionID, u)
				return
			}
			// 更新回调按事件类型分别转换为对应的 chat/* 广播事件。
			switch u.Kind {
			case "delta":
				startPart("markdown", partID, nil)
				reply.WriteString(u.Text)
				h.broadcast(protocol.EventMessage("chat/delta", map[string]any{
					"chat": chatID, "turnId": turnID, "partId": partID, "content": u.Text,
				}))
			case "reasoning":
				startPart("reasoning", reasoningPartID, nil)
				h.broadcast(protocol.EventMessage("chat/reasoning", map[string]any{
					"chat": chatID, "turnId": turnID, "partId": reasoningPartID, "content": u.Text,
				}))
			case "userMessage":
				// 用户消息回显：追加到本轮用户回合文本，不再单独广播事件。
				if u.Text != "" {
					reply.WriteString("")
				}
			case "plan":
				startPart("plan", turnID+"-plan", nil)
				h.broadcast(protocol.EventMessage("chat/responsePart", map[string]any{
					"chat": chatID, "turnId": turnID,
					"part": map[string]any{"kind": "plan", "id": turnID + "-plan", "entries": u.Content},
				}))
			case "commands":
				h.broadcast(protocol.EventMessage("session/configChanged", map[string]any{
					"session": chatID, "availableCommands": u.Commands,
				}))
			case "configOptions":
				h.broadcast(protocol.EventMessage("session/configChanged", map[string]any{
					"session": chatID, "configOptions": u.ConfigOptions,
				}))
			case "mode":
				h.broadcast(protocol.EventMessage("session/configChanged", map[string]any{
					"session": chatID, "currentModeId": u.ModeID,
				}))
			case "sessionInfo":
				h.broadcast(protocol.EventMessage("session/metaChanged", map[string]any{
					"session": chatID, "meta": u.AgentInfo,
				}))
			case "toolCallStart":
				if u.ToolCallID == "" {
					return
				}
				seenTools[u.ToolCallID] = true
				// 工具调用片段同样以 chat/responsePart 起始事件通知客户端。
				startPart("toolCall", u.ToolCallID, map[string]any{
					"toolCall": map[string]any{
						"toolCallId": u.ToolCallID, "toolName": u.ToolName,
						"displayName": u.Title, "invocationMessage": u.Title, "status": u.Status,
					},
				})
				params := map[string]any{
					"chat": chatID, "turnId": turnID, "toolCallId": u.ToolCallID,
					"toolName": u.ToolName, "displayName": u.Title, "title": u.Title, "status": u.Status,
				}
				if u.Content != nil {
					params["content"] = u.Content
				}
				h.broadcast(protocol.EventMessage("chat/toolCallStart", params))
				h.broadcast(protocol.EventMessage("chat/toolCallReady", params))
				h.broadcast(protocol.EventMessage("chat/toolCallContentChanged", params))
				h.broadcast(protocol.EventMessage("chat/toolCallDelta", params))
			// 工具完成事件：若之前未见过该调用则补发开始事件，再发送结果。
			case "toolCallComplete":
				if u.ToolCallID == "" {
					return
				}
				if !seenTools[u.ToolCallID] {
					seenTools[u.ToolCallID] = true
					h.broadcast(protocol.EventMessage("chat/toolCallStart", map[string]any{
						"chat": chatID, "turnId": turnID, "toolCallId": u.ToolCallID,
						"toolName": u.ToolName, "displayName": u.Title, "title": u.Title, "status": u.Status,
					}))
				}
				result := map[string]any{
					"title": u.Title, "status": u.Status, "toolName": u.ToolName,
				}
				if u.Content != nil {
					result["content"] = u.Content
				}
				h.broadcast(protocol.EventMessage("chat/toolCallComplete", map[string]any{
					"chat": chatID, "turnId": turnID, "toolCallId": u.ToolCallID, "result": result,
				}))
			case "toolPermission":
				options := u.Options
				if len(options) == 0 {
					options = defaultConfirmationOptions()
				}
				h.broadcast(protocol.EventMessage("chat/toolCallAuthRequired", map[string]any{
					"chat": chatID, "turnId": turnID, "toolCallId": u.ToolCallID,
					"auth": map[string]any{
						"toolCallId":        u.ToolCallID,
						"toolName":          u.ToolName,
						"title":             u.Title,
						"confirmationTitle": confirmationTitleFor(u),
						"autoApproved":      u.AutoApproved,
						"optionId":          u.OptionID,
						"options":           options,
						"editable":          false,
					},
				}))
			}
		},
	})
	if err != nil {
		if ctx.Err() == nil {
			h.failTurn(chatID, turnID, err.Error())
		}
		return
	}
	defer client.Close()

	initCtx, cancelInit := context.WithTimeout(ctx, acpInitTimeout)
	// 初始化 ACP 客户端并加载已有会话，若无已有会话则创建新会话。
	_, err = client.Initialize(initCtx)
	cancelInit()
	if err != nil {
		if ctx.Err() == nil {
			h.failTurn(chatID, turnID, fmt.Sprintf("acp initialize: %v", err))
		}
		return
	}

	sessionID := h.acpSession(chatID)
	if sessionID != "" {
		loadCtx, cancelLoad := context.WithTimeout(ctx, acpSessionTimeout)
		err = client.LoadSession(loadCtx, h.workspaceDir, sessionID)
		cancelLoad()
		if err != nil && ctx.Err() == nil {
			sessionID = ""
		}
	}
	if sessionID == "" {
		newCtx, cancelNew := context.WithTimeout(ctx, acpSessionTimeout)
		var initialConfig json.RawMessage
		sessionID, initialConfig, err = client.NewSession(newCtx, h.workspaceDir)
		cancelNew()
		if err != nil {
			if ctx.Err() == nil {
				h.failTurn(chatID, turnID, fmt.Sprintf("acp session: %v", err))
			}
			return
		}
		h.setACPSession(chatID, sessionID)
		// 会话创建后立即把 ACP 下发的配置项（模式 / 模型等）推送给客户端。
		if len(initialConfig) > 0 {
			h.broadcast(protocol.EventMessage("session/configChanged", map[string]any{
				"session": chatID, "configOptions": initialConfig,
			}))
		}
	}

	// 若会话保存了提示词偏好（模型 / 模式 / 强度），在发送提示词前同步给 ACP 智能体。
	if pref := h.sessionPreference(chatID); len(pref) > 0 {
		for _, key := range []string{"model", "modelId", "mode", "modeId", "effort"} {
			if value, ok := pref[key]; ok && value != nil {
				cfgCtx, cancelCfg := context.WithTimeout(ctx, acpSessionTimeout)
				_ = client.SetConfigOption(cfgCtx, sessionID, key, value)
				cancelCfg()
			}
		}
	}
	// 发送提示词并等待回合完成，取消时直接返回。
	_, err = client.Prompt(ctx, sessionID, prompt)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		h.failTurn(chatID, turnID, err.Error())
		return
	}
	// 回合结束：所有子代理标记为完成。
	for id := range subagentIDs {
		h.broadcast(protocol.EventMessage("chat/subagentUpdate", map[string]any{
			"chat": chatID, "turnId": turnID, "subagent": map[string]any{"id": id, "status": "completed"},
		}))
	}
	// 正常完成后写入回合记录并附带耗时。
	h.finishTurnDuration(chatID, turnID, reply.String(), time.Since(start))
}

// acpSession 读取会话关联的 ACP 会话 ID。
func (h *Hub) acpSession(chatID string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.acpSessions[chatID]
}

// setACPSession 保存会话关联的 ACP 会话 ID。
func (h *Hub) setACPSession(chatID, sessionID string) {
	h.mu.Lock()
	if h.acpSessions == nil {
		h.acpSessions = map[string]string{}
	}
	h.acpSessions[chatID] = sessionID
	h.mu.Unlock()
}

// envBool 解析环境变量中的布尔值。
func envBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// failTurn 广播回合错误与结束事件，将会话状态置为空闲并持久化。
func (h *Hub) failTurn(chatID, turnID, message string) {
	now := time.Now().UnixMilli()
	// 回合失败时丢弃本轮基线，避免累积无效快照记录。
	h.dropTurnBaseline(turnID)
	h.broadcast(protocol.EventMessage("chat/error", map[string]any{
		"chat": chatID, "turnId": turnID, "duration": now,
		"part": map[string]any{"message": message},
	}))
	h.mu.Lock()
	var snap stateSnapshot
	if s := h.sessions[chatID]; s != nil {
		s.Status = "idle"
		s.UpdatedAt = now
		snap = h.snapshotLocked()
	}
	child := h.snapshotSessionLocked(chatID)
	h.mu.Unlock()
	if snap.version > 0 {
		h.persist(snap)
	}
	h.notifySubagent(child, true)
	// 在广播 turnComplete 前移除运行标记，允许客户端收到事件后立即发送下一条消息。
	h.releaseRun(chatID, turnID)
	h.broadcast(protocol.EventMessage("chat/turnComplete", map[string]any{"chat": chatID, "turnId": turnID, "duration": now}))
}

// releaseRun 移除指定回合的运行标记。
func (h *Hub) releaseRun(chatID, turnID string) {
	h.mu.Lock()
	if run := h.runs[chatID]; run != nil && run.turnID == turnID {
		delete(h.runs, chatID)
	}
	h.mu.Unlock()
}

// finishTurn 以零耗时正常结束回合。
func (h *Hub) finishTurn(chatID, turnID, reply string) {
	h.finishTurnDuration(chatID, turnID, reply, 0)
}

// finishTurnDuration 追加助手回合、记录检查点并广播回合完成事件及耗时。
func (h *Hub) finishTurnDuration(chatID, turnID, reply string, duration time.Duration) {
	now := time.Now().UnixMilli()
	assistantTurnID := ""
	// 先对比回合前后哈希，得到本回合实际改动的文件与统一差异。
	changes := h.collectTurnChanges(turnID)
	h.mu.Lock()
	var snap stateSnapshot
	if s := h.sessions[chatID]; s != nil {
		assistantTurnID = fmt.Sprintf("%s-t%d", chatID, len(s.Turns)+1)
		s.Turns = append(s.Turns, Turn{ID: assistantTurnID, Role: "assistant", Text: reply, CreatedAt: now, RunTurnID: turnID, Changes: changes})
		s.Status = "idle"
		s.UpdatedAt = now
		snap = h.snapshotLocked()
	}
	child := h.snapshotSessionLocked(chatID)
	h.mu.Unlock()
	if snap.version > 0 {
		h.persist(snap)
	}
	h.notifySubagent(child, true)
	// 回合完成时记录检查点，回退时按该检查点恢复工作区。
	if assistantTurnID != "" {
		h.recordCheckpoint(chatID, assistantTurnID, turnID)
	}
	// 收尾（含检查点快照）完成后才移除运行标记，避免排空等待提前返回时与快照写盘竞争。
	h.releaseRun(chatID, turnID)
	params := map[string]any{"chat": chatID, "turnId": turnID, "turn": assistantTurnID, "duration": duration.Milliseconds()}
	// 从回复文本中提取文件链接与 issue 链接，供客户端渲染可点击引用。
	if links := ExtractFileLinks(reply); len(links) > 0 {
		params["fileLinks"] = links
	}
	if issues := ExtractIssueLinks(reply); len(issues) > 0 {
		params["issueLinks"] = issues
	}
	// 只有存在文件改动时才附带 changes 字段，保持无改动回合的事件体积不变。
	if len(changes) > 0 {
		params["changes"] = changes
	}
	// 回合结束前广播用量事件，按字符数估算输入/输出 token。
	h.broadcast(protocol.EventMessage("chat/usage", map[string]any{
		"chat": chatID, "turnId": turnID,
		"usage": map[string]any{
			"inputTokens":     int64(estimateTokens(reply)) + 16,
			"outputTokens":    int64(estimateTokens(reply)),
			"cacheReadTokens": int64(0),
			"model":           h.sessionModel(chatID),
		},
	}))
	h.broadcast(protocol.EventMessage("chat/turnComplete", params))
	// 若本回合产生了文件改动，同时广播 changeset 事件族。
	if len(changes) > 0 {
		h.broadcast(protocol.EventMessage("changeset/contentChanged", map[string]any{"chat": chatID, "turnId": turnID, "files": changes}))
		h.broadcast(protocol.EventMessage("changeset/operationsChanged", map[string]any{"chat": chatID, "turnId": turnID, "operations": len(changes)}))
		h.broadcast(protocol.EventMessage("changeset/filesReviewChanged", map[string]any{"chat": chatID, "turnId": turnID, "files": changes}))
	}
	for _, c := range changes {
		h.broadcast(protocol.EventMessage("changeset/fileSet", map[string]any{
			"chat": chatID, "turnId": turnID, "file": c,
		}))
	}
	if len(changes) > 0 {
		h.broadcast(protocol.EventMessage("changeset/statusChanged", map[string]any{"chat": chatID, "turnId": turnID, "status": "completed"}))
		h.broadcast(protocol.EventMessage("changeset/operationStatusChanged", map[string]any{"chat": chatID, "turnId": turnID, "status": "completed"}))
		h.broadcast(protocol.EventMessage("session/changesetsChanged", map[string]any{"session": chatID, "changesets": changes}))
		h.broadcast(protocol.EventMessage("chat/changesetsChanged", map[string]any{"chat": chatID, "changesets": changes}))
	}
}

// sleepCtx 等待指定时长，若上下文被取消则提前返回 false。
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// estimateTokens 按 4 个字符约 1 个 token 粗略估算文本用量。
func estimateTokens(text string) int {
	n := len([]rune(text))
	if n == 0 {
		return 0
	}
	return (n + 3) / 4
}

// sessionPreference 返回指定会话保存的提示词偏好副本。
func (h *Hub) sessionPreference(chatID string) map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[chatID]
	if s == nil || len(s.Preference) == 0 {
		return nil
	}
	out := make(map[string]any, len(s.Preference))
	for k, v := range s.Preference {
		out[k] = v
	}
	return out
}

// sessionModel 返回指定会话当前使用的模型名，用于用量事件。
func (h *Hub) sessionModel(chatID string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.sessions[chatID]; s != nil {
		return s.Model
	}
	return ""
}

// defaultConfirmationOptions 返回与 Air 的 ConfirmationOption 相同的默认审批选项。
// kind 取值为 approve / deny，group 为可选的按钮分组编号。
func defaultConfirmationOptions() []map[string]any {
	return []map[string]any{
		{"id": "approve", "label": "Approve", "kind": "approve"},
		{"id": "deny", "label": "Deny", "kind": "deny"},
	}
}

// confirmationTitleFor 按工具类型生成审批卡片的标题，文案取自 remote_permission_* 字符串。
func confirmationTitleFor(u acp.Update) string {
	name := strings.ToLower(u.ToolName + " " + u.Title)
	switch {
	case strings.Contains(name, "mcp"):
		return "Run MCP tool?"
	case strings.Contains(name, "execute") || strings.Contains(name, "terminal") || strings.Contains(name, "command") || strings.Contains(name, "bash") || strings.Contains(name, "shell"):
		return "Run command?"
	case strings.Contains(name, "edit") || strings.Contains(name, "write") || strings.Contains(name, "patch"):
		return "Make edits?"
	case strings.Contains(name, "read"):
		return "Read file?"
	case strings.Contains(name, "plan"):
		return "Approve plan"
	}
	if u.Title != "" {
		return u.Title
	}
	return "Permission requested"
}
