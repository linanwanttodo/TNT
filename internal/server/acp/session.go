// 文件说明：实现 ACP 客户端会话流程，包括初始化握手、创建/加载会话、发送提示词与处理会话更新事件。
package acp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Implementation 描述客户端或智能体的名称与版本信息。
type Implementation struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Title   string `json:"title,omitempty"`
}

// InitializeResult 是智能体对 initialize 握手的响应。
type InitializeResult struct {
	ProtocolVersion   int            `json:"protocolVersion"`
	AgentCapabilities map[string]any `json:"agentCapabilities"`
	AgentInfo         map[string]any `json:"agentInfo"`
}

// Initialize 使用客户端支持的能力执行 ACP 握手。
func (c *Client) Initialize(ctx context.Context) (InitializeResult, error) {
	timeout := c.opts.InitTimeout
	if timeout <= 0 {
		timeout = defaultInitTimeout
	}
	ictx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// 声明文件读写与终端能力，并附上客户端实现名称与版本。
	params := map[string]any{
		"protocolVersion": ProtocolVersion,
		"clientCapabilities": map[string]any{
			"fs": map[string]any{
				"readTextFile":  true,
				"writeTextFile": true,
			},
			"terminal": true,
			// 声明支持布尔型 configOptions（如 Ultracode 这类开关）。
			"session": map[string]any{
				"configOptions": map[string]any{"boolean": map[string]any{}},
			},
		},
		"clientInfo": Implementation{Name: "tnt", Version: "1.0.0"},
	}
	var res InitializeResult
	err := c.Request(ictx, "initialize", params, &res)
	return res, err
}

