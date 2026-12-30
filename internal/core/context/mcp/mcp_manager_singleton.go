// MCP 连接管理器单例：按 server id 保存连接、比较传输选项后重建、
// 并发刷新所有连接并暴露状态与 prompt 获取。
//
// 来源：core/context/mcp/MCPManagerSingleton.ts
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	yaml "github.com/linanwanttodo/TNT/internal/core/config/yaml"
)

// MCPManagerSingleton 是进程级 MCP 连接管理器。
type MCPManagerSingleton struct {
	OnConnectionsRefreshed func()
	Connections            map[string]*MCPConnection

	mu           sync.Mutex
	abortContext context.Context
	abortCancel  context.CancelFunc
}

var (
	mcpManagerOnce     sync.Once
	mcpManagerInstance *MCPManagerSingleton
)

// MCPManagerSingletonInstance 返回全局单例。
func MCPManagerSingletonInstance() *MCPManagerSingleton {
	mcpManagerOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		mcpManagerInstance = &MCPManagerSingleton{
			Connections:  map[string]*MCPConnection{},
			abortContext: ctx,
			abortCancel:  cancel,
		}
	})
	return mcpManagerInstance
}

// ResetMCPManagerSingleton 重置单例（测试隔离用）。
func ResetMCPManagerSingleton() {
	mcpManagerOnce = sync.Once{}
	mcpManagerInstance = nil
}

// SetEnabled 启用或停用某 server 的连接。
func (m *MCPManagerSingleton) SetEnabled(ctx context.Context, serverID string, enabled bool) {
	connection := m.GetConnection(serverID)
	if connection == nil {
		return
	}
	if enabled {
		connection.Status = "not-connected"
		_ = m.RefreshConnection(ctx, serverID)
	} else {
		_ = connection.Disconnect(true)
	}
}

// CreateConnection 创建或返回已存在的连接。
func (m *MCPManagerSingleton) CreateConnection(id string, options yaml.InternalMcpOptions) *MCPConnection {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.Connections[id]; ok {
		return existing
	}
	connection := NewMCPConnection(options, nil)
	m.Connections[id] = connection
	return connection
}

// GetConnection 返回某 server 的连接。
func (m *MCPManagerSingleton) GetConnection(id string) *MCPConnection {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Connections[id]
}

// Shutdown 中止并清除全部连接。
func (m *MCPManagerSingleton) Shutdown() {
	m.mu.Lock()
	connections := make(map[string]*MCPConnection, len(m.Connections))
	for id, connection := range m.Connections {
		connections[id] = connection
	}
	m.Connections = map[string]*MCPConnection{}
	m.mu.Unlock()
	for _, connection := range connections {
		connection.Abort()
		if connection.Client != nil {
			_ = connection.Client.Close()
		}
	}
}

// SetConnections 按最新配置同步连接：传输选项变化的旧连接移除重建，选项变动的连接就地更新。
func (m *MCPManagerSingleton) SetConnections(servers []yaml.InternalMcpOptions, forceRefresh bool, extras *MCPExtras) {
	refresh := false

	m.mu.Lock()
	// 移除不再在配置中或传输选项已变化的连接。
	for id, connection := range m.Connections {
		found := false
		for _, server := range servers {
			if server.ID == id && compareTransportOptions(connection.Options, server) {
				found = true
				break
			}
		}
		if !found {
			refresh = true
			connection.Abort()
			if connection.Client != nil {
				_ = connection.Client.Close()
			}
			delete(m.Connections, id)
		}
	}
	// 添加新连接，更新已有连接的选项。
	for _, server := range servers {
		if existing, ok := m.Connections[server.ID]; ok {
			existing.Options = server
		} else {
			refresh = true
			m.Connections[server.ID] = NewMCPConnection(server, extras)
		}
	}
	m.mu.Unlock()

	if refresh {
		go func() {
			_ = m.RefreshConnections(context.Background(), forceRefresh)
		}()
	}
}

