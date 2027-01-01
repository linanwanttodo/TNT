// 文件说明：内置 ACP 控制端：把 TUI 当前会话与外部 ACP 智能体会话注册成 ACP 会话，
// 对外经 NDJSON 流（本机 Unix socket 或 stdio）提供 session/list、session/new、
// session/prompt、session/cancel、session/close 等 ACP 方法。
package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/linanwanttodo/TNT/internal/cli/protocol"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/relay"
	serveracp "github.com/linanwanttodo/TNT/internal/server/acp"
	"github.com/linanwanttodo/TNT/internal/version"
)

// ControlSession 是 ACP 控制端对外暴露的一条会话。
type ControlSession struct {
	SessionID string `json:"sessionId"`
	Title     string `json:"title,omitempty"`
	CWD       string `json:"cwd,omitempty"`
	Kind      string `json:"kind"`   // live：TUI 当前会话；agent：外部 ACP 智能体
	Status    string `json:"status"` // idle | running
	Agent     string `json:"agent,omitempty"`
}

// LiveControlSource 是 TUI 会话向控制端提供的当前会话信息与中断入口。
type LiveControlSource struct {
	Session func() ControlSession
	Cancel  func()
}

type controlAgent struct {
	ControlSession
	client         *serveracp.Client
	agentSessionID string
}

// Control 是 ACP 控制端：维护会话表并为每条连接分发 ACP 方法。
type Control struct {
	live LiveControlSource

	mu     sync.Mutex
	agents map[string]*controlAgent
	conns  map[*ACPConnection]struct{}
	app    *ACPApp
}

// NewControl 创建控制端并注册 ACP 方法；live 为空时只有外部智能体会话。
func NewControl(live LiveControlSource) *Control {
	c := &Control{live: live, agents: map[string]*controlAgent{}, conns: map[*ACPConnection]struct{}{}}
	app := NewACPApp("tnt-acp-control")
	app.OnRequest("initialize", c.handleInitialize)
	app.OnRequest("session/list", c.handleSessionList)
	app.OnRequest("session/new", c.handleSessionNew)
	app.OnRequest("session/prompt", c.handleSessionPrompt)
	app.OnRequest("session/close", c.handleSessionClose)
	app.OnNotification("session/cancel", c.handleSessionCancel)
	c.app = app
	return c
}

// Sessions 返回当前会话表：TUI 当前会话（若有）在前，其后是外部智能体会话。
func (c *Control) Sessions() []ControlSession {
	list := make([]ControlSession, 0, len(c.agents)+1)
	if c.live.Session != nil {
		if live := c.live.Session(); live.SessionID != "" {
			if live.Kind == "" {
				live.Kind = "live"
			}
			if live.Status == "" {
				live.Status = "idle"
			}
			list = append(list, live)
		}
	}
	c.mu.Lock()
	for _, entry := range c.agents {
		list = append(list, entry.ControlSession)
	}
	c.mu.Unlock()
	return list
}

// Serve 在一条流上建立 ACP 连接，并把服务端通知广播给它。
func (c *Control) Serve(stream *ACPStream) *ACPConnection {
	conn := c.app.Connect(stream)
	c.mu.Lock()
	c.conns[conn] = struct{}{}
	c.mu.Unlock()
	go func() {
		<-conn.Closed()
		c.mu.Lock()
		delete(c.conns, conn)
		c.mu.Unlock()
	}()
	return conn
}

// Close 关闭全部外部智能体进程。
func (c *Control) Close() {
	c.mu.Lock()
	agents := make([]*controlAgent, 0, len(c.agents))
	for _, entry := range c.agents {
		agents = append(agents, entry)
	}
	c.agents = map[string]*controlAgent{}
	c.mu.Unlock()
	for _, entry := range agents {
		entry.client.Close()
	}
}

func (c *Control) broadcast(method string, params any) {
	c.mu.Lock()
	conns := make([]*ACPConnection, 0, len(c.conns))
	for conn := range c.conns {
		conns = append(conns, conn)
	}
	c.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Notify(context.Background(), method, params)
	}
}

func (c *Control) emitUpdate(sessionID string, update map[string]any) {
	if update == nil {
		return
	}
	c.broadcast("session/update", map[string]any{"sessionId": sessionID, "update": update})
}

func (c *Control) handleInitialize(_ context.Context, _ json.RawMessage) (any, error) {
	return map[string]any{
		"protocolVersion":   acpProtocolVersion,
		"agentCapabilities": map[string]any{},
		"agentInfo": map[string]any{
			"name":    "tnt",
			"title":   "TNT ACP Control",
			"version": version.Version,
		},
	}, nil
}

func (c *Control) handleSessionList(_ context.Context, _ json.RawMessage) (any, error) {
	return map[string]any{"sessions": c.Sessions()}, nil
}

type controlNewSessionParams struct {
	CWD   string `json:"cwd"`
	Agent *struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	} `json:"agent"`
}