// NewSession 在指定工作目录下创建新的智能体会话，返回会话 ID 与初始配置项。
func (c *Client) NewSession(ctx context.Context, cwd string) (string, json.RawMessage, error) {
	var res struct {
		SessionID     string          `json:"sessionId"`
		ConfigOptions json.RawMessage `json:"configOptions"`
		Modes         json.RawMessage `json:"modes"`
		Models        json.RawMessage `json:"models"`
	}
	err := c.Request(ctx, "session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	}, &res)
	if err != nil {
		return "", nil, err
	}
	if res.SessionID == "" {
		return "", nil, errors.New("acp: session/new returned no sessionId")
	}
	// 优先使用服务端返回的 configOptions；否则把 modes / models 转成统一配置项。
	config := res.ConfigOptions
	if len(config) == 0 || string(config) == "null" {
		opts := make([]map[string]any, 0, 2)
		if len(res.Modes) > 0 && string(res.Modes) != "null" {
			var m struct {
				CurrentModeID  string `json:"currentModeId"`
				AvailableModes []struct {
					ID          string `json:"id"`
					Name        string `json:"name"`
					Description string `json:"description"`
				} `json:"availableModes"`
			}
			if json.Unmarshal(res.Modes, &m) == nil && len(m.AvailableModes) > 0 {
				values := make([]map[string]any, 0, len(m.AvailableModes))
				for _, item := range m.AvailableModes {
					values = append(values, map[string]any{"value": item.ID, "name": item.Name, "description": item.Description})
				}
				opts = append(opts, map[string]any{"id": "mode", "name": "Mode", "category": "mode", "type": "select", "currentValue": m.CurrentModeID, "options": values})
			}
		}
		if len(res.Models) > 0 && string(res.Models) != "null" {
			var m struct {
				CurrentModelID  string `json:"currentModelId"`
				AvailableModels []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"availableModels"`
			}
			if json.Unmarshal(res.Models, &m) == nil && len(m.AvailableModels) > 0 {
				values := make([]map[string]any, 0, len(m.AvailableModels))
				for _, item := range m.AvailableModels {
					values = append(values, map[string]any{"value": item.ID, "name": item.Name})
				}
				opts = append(opts, map[string]any{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": m.CurrentModelID, "options": values})
			}
		}
		if len(opts) > 0 {
			if buf, err := json.Marshal(opts); err == nil {
				config = buf
			}
		}
	}
	return res.SessionID, config, nil
}

// LoadSession 请求智能体恢复已有会话。
func (c *Client) LoadSession(ctx context.Context, cwd, sessionID string) error {
	return c.Request(ctx, "session/load", map[string]any{
		"sessionId":  sessionID,
		"cwd":        cwd,
		"mcpServers": []any{},
	}, nil)
}

// SetConfigOption 发送 session/set_config_option 请求，切换会话的模型 / 模式等配置项。
func (c *Client) SetConfigOption(ctx context.Context, sessionID, configID string, value any) error {
	return c.Request(ctx, "session/set_config_option", map[string]any{
		"sessionId": sessionID,
		"configId":  configID,
		"value":     value,
	}, nil)
}

// Steering 发送 `_session/steering` 请求，在回合进行中补充引导内容。
func (c *Client) Steering(ctx context.Context, sessionID, text string) error {
	return c.Request(ctx, "_session/steering", map[string]any{
		"sessionId": sessionID,
		"prompt": []any{
			map[string]any{"type": "text", "text": text},
		},
	}, nil)
}

// Cancel 为正在执行的提示词发送 session/cancel 通知。
func (c *Client) Cancel(sessionID string) error {
	return c.Notify("session/cancel", map[string]any{"sessionId": sessionID})
}

// promptOutcome 保存提示词请求的结果与错误。
type promptOutcome struct {
	reason string
	err    error
}

// Prompt 发送用户提示词并等待智能体完成回合。
// 上下文被取消时发送 session/cancel，短暂等待智能体退出后返回上下文错误。
func (c *Client) Prompt(ctx context.Context, sessionID, text string) (string, error) {
	timeout := c.opts.RequestTimeout
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// 组装文本提示词参数，在后台协程中发起会话请求。
	params := map[string]any{
		"sessionId": sessionID,
		"prompt": []any{
			map[string]any{"type": "text", "text": text},
		},
	}
	out := make(chan promptOutcome, 1)
	go func() {
		var res struct {
			StopReason string `json:"stopReason"`
		}
		err := c.Request(pctx, "session/prompt", params, &res)
		out <- promptOutcome{reason: res.StopReason, err: err}
	}()

	// 等待请求完成或上下文取消；取消时发送 session/cancel 并最多等待 2 秒。
	select {
	case r := <-out:
		return r.reason, r.err
	case <-ctx.Done():
		_ = c.Cancel(sessionID)
		select {
		case r := <-out:
			if r.err != nil && !errors.Is(r.err, context.DeadlineExceeded) && !errors.Is(r.err, context.Canceled) {
				return r.reason, ctx.Err()
			}
			return r.reason, ctx.Err()
		case <-time.After(2 * time.Second):
			return "", ctx.Err()
		}
	}
}

// handleSessionUpdate 解析智能体推送的会话更新，将其映射为内部 Update 类型并回调。
func (c *Client) handleSessionUpdate(params json.RawMessage) {
	var p struct {
		SessionID string         `json:"sessionId"`
		Update    map[string]any `json:"update"`
	}
	if json.Unmarshal(params, &p) != nil || p.Update == nil {
		return
	}
	kind, _ := p.Update["sessionUpdate"].(string)
	u := Update{SessionID: p.SessionID}
	// 按更新类型转换：消息块转为 delta，思考块转为 reasoning，工具调用转为开始/完成事件。
	switch kind {
	case "agent_message_chunk":
		u.Kind = "delta"
		u.Text = updateText(p.Update)
		if u.Text == "" {
			return
		}
	case "agent_thought_chunk":
		u.Kind = "reasoning"
		u.Text = updateText(p.Update)
		if u.Text == "" {
			return
		}
	case "tool_call":
		u.Kind = "toolCallStart"
		fillToolCall(&u, p.Update)
	case "tool_call_update":
		u.Kind = "toolCallComplete"
		fillToolCall(&u, p.Update)
	case "user_message_chunk":
		// 用户消息回显块，交给上层决定是否展示。
		u.Kind = "userMessage"
		u.Text = updateText(p.Update)
	case "plan", "plan_update":
		// 计划条目更新。
		u.Kind = "plan"
		u.Content = p.Update["entries"]
	case "available_commands_update":
		// 可用斜杠命令列表更新。
		u.Kind = "commands"
		u.Commands = p.Update["availableCommands"]
	case "config_option_update":
		// 会话配置项（模型 / 模式等）更新。
		u.Kind = "configOptions"
		u.ConfigOptions = p.Update["configOptions"]
	case "current_mode_update":
		// 当前模式切换。
		u.Kind = "mode"
		u.ModeID, _ = p.Update["currentModeId"].(string)
		u.Text = u.ModeID
	case "session_info_update":
		// 会话元信息更新（含智能体信息）。
		u.Kind = "sessionInfo"
		u.AgentInfo = p.Update["_meta"]
	case "subagent_update":
		// 子代理声明：outer sessionId 是父会话，update.sessionId 是子会话。
		u.Kind = "subagent"
		u.SubagentID, _ = p.Update["sessionId"].(string)
		u.SubagentTitle, _ = p.Update["title"].(string)
		u.SubagentDescription, _ = p.Update["description"].(string)
		u.SubagentStatus, _ = p.Update["status"].(string)
	case "turn_end", "turn_complete":
		u.Kind = "turnEnd"
	default:
		return
	}
	c.emit(u)
}

// emit 将更新事件交给配置的回调函数。
func (c *Client) emit(u Update) {
	if c.opts.OnUpdate != nil {
		c.opts.OnUpdate(u)
	}
}

// fillToolCall 从更新负载中提取工具调用 ID、标题、类型、状态与内容。
func fillToolCall(u *Update, m map[string]any) {
	u.ToolCallID, _ = m["toolCallId"].(string)
	u.Title, _ = m["title"].(string)
	u.ToolName, _ = m["kind"].(string)
	if u.ToolName == "" {
		u.ToolName = u.Title
	}
	u.Status, _ = m["status"].(string)
	if content, ok := m["content"]; ok {
		u.Content = content
	} else if raw, ok := m["rawOutput"]; ok {
		u.Content = raw
	} else if raw, ok := m["rawInput"]; ok {
		u.Content = raw
	}
}

// updateText 从更新负载中提取文本内容，兼容字符串、对象与内容块数组三种结构。
func updateText(m map[string]any) string {
	if s, ok := m["text"].(string); ok {
		return s
	}
	switch content := m["content"].(type) {
	case string:
		return content
	case map[string]any:
		if s, ok := content["text"].(string); ok {
			return s
		}
	case []any:
		var b strings.Builder
		for _, item := range content {
			block, ok := item.(map[string]any)
			if !ok {
				continue
			}
			typ, _ := block["type"].(string)
			if typ != "" && typ != "text" {
				continue
			}
			if s, ok := block["text"].(string); ok {
				b.WriteString(s)
			}
		}
		return b.String()
	}
	return ""
}
