// MCP 服务：读取 config.yaml / mcp.json / 插件声明的 MCP 服务器，建立连接、
// 汇总工具与提示词、按名称调用工具并支持一次瞬时重试与空闲回收。
//
// 来源：core/services/MCPService.ts
package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/mcp"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// EmptyMCPState 是空 MCP 状态。
func EmptyMCPState() MCPServiceState {
	return MCPServiceState{McpService: nil, Connections: []MCPConnectionInfo{}, Tools: []MCPTool{}, Prompts: []MCPPrompt{}}
}

// mcpClient 是最小 JSON-RPC MCP 客户端。
type mcpClient struct {
	mu           sync.Mutex
	nextID       atomic.Int64
	pending      map[int64]chan rpcResponse
	transport    MCPTransport
	capabilities map[string]any
	closed       bool
}

type rpcResponse struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func newLocalMCPClient() *mcpClient {
	return &mcpClient{pending: map[int64]chan rpcResponse{}}
}

func (c *mcpClient) handleMessage(raw []byte) {
	var response rpcResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return
	}
	c.mu.Lock()
	ch, ok := c.pending[response.ID]
	if ok {
		delete(c.pending, response.ID)
	}
	c.mu.Unlock()
	if ok {
		select {
		case ch <- response:
		default:
		}
	}
}

func (c *mcpClient) Connect(ctx context.Context, transport MCPTransport) error {
	c.transport = transport
	if err := transport.Start(ctx, c.handleMessage, func(err error) {}); err != nil {
		return err
	}
	result, err := c.request(ctx, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "tnt-cli-client", "version": "1.0.0"},
	})
	if err != nil {
		return err
	}
	var initResult struct {
		Capabilities map[string]any `json:"capabilities"`
	}
	if len(result) > 0 {
		_ = json.Unmarshal(result, &initResult)
	}
	c.capabilities = initResult.Capabilities
	if c.capabilities == nil {
		c.capabilities = map[string]any{}
	}
	if err := c.notify(ctx, "notifications/initialized", nil); err != nil {
		// 通知失败不终止连接；部分服务器不要求。
	}
	return nil
}

func (c *mcpClient) GetServerCapabilities() map[string]any {
	return c.capabilities
}

func (c *mcpClient) notify(ctx context.Context, method string, params any) error {
	if c.transport == nil {
		return errors.New("MCP transport not connected")
	}
	payload := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		payload["params"] = params
	}
	encoded, _ := json.Marshal(payload)
	return c.transport.Send(ctx, encoded)
}

func (c *mcpClient) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if c.transport == nil {
		return nil, errors.New("MCP transport not connected")
	}
	id := c.nextID.Add(1)
	payload := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	encoded, _ := json.Marshal(payload)
	ch := make(chan rpcResponse, 1)
	c.mu.Lock()
	c.pending[id] = ch
	c.mu.Unlock()
	if err := c.transport.Send(ctx, encoded); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	case response := <-ch:
		if response.Error != nil {
			return nil, fmt.Errorf("%s", response.Error.Message)
		}
		return response.Result, nil
	}
}

func (c *mcpClient) ListTools(ctx context.Context) ([]MCPTool, error) {
	result, err := c.request(ctx, "tools/list", nil)
	if err != nil {
		return nil, err
	}
	var decoded struct {
		Tools []MCPTool `json:"tools"`
	}
	if err := json.Unmarshal(result, &decoded); err != nil {
		return nil, err
	}
	if decoded.Tools == nil {
		decoded.Tools = []MCPTool{}
	}
	return decoded.Tools, nil
}

func (c *mcpClient) ListPrompts(ctx context.Context) ([]MCPPrompt, error) {
	result, err := c.request(ctx, "prompts/list", nil)
	if err != nil {
		return nil, err
	}
	var decoded struct {
		Prompts []MCPPrompt `json:"prompts"`
	}
	if err := json.Unmarshal(result, &decoded); err != nil {
		return nil, err
	}
	if decoded.Prompts == nil {
		decoded.Prompts = []MCPPrompt{}
	}
	return decoded.Prompts, nil
}