func (c *Control) handleSessionNew(ctx context.Context, raw json.RawMessage) (any, error) {
	var params controlNewSessionParams
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, acpInvalidParams("invalid session/new params")
		}
	}
	if params.Agent == nil || strings.TrimSpace(params.Agent.Command) == "" {
		return nil, acpInvalidParams("session/new requires agent.command")
	}
	cwd := params.CWD
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	command := strings.TrimSpace(params.Agent.Command + " " + strings.Join(params.Agent.Args, " "))
	entry, err := c.startAgent(ctx, cwd, command)
	if err != nil {
		return nil, err
	}
	return map[string]any{"sessionId": entry.SessionID, "configOptions": []any{}}, nil
}

// startAgent 启动外部 ACP 智能体进程并登记一条 agent 会话。
func (c *Control) startAgent(ctx context.Context, cwd, command string) (*controlAgent, error) {
	sessionID := "acp-" + uuid.NewString()
	entry := &controlAgent{ControlSession: ControlSession{
		SessionID: sessionID,
		Title:     command,
		CWD:       cwd,
		Kind:      "agent",
		Status:    "idle",
		Agent:     command,
	}}
	client, err := serveracp.Start(serveracp.Options{
		Command:     command,
		Dir:         cwd,
		AutoApprove: true,
		OnUpdate: func(u serveracp.Update) {
			c.emitUpdate(sessionID, agentUpdateToWire(u))
		},
	})
	if err != nil {
		return nil, err
	}
	if _, err := client.Initialize(ctx); err != nil {
		client.Close()
		return nil, err
	}
	agentSessionID, _, err := client.NewSession(ctx, cwd)
	if err != nil {
		client.Close()
		return nil, err
	}
	entry.client = client
	entry.agentSessionID = agentSessionID
	c.mu.Lock()
	c.agents[sessionID] = entry
	c.mu.Unlock()
	return entry, nil
}

type controlPromptBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type controlPromptParams struct {
	SessionID string               `json:"sessionId"`
	Prompt    []controlPromptBlock `json:"prompt"`
}

func promptText(blocks []controlPromptBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "")
}

func (c *Control) lookupAgent(sessionID string) *controlAgent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.agents[sessionID]
}

func (c *Control) handleSessionPrompt(ctx context.Context, raw json.RawMessage) (any, error) {
	var params controlPromptParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, acpInvalidParams("invalid session/prompt params")
	}
	text := promptText(params.Prompt)
	if entry := c.lookupAgent(params.SessionID); entry != nil {
		return c.promptAgent(ctx, entry, text)
	}
	if c.live.Session != nil && c.live.Session().SessionID == params.SessionID {
		return c.promptLive(ctx, params.SessionID, text)
	}
	return nil, &ACPError{Code: ACPCErrorInvalidParams, Message: "unknown session: " + params.SessionID}
}

func (c *Control) promptAgent(ctx context.Context, entry *controlAgent, text string) (any, error) {
	c.mu.Lock()
	entry.Status = "running"
	c.mu.Unlock()
	reason, err := entry.client.Prompt(ctx, entry.agentSessionID, text)
	c.mu.Lock()
	entry.Status = "idle"
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if reason == "" {
		reason = "end_turn"
	}
	return map[string]any{"stopReason": reason}, nil
}