func compareTransportOptions(a, b yaml.InternalMcpOptions) bool {
	if a.Type != b.Type {
		return false
	}
	if a.Command != "" && b.Command != "" {
		if a.Command != b.Command {
			return false
		}
		argsA, _ := json.Marshal(a.Args)
		argsB, _ := json.Marshal(b.Args)
		if string(argsA) != string(argsB) {
			return false
		}
		return compareEnv(a.Env, b.Env)
	}
	if a.URL != "" && b.URL != "" {
		return a.URL == b.URL
	}
	return false
}

func compareEnv(aEnv, bEnv map[string]string) bool {
	if len(aEnv) != len(bEnv) {
		return false
	}
	for key, value := range aEnv {
		if other, ok := bEnv[key]; !ok || other != value {
			return false
		}
	}
	return true
}

// RefreshConnection 强制刷新指定 server 的连接。
func (m *MCPManagerSingleton) RefreshConnection(ctx context.Context, serverID string) error {
	connection := m.GetConnection(serverID)
	if connection == nil {
		return fmt.Errorf("MCP Connection %s not found", serverID)
	}
	m.mu.Lock()
	abortCtx := m.abortContext
	m.mu.Unlock()
	_ = connection.ConnectClient(ctx, true, abortCtx)
	if m.OnConnectionsRefreshed != nil {
		m.OnConnectionsRefreshed()
	}
	return nil
}

// RefreshConnections 并发刷新所有连接；新一轮刷新会中止上一轮在途刷新。
func (m *MCPManagerSingleton) RefreshConnections(ctx context.Context, force bool) error {
	m.mu.Lock()
	if m.abortCancel != nil {
		m.abortCancel()
	}
	abortCtx, abortCancel := context.WithCancel(ctx)
	m.abortContext = abortCtx
	m.abortCancel = abortCancel
	connections := make([]*MCPConnection, 0, len(m.Connections))
	for _, connection := range m.Connections {
		connections = append(connections, connection)
	}
	m.mu.Unlock()

	var wg sync.WaitGroup
	for _, connection := range connections {
		wg.Add(1)
		go func(conn *MCPConnection) {
			defer wg.Done()
			_ = conn.ConnectClient(ctx, force, abortCtx)
		}(connection)
	}
	wg.Wait()
	if abortCtx.Err() == nil && m.OnConnectionsRefreshed != nil {
		m.OnConnectionsRefreshed()
	}
	return nil
}

// MCPStatusWithClient 是带客户端的连接状态（对应 TS 返回的 {...status, client}）。
type MCPStatusWithClient struct {
	core.MCPServerStatus
	Client MCPClientAPI
}

// GetStatuses 返回所有连接的状态。
func (m *MCPManagerSingleton) GetStatuses() []MCPStatusWithClient {
	m.mu.Lock()
	connections := make([]*MCPConnection, 0, len(m.Connections))
	for _, connection := range m.Connections {
		connections = append(connections, connection)
	}
	m.mu.Unlock()
	statuses := make([]MCPStatusWithClient, 0, len(connections))
	for _, connection := range connections {
		statuses = append(statuses, MCPStatusWithClient{
			MCPServerStatus: connection.GetStatus(),
			Client:          connection.Client,
		})
	}
	return statuses
}

// SetStatus 设置某连接的状态。
func (m *MCPManagerSingleton) SetStatus(serverID string, status core.MCPConnectionStatus) {
	connection := m.GetConnection(serverID)
	if connection == nil {
		return
	}
	connection.Status = status
}

// GetPrompt 获取某 server 的 prompt。
func (m *MCPManagerSingleton) GetPrompt(ctx context.Context, serverName, promptName string, args map[string]string) (any, error) {
	connection := m.GetConnection(serverName)
	if connection == nil {
		return nil, fmt.Errorf("Error getting prompt: MCP Connection %s not found", serverName)
	}
	if connection.Client == nil {
		return nil, errors.New("MCP client not connected")
	}
	if args == nil {
		args = map[string]string{}
	}
	return connection.Client.GetPrompt(ctx, promptName, args)
}