func (c *mcpClient) CallTool(ctx context.Context, name string, args map[string]any) (any, error) {
	result, err := c.request(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return nil, err
	}
	var decoded any
	if err := json.Unmarshal(result, &decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

func (c *mcpClient) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	if c.transport != nil {
		return c.transport.Close()
	}
	return nil
}

// serverConnection 是 MCP 连接记录（公开信息 + 回收所需字段 + 客户端）。
type serverConnection struct {
	MCPConnectionInfo
	reclaimable ReclaimableConnection
	client      *mcpClient
}

// MCPService 管理 MCP 连接与工具。
type MCPService struct {
	BaseService[MCPServiceState]
	mu                sync.Mutex
	connections       map[string]*serverConnection
	assistant         map[string]any
	configuredServers []MCPServerConfig
	isShuttingDown    bool
	isHeadless        *bool
	apiKeyCache       map[string]string
	reclaimer         *IdleReclaimer
	connectionIndex   map[*ReclaimableConnection]*serverConnection
	serverGatesMu     sync.Mutex
	serverGates       map[string]chan struct{}
}

// NewMCPService 创建 MCP 服务。
func NewMCPService() *MCPService {
	service := &MCPService{
		connections:     map[string]*serverConnection{},
		apiKeyCache:     map[string]string{},
		connectionIndex: map[*ReclaimableConnection]*serverConnection{},
	}
	service.InitBase("MCPService", EmptyMCPState())
	service.reclaimer = NewIdleReclaimer(service.reclaimableConnections, func(connection *ReclaimableConnection) error {
		target := service.connectionByReclaimable(connection)
		if target == nil {
			return nil
		}
		util.GetLogger().Debug("Reclaiming idle MCP server", map[string]any{"name": target.Config.Name, "idleMs": IdleTimeoutMs()})
		return service.shutdownConnection(target, true)
	})
	utils.RegisterShutdownCallback("mcp-service", func() {
		_ = service.Cleanup()
	})
	return service
}

func (s *MCPService) reclaimableConnections() []*ReclaimableConnection {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]*ReclaimableConnection, 0, len(s.connections))
	for _, connection := range s.connections {
		result = append(result, &connection.reclaimable)
	}
	return result
}

func (s *MCPService) connectionByReclaimable(connection *ReclaimableConnection) *serverConnection {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connectionIndex[connection]
}

// GetDependencies 声明依赖 config / auth。
func (s *MCPService) GetDependencies() []string {
	return []string{ServiceNameConfig, ServiceNameAuth}
}

func extractAssistantMCPServers(assistant map[string]any) []MCPServerConfig {
	raw, ok := assistant["mcpServers"]
	if !ok || raw == nil {
		return nil
	}
	servers := []MCPServerConfig{}
	switch list := raw.(type) {
	case []any:
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				servers = append(servers, mcpServerConfigFromMap(m))
			}
		}
	case []map[string]any:
		for _, item := range list {
			servers = append(servers, mcpServerConfigFromMap(item))
		}
	}
	return servers
}