// promptLive 把提示词送进 TUI 当前会话，并把该回合的引擎事件投影成 ACP 更新。
func (c *Control) promptLive(ctx context.Context, sessionID, text string) (any, error) {
	if !protocol.LiveHubSingleton.IsBound() {
		return nil, &ACPError{Code: ACPCErrorInvalidParams, Message: "live session is not available"}
	}
	done := make(chan struct{})
	stop := protocol.SubscribeAgentEvents(func(event protocol.AgentEvent) {
		c.emitUpdate(sessionID, EventToUpdate(event, UpdateOptions{}))
		switch event.Type {
		case "turn.completed", "turn.failed", "turn.interrupted":
			select {
			case <-done:
			default:
				close(done)
			}
		}
	}, sessionID)
	defer stop()

	outcome, err := protocol.LiveHubSingleton.AcceptRemoteText(text)
	if err != nil {
		return nil, err
	}
	if outcome.Kind == "unbound" {
		return nil, &ACPError{Code: ACPCErrorInvalidParams, Message: "live session is not available"}
	}
	if outcome.Kind == "command" {
		return map[string]any{"stopReason": "end_turn"}, nil
	}
	select {
	case <-done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return map[string]any{"stopReason": "end_turn"}, nil
}

func (c *Control) handleSessionCancel(_ context.Context, raw json.RawMessage) {
	var params struct {
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(raw, &params) != nil {
		return
	}
	if entry := c.lookupAgent(params.SessionID); entry != nil {
		_ = entry.client.Cancel(entry.agentSessionID)
		return
	}
	if c.live.Cancel != nil && (c.live.Session == nil || c.live.Session().SessionID == params.SessionID) {
		c.live.Cancel()
	}
}

func (c *Control) handleSessionClose(_ context.Context, raw json.RawMessage) (any, error) {
	var params struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, acpInvalidParams("invalid session/close params")
	}
	c.mu.Lock()
	entry := c.agents[params.SessionID]
	delete(c.agents, params.SessionID)
	c.mu.Unlock()
	if entry == nil {
		return nil, &ACPError{Code: ACPCErrorInvalidParams, Message: "unknown session: " + params.SessionID}
	}
	entry.client.Close()
	return map[string]any{}, nil
}

// agentUpdateToWire 把外部智能体的归一化更新转回 ACP session/update 的线上形状。
func agentUpdateToWire(u serveracp.Update) map[string]any {
	switch u.Kind {
	case "delta":
		return map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": u.Text}}
	case "reasoning":
		return map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": u.Text}}
	case "toolCallStart":
		return map[string]any{"sessionUpdate": "tool_call", "toolCallId": u.ToolCallID, "title": u.Title, "name": u.ToolName, "kind": u.ToolName, "status": "in_progress", "rawInput": u.Content}
	case "toolCallComplete":
		return map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": u.ToolCallID, "name": u.ToolName, "status": u.Status, "content": u.Content}
	case "plan":
		return map[string]any{"sessionUpdate": "plan", "entries": u.Content}
	case "mode":
		return map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": u.ModeID}
	case "commands":
		return map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": u.Commands}
	case "configOptions":
		return map[string]any{"sessionUpdate": "config_option_update", "configOptions": u.ConfigOptions}
	default:
		return nil
	}
}

// ControlSocketPath 是内置控制端在 TUI 进程里监听的本机 socket 路径。
func ControlSocketPath() string {
	return filepath.Join(util.GlobalDir(""), "acp-control.sock")
}

// ControlHost 是运行中的 TUI 控制端：监听本机 socket，并把会话表注册进 remote 会话表。
type ControlHost struct {
	Control  *Control
	listener net.Listener
	path     string
	stopOnce sync.Once
}

// StartControlHost 启动 TUI 内置控制端；live 提供当前 TUI 会话信息与中断入口。
func StartControlHost(live LiveControlSource) (*ControlHost, error) {
	path := ControlSocketPath()
	if dir := filepath.Dir(path); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	_ = os.Remove(path)
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	control := NewControl(live)
	relay.SetACPSessionsProvider(func() any { return control.Sessions() })
	host := &ControlHost{Control: control, listener: listener, path: path}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			control.Serve(&ACPStream{Reader: conn, Writer: conn})
		}
	}()
	return host, nil
}

// Close 停止监听并清空 remote 会话表注册，幂等安全。
func (h *ControlHost) Close() {
	h.stopOnce.Do(func() {
		_ = h.listener.Close()
		_ = os.Remove(h.path)
		relay.SetACPSessionsProvider(nil)
		h.Control.Close()
	})
}

// RunControlCommand 执行 `tnt acp`：独立运行 ACP 控制端，不启动 TUI。
// 有运行中的 TUI 控制端时把 stdio 桥接到它；带 --agent 时在本进程托管外部 ACP 智能体。
func RunControlCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	agentCommand := ""
	socketPath := ControlSocketPath()
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--agent" || arg == "--socket":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: option '%s' argument missing\n", arg)
				return 1
			}
			if arg == "--agent" {
				agentCommand = args[i+1]
			} else {
				socketPath = args[i+1]
			}
			i++
		case strings.HasPrefix(arg, "--agent="):
			agentCommand = strings.TrimPrefix(arg, "--agent=")
		case strings.HasPrefix(arg, "--socket="):
			socketPath = strings.TrimPrefix(arg, "--socket=")
		case arg == "-h" || arg == "--help":
			fmt.Fprint(stdout, controlUsage)
			return 0
		default:
			fmt.Fprintf(stderr, "error: unknown option '%s'\n", arg)
			return 1
		}
	}

	if agentCommand == "" {
		if conn, err := net.Dial("unix", socketPath); err == nil {
			go func() {
				_, _ = io.Copy(conn, stdin)
				_ = conn.Close()
			}()
			_, _ = io.Copy(stdout, conn)
			return 0
		}
	}

	control := NewControl(LiveControlSource{})
	defer control.Close()
	if agentCommand != "" {
		cwd, _ := os.Getwd()
		if _, err := control.startAgent(context.Background(), cwd, agentCommand); err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
	}
	conn := control.Serve(&ACPStream{Reader: stdin, Writer: stdout})
	<-conn.Closed()
	return 0
}

const controlUsage = `Usage: tnt acp [--agent <command>] [--socket <path>]

Runs the ACP control endpoint without starting the TUI.
  --agent <command>  host an external ACP agent kernel in this process
  --socket <path>    connect to a running TNT ACP control socket (default)
`
