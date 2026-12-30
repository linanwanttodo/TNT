// MCP 连接管理器测试（移植自 vitest）。
//
// 来源：core/context/mcp/MCPManagerSingleton.vitest.ts
package mcp

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	yaml "github.com/linanwanttodo/TNT/internal/core/config/yaml"
)

func TestMCPManagerSingletonGetInstance(t *testing.T) {
	ResetMCPManagerSingleton()
	first := MCPManagerSingletonInstance()
	second := MCPManagerSingletonInstance()
	if first != second {
		t.Fatalf("expected the same singleton instance")
	}
}

func TestMCPManagerCreateAndGetConnection(t *testing.T) {
	ResetMCPManagerSingleton()
	manager := MCPManagerSingletonInstance()
	options := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-command"}

	created := manager.CreateConnection("test-id", options)
	if created == nil {
		t.Fatalf("connection is nil")
	}
	again := manager.CreateConnection("test-id", options)
	if created != again {
		t.Fatalf("expected existing connection")
	}

	if manager.GetConnection("non-existent") != nil {
		t.Fatalf("non-existent connection should be nil")
	}
	if manager.GetConnection("test-id") != created {
		t.Fatalf("expected created connection")
	}
}

func TestMCPManagerSetConnectionsAddsAndRemoves(t *testing.T) {
	ResetMCPManagerSingleton()
	manager := MCPManagerSingletonInstance()
	options := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-command"}

	existing := manager.CreateConnection("test-id", options)
	existing.Client = &fakeMCPClient{}
	manager.SetConnections([]yaml.InternalMcpOptions{}, false, nil)
	if manager.GetConnection("test-id") != nil {
		t.Fatalf("connection should be removed")
	}
	if !existing.Client.(*fakeMCPClient).closed {
		t.Fatalf("client should be closed on removal")
	}

	manager.SetConnections([]yaml.InternalMcpOptions{options}, false, nil)
	connection := manager.GetConnection("test-id")
	if connection == nil {
		t.Fatalf("connection should be added")
	}
	// 新建连接会触发后台刷新；等它离开 connecting 状态再结束。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if connection.Status != "connecting" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestMCPManagerRefreshConnection(t *testing.T) {
	ResetMCPManagerSingleton()
	manager := MCPManagerSingletonInstance()
	options := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-command"}
	connection := manager.CreateConnection("test-id", options)
	fake := &fakeMCPClient{capabilities: &MCPServerCapabilities{Raw: map[string]any{}}}
	connection.Client = fake

	if err := manager.RefreshConnection(context.Background(), "test-id"); err != nil {
		t.Fatalf("RefreshConnection: %v", err)
	}
	if !fake.connectCalled {
		t.Fatalf("connectClient was not called")
	}

	err := manager.RefreshConnection(context.Background(), "non-existent")
	if err == nil || !strings.Contains(err.Error(), "MCP Connection non-existent not found") {
		t.Fatalf("err = %v, want MCP Connection not found", err)
	}
}

func TestMCPManagerRefreshConnections(t *testing.T) {
	ResetMCPManagerSingleton()
	manager := MCPManagerSingletonInstance()
	options1 := yaml.InternalMcpOptions{Name: "test-mcp-1", ID: "test-id-1", Type: "stdio", Command: "test-command"}
	options2 := yaml.InternalMcpOptions{Name: "test-mcp-2", ID: "test-id-2", Type: "stdio", Command: "test-command"}
	conn1 := manager.CreateConnection("test-id-1", options1)
	conn2 := manager.CreateConnection("test-id-2", options2)
	fake1 := &fakeMCPClient{capabilities: &MCPServerCapabilities{Raw: map[string]any{}}}
	fake2 := &fakeMCPClient{capabilities: &MCPServerCapabilities{Raw: map[string]any{}}}
	conn1.Client = fake1
	conn2.Client = fake2

	var refreshed atomic.Int32
	manager.OnConnectionsRefreshed = func() { refreshed.Add(1) }

	if err := manager.RefreshConnections(context.Background(), true); err != nil {
		t.Fatalf("RefreshConnections: %v", err)
	}
	if !fake1.connectCalled || !fake2.connectCalled {
		t.Fatalf("connectClient not called on all connections")
	}
	if refreshed.Load() != 1 {
		t.Fatalf("onConnectionsRefreshed calls = %d, want 1", refreshed.Load())
	}
}

func TestMCPManagerGetStatuses(t *testing.T) {
	ResetMCPManagerSingleton()
	manager := MCPManagerSingletonInstance()
	options := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-command"}
	connection := manager.CreateConnection("test-id", options)
	fake := &fakeMCPClient{}
	connection.Client = fake
	connection.Status = "connected"

	statuses := manager.GetStatuses()
	if len(statuses) != 1 {
		t.Fatalf("statuses = %d, want 1", len(statuses))
	}
	if statuses[0].Status != "connected" {
		t.Fatalf("status = %s, want connected", statuses[0].Status)
	}
	if statuses[0].Client != fake {
		t.Fatalf("client not attached to status")
	}
}

func TestMCPManagerSetStatusAndGetPromptErrors(t *testing.T) {
	ResetMCPManagerSingleton()
	manager := MCPManagerSingletonInstance()
	options := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-command"}
	manager.CreateConnection("test-id", options)
	manager.SetStatus("test-id", "error")
	if connection := manager.GetConnection("test-id"); connection.Status != "error" {
		t.Fatalf("status = %s, want error", connection.Status)
	}
	_, err := manager.GetPrompt(context.Background(), "missing", "prompt", nil)
	if err == nil || !strings.Contains(err.Error(), "MCP Connection missing not found") {
		t.Fatalf("err = %v, want connection not found", err)
	}
	_ = core.MCPConnectionStatus("")
}