// DoInitialize 读取所有来源的服务器并建立连接。
func (s *MCPService) DoInitialize(assistant map[string]any, hasAgentFile bool, isHeadless *bool) (MCPServiceState, error) {
	s.mu.Lock()
	s.isHeadless = isHeadless
	s.mu.Unlock()
	_ = s.ShutdownConnections()
	s.mu.Lock()
	s.assistant = assistant
	s.connections = map[string]*serverConnection{}
	s.connectionIndex = map[*ReclaimableConnection]*serverConnection{}
	s.mu.Unlock()

	pluginServers := GetPluginMcpServers()
	legacyServers := extractAssistantMCPServers(assistant)
	if len(legacyServers) > 0 {
		WarnLegacyMcpConfigOnce()
	}
	byName := map[string]MCPServerConfig{}
	combine := append([]MCPServerConfig{}, legacyServers...)
	for _, raw := range mcp.LoadMcpJSONServers("") {
		combine = append(combine, mcpServerConfigFromMap(raw))
	}
	for index, server := range combine {
		name := server.Name
		if name == "" {
			name = fmt.Sprintf("server-%d", index)
		}
		server.Name = name
		byName[name] = server
	}
	for _, server := range pluginServers {
		byName[server.Name] = server
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	allServers := make([]MCPServerConfig, 0, len(names))
	for _, name := range names {
		allServers = append(allServers, byName[name])
	}
	s.mu.Lock()
	s.configuredServers = allServers
	s.mu.Unlock()

	var wg sync.WaitGroup
	for _, server := range allServers {
		wg.Add(1)
		go func(config MCPServerConfig) {
			defer wg.Done()
			_ = s.connectServer(config, nil)
		}(server)
	}
	headless := isHeadless != nil && *isHeadless
	if headless || hasAgentFile {
		wg.Wait()
		if headless {
			failed := []string{}
			s.mu.Lock()
			for _, connection := range s.connections {
				if connection.Status == MCPServerStatusError {
					failed = append(failed, connection.Config.Name+": "+connection.Error)
				}
			}
			s.mu.Unlock()
			if len(failed) > 0 {
				return MCPServiceState{}, &MCPServiceError{Message: i18n.T("mcp.serversFailedToLoad", map[string]any{"errors": strings.Join(failed, "\n")})}
			}
		}
	} else {
		s.updateState()
	}
	return s.CurrentState(), nil
}

// MCPServiceError 是 MCP 服务错误。
type MCPServiceError struct{ Message string }

func (e *MCPServiceError) Error() string { return e.Message }

// Initialize 包装初始化。
func (s *MCPService) Initialize(assistant map[string]any, hasAgentFile bool, isHeadless *bool) (MCPServiceState, error) {
	return s.RunInitialize(func() (MCPServiceState, error) {
		return s.DoInitialize(assistant, hasAgentFile, isHeadless)
	})
}

// AddServer 在初始化后添加单个服务器。
func (s *MCPService) AddServer(serverConfig MCPServerConfig) {
	if serverConfig.Name == "" {
		return
	}
	s.mu.Lock()
	if _, exists := s.connections[serverConfig.Name]; exists {
		s.mu.Unlock()
		return
	}
	filtered := make([]MCPServerConfig, 0, len(s.configuredServers)+1)
	for _, server := range s.configuredServers {
		if server.Name != serverConfig.Name {
			filtered = append(filtered, server)
		}
	}
	filtered = append(filtered, serverConfig)
	s.configuredServers = filtered
	s.mu.Unlock()
	_ = s.connectServer(serverConfig, nil)
	s.updateState()
}

func (s *MCPService) updateState() {
	s.mu.Lock()
	connections := make([]MCPConnectionInfo, 0, len(s.connections))
	for _, connection := range s.connections {
		info := connection.MCPConnectionInfo
		info.Tools = append([]MCPTool{}, connection.Tools...)
		info.Prompts = append([]MCPPrompt{}, connection.Prompts...)
		info.Warnings = append([]string{}, connection.Warnings...)
		connections = append(connections, info)
	}
	s.mu.Unlock()
	sort.SliceStable(connections, func(i, j int) bool { return connections[i].Config.Name < connections[j].Config.Name })
	listed := []MCPConnectionInfo{}
	for _, connection := range connections {
		if connection.Status == MCPServerStatusConnected || len(connection.Tools) > 0 {
			listed = append(listed, connection)
		}
	}
	tools := []MCPTool{}
	prompts := []MCPPrompt{}
	for _, connection := range listed {
		tools = append(tools, connection.Tools...)
		prompts = append(prompts, connection.Prompts...)
	}
	newState := MCPServiceState{McpService: s, Connections: connections, Tools: tools, Prompts: prompts}
	s.SetCurrentState(newState)
	ServiceContainerInstance.Set(ServiceNameMCP, newState)
}

// GetState 返回状态副本。
func (s *MCPService) GetState() MCPServiceState {
	state := s.CurrentState()
	state.Connections = append([]MCPConnectionInfo{}, state.Connections...)
	state.Tools = append([]MCPTool{}, state.Tools...)
	state.Prompts = append([]MCPPrompt{}, state.Prompts...)
	return state
}

// MCPOverallStatus 是整体状态摘要。
type MCPOverallStatus struct {
	Status      MCPServerStatus
	HasWarnings bool
}

// GetOverallStatus 汇总连接状态供 UI 指示器使用。
func (s *MCPService) GetOverallStatus() MCPOverallStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	hasWarnings := false
	hasConnecting, hasError, hasConnected := false, false, false
	for _, connection := range s.connections {
		if len(connection.Warnings) > 0 {
			hasWarnings = true
		}
		switch connection.Status {
		case MCPServerStatusConnecting:
			hasConnecting = true
		case MCPServerStatusError:
			hasError = true
		case MCPServerStatusConnected:
			hasConnected = true
		}
	}
	status := MCPServerStatusIdle
	if hasConnecting {
		status = MCPServerStatusConnecting
	} else if hasError {
		status = MCPServerStatusError
	} else if hasConnected {
		status = MCPServerStatusConnected
	}
	return MCPOverallStatus{Status: status, HasWarnings: hasWarnings}
}

func (s *MCPService) runWithTokenRefresh(serverName string, operation func() (any, error)) (any, error) {
	return operation()
}

// serverGate 返回串行服务器的互斥闸；并行服务器返回 nil，不引入额外开销。
func (s *MCPService) serverGate(name, concurrency string) chan struct{} {
	if !mcp.ServerIsSerial(name, concurrency) {
		return nil
	}
	s.serverGatesMu.Lock()
	defer s.serverGatesMu.Unlock()
	if s.serverGates == nil {
		s.serverGates = map[string]chan struct{}{}
	}
	gate, ok := s.serverGates[name]
	if !ok {
		gate = make(chan struct{}, 1)
		s.serverGates[name] = gate
	}
	return gate
}

// RunTool 按名称调用工具；serverName 指明所属服务器。
func (s *MCPService) RunTool(name string, args map[string]any, serverName string, ctx context.Context) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.mu.Lock()
	connections := make([]*serverConnection, 0, len(s.connections))
	for _, connection := range s.connections {
		connections = append(connections, connection)
	}
	s.mu.Unlock()
	sort.SliceStable(connections, func(i, j int) bool { return connections[i].Config.Name < connections[j].Config.Name })
	for _, connection := range connections {
		owner := connection.Config.Name
		if owner == "" {
			continue
		}
		if serverName != "" && owner != serverName {
			continue
		}
		found := false
		for _, tool := range connection.Tools {
			if toolName, _ := tool["name"].(string); toolName == name {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		if connection.Status == MCPServerStatusConnecting {
			continue
		}
		if connection.Status != MCPServerStatusConnected || connection.client == nil {
			_ = s.connectServer(connection.Config, ctx)
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		s.mu.Lock()
		live := s.connections[owner]
		if live != nil {
			live.reclaimable.InFlight++
			live.reclaimable.LastUsedAt = nowUnixMilli()
		}
		s.mu.Unlock()
		gate := s.serverGate(owner, connection.Config.Concurrency)
		result, err := s.runWithTokenRefresh(owner, func() (any, error) {
			if gate != nil {
				select {
				case gate <- struct{}{}:
					defer func() { <-gate }()
				case <-ctx.Done():
					return nil, fmt.Errorf("waiting for exclusive access to MCP server %q: %w", owner, ctx.Err())
				}
			}
			s.mu.Lock()
			current := s.connections[owner]
			s.mu.Unlock()
			if current == nil || current.client == nil {
				return nil, fmt.Errorf("Client for %s not available", owner)
			}
			return s.callToolWithRetry(current.client, name, args, ctx)
		})
		s.mu.Lock()
		if done := s.connections[owner]; done != nil && done.reclaimable.InFlight > 0 {
			done.reclaimable.InFlight--
		}
		s.mu.Unlock()
		return result, err
	}
	if serverName != "" {
		return nil, &MCPServiceError{Message: i18n.T("mcp.toolNotFoundOnServer", map[string]any{"name": name, "server": serverName})}
	}
	return nil, &MCPServiceError{Message: i18n.T("mcp.toolNotFound", map[string]any{"name": name})}
}

func nowUnixMilli() int64 { return nowTimeUnixMilli() }

func (s *MCPService) callToolWithRetry(client *mcpClient, name string, args map[string]any, ctx context.Context) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := McpCallTimeoutMs()
	callCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
	defer cancel()
	result, err := client.CallTool(callCtx, name, args)
	if err == nil {
		return result, nil
	}
	if ctx.Err() != nil || !IsTransient(err) {
		return nil, err
	}
	util.GetLogger().Warn("Transient MCP tool failure, retrying once", map[string]any{"name": name, "error": err.Error()})
	if delayErr := AbortableDelay(ctx, McpRetryDelayMs()); delayErr != nil {
		return nil, delayErr
	}
	retryCtx, retryCancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
	defer retryCancel()
	return client.CallTool(retryCtx, name, args)
}

// RestartAllServers 重启所有服务器。
func (s *MCPService) RestartAllServers() error {
	s.mu.Lock()
	assistant := s.assistant
	s.mu.Unlock()
	if assistant == nil {
		return nil
	}
	_ = s.ShutdownConnections()
	_, err := s.Initialize(assistant, false, s.isHeadless)
	return err
}

// RestartServer 重启指定服务器。
func (s *MCPService) RestartServer(serverName string) error {
	if s.assistant == nil {
		return nil
	}
	var serverConfig *MCPServerConfig
	s.mu.Lock()
	for index := range s.configuredServers {
		if s.configuredServers[index].Name == serverName {
			copied := s.configuredServers[index]
			serverConfig = &copied
			break
		}
	}
	existing := s.connections[serverName]
	s.mu.Unlock()
	if serverConfig == nil {
		return &MCPServiceError{Message: i18n.T("mcp.serverNotConfigured", map[string]any{"server": serverName})}
	}
	if existing != nil {
		if existing.Status == MCPServerStatusConnected {
			_ = s.shutdownConnection(existing, false)
		}
		s.mu.Lock()
		delete(s.connections, serverName)
		s.mu.Unlock()
	}
	return s.connectServer(*serverConfig, nil)
}

func (s *MCPService) connectServer(serverConfig MCPServerConfig, ctx context.Context) error {
	s.mu.Lock()
	previous := s.connections[serverConfig.Name]
	connection := &serverConnection{
		MCPConnectionInfo: MCPConnectionInfo{
			Config:   serverConfig,
			Status:   MCPServerStatusConnecting,
			Warnings: []string{},
		},
	}
	if previous != nil {
		connection.Prompts = previous.Prompts
		connection.Tools = previous.Tools
	}
	connection.reclaimable = ReclaimableConnection{Status: MCPServerStatusConnecting, LastUsedAt: nowUnixMilli()}
	s.connections[serverConfig.Name] = connection
	s.connectionIndex[&connection.reclaimable] = connection
	headless := s.isHeadless != nil && *s.isHeadless
	s.mu.Unlock()
	s.updateState()

	finishError := func(err error) {
		errorMessage := util.GetLogger() != nil && err != nil
		_ = errorMessage
		message := err.Error()
		s.mu.Lock()
		connection.MCPConnectionInfo.Status = MCPServerStatusError
		if len(connection.Warnings) > 0 {
			connection.MCPConnectionInfo.Error = message + "\n\nServer stderr:\n" + strings.Join(connection.Warnings, "\n")
			connection.Warnings = []string{}
		} else {
			connection.MCPConnectionInfo.Error = message
		}
		connection.reclaimable.Status = MCPServerStatusError
		s.mu.Unlock()
		util.GetLogger().Error("Failed to connect to MCP server", map[string]any{"name": serverConfig.Name, "error": message})
	}

	secretsWarning := UnresolvedSecretsWarning(serverConfig)
	if secretsWarning != "" {
		if headless {
			finishError(&MCPServiceError{Message: secretsWarning})
			s.updateState()
			return &MCPServiceError{Message: secretsWarning}
		}
		s.mu.Lock()
		connection.Warnings = append(connection.Warnings, secretsWarning)
		s.mu.Unlock()
	}
	client, err := s.getConnectedClient(serverConfig, connection, ctx)
	if err != nil {
		finishError(err)
		s.updateState()
		return err
	}
	s.mu.Lock()
	connection.client = client
	connection.MCPConnectionInfo.Status = MCPServerStatusConnected
	connection.reclaimable.Status = MCPServerStatusConnected
	connection.reclaimable.LastUsedAt = nowUnixMilli()
	connection.reclaimable.Client = client
	s.mu.Unlock()
	s.reclaimer.Start()
	s.updateState()

	capabilities := client.GetServerCapabilities()
	if _, ok := capabilities["prompts"]; ok {
		requestCtx := contextOrBackground(ctx)
		prompts, listErr := client.ListPrompts(requestCtx)
		if listErr != nil {
			s.mu.Lock()
			connection.Warnings = append(connection.Warnings, "Failed to load prompts: "+listErr.Error())
			s.mu.Unlock()
			util.GetLogger().Warn("Failed to load MCP prompts", map[string]any{"name": serverConfig.Name, "error": listErr.Error()})
		} else {
			s.mu.Lock()
			connection.Prompts = prompts
			s.mu.Unlock()
		}
	}
	if _, ok := capabilities["tools"]; ok {
		requestCtx := contextOrBackground(ctx)
		tools, listErr := client.ListTools(requestCtx)
		if listErr != nil {
			s.mu.Lock()
			connection.Warnings = append(connection.Warnings, "Failed to load tools: "+listErr.Error())
			s.mu.Unlock()
			util.GetLogger().Warn("Failed to load MCP tools", map[string]any{"name": serverConfig.Name, "error": listErr.Error()})
		} else {
			s.mu.Lock()
			connection.Tools = tools
			s.mu.Unlock()
		}
	}
	s.updateState()
	return nil
}

func contextOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// StopServer 停止指定服务器。
func (s *MCPService) StopServer(serverName string) error {
	s.mu.Lock()
	connection := s.connections[serverName]
	s.mu.Unlock()
	if connection != nil {
		return s.shutdownConnection(connection, false)
	}
	return nil
}

// ShutdownConnections 关闭所有连接并停止回收器。
func (s *MCPService) ShutdownConnections() error {
	s.mu.Lock()
	connections := make([]*serverConnection, 0, len(s.connections))
	for _, connection := range s.connections {
		connections = append(connections, connection)
	}
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, connection := range connections {
		wg.Add(1)
		go func(target *serverConnection) {
			defer wg.Done()
			_ = s.shutdownConnection(target, false)
		}(connection)
	}
	s.reclaimer.Stop()
	wg.Wait()
	s.updateState()
	return nil
}

func (s *MCPService) shutdownConnection(connection *serverConnection, keepTools bool) error {
	s.mu.Lock()
	client := connection.client
	s.mu.Unlock()
	if client != nil {
		if err := client.Close(); err != nil {
			util.GetLogger().Warn("Error shutting down MCP connection", map[string]any{"name": connection.Config.Name, "error": err.Error()})
			return err
		}
	}
	s.mu.Lock()
	connection.Status = MCPServerStatusIdle
	connection.reclaimable.Status = MCPServerStatusIdle
	connection.Warnings = []string{}
	connection.client = nil
	connection.reclaimable.Client = nil
	if !keepTools {
		connection.Tools = []MCPTool{}
		connection.Prompts = []MCPPrompt{}
	}
	connection.Error = ""
	s.mu.Unlock()
	s.updateState()
	return nil
}

// Cleanup 停止回收器并关闭连接。
func (s *MCPService) Cleanup() error {
	s.mu.Lock()
	if s.isShuttingDown {
		s.mu.Unlock()
		return nil
	}
	s.isShuttingDown = true
	s.mu.Unlock()
	s.RemoveAllListeners()
	s.reclaimer.Stop()
	return s.ShutdownConnections()
}

func (s *MCPService) getConnectedClient(serverConfig MCPServerConfig, connection *serverConnection, ctx context.Context) (*mcpClient, error) {
	client := newLocalMCPClient()
	requestCtx := contextOrBackground(ctx)
	if serverConfig.Command != "" {
		transport := ConstructStdioTransport(&serverConfig, &connection.MCPConnectionInfo)
		if err := client.Connect(requestCtx, transport); err != nil {
			return nil, err
		}
		return client, nil
	}
	headless := s.isHeadless != nil && *s.isHeadless
	connectErr := func() error {
		s.mu.Lock()
		apiKey := s.apiKeyCache[serverConfig.Name]
		if serverConfig.APIKey != "" && apiKey == "" {
			apiKey = serverConfig.APIKey
			s.apiKeyCache[serverConfig.Name] = apiKey
		}
		s.mu.Unlock()
		switch serverConfig.Type {
		case "sse":
			transport := ConstructSseTransport(&serverConfig, apiKey)
			return client.Connect(requestCtx, transport)
		case "streamable-http":
			transport := ConstructHttpTransport(&serverConfig, apiKey)
			return client.Connect(requestCtx, transport)
		default:
			httpTransport := ConstructHttpTransport(&serverConfig, apiKey)
			if err := client.Connect(requestCtx, httpTransport); err != nil {
				if IsAuthError(err) {
					return err
				}
				sseTransport := ConstructSseTransport(&serverConfig, apiKey)
				return client.Connect(requestCtx, sseTransport)
			}
			return nil
		}
	}()
	if connectErr != nil {
		if IsAuthError(connectErr) && !headless {
			remoteConfig := MCPServerConfig{
				Name:    serverConfig.Name,
				Command: "npx",
				Args:    BuildMcpRemoteArgs(serverConfig.URL),
			}
			transport := ConstructStdioTransport(&remoteConfig, &connection.MCPConnectionInfo)
			if err := client.Connect(requestCtx, transport); err != nil {
				return nil, err
			}
			return client, nil
		}
		return nil, connectErr
	}
	return client, nil
}
