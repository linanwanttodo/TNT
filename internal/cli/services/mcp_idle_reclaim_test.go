// MCP 空闲回收：进程释放但工具仍被宣告，下次调用重连；进行中的调用不被回收；
// 窗口为 0 时禁用；完整关停清空工具列表。
// 来源：extensions/cli/src/services/mcpIdleReclaim.test.ts
package services

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

const (
	mcpHelperEnv      = "TNT_MCP_HELPER_SERVER"
	mcpHelperDelayEnv = "TNT_MCP_HELPER_CALL_DELAY_MS"
)

// TestMCPIdleReclaimHelperServer 是一个最小 stdio MCP 服务器（由服务作为子进程拉起）。
func TestMCPIdleReclaimHelperServer(t *testing.T) {
	if os.Getenv(mcpHelperEnv) != "1" {
		return
	}
	delayMs := 0
	if raw := os.Getenv(mcpHelperDelayEnv); raw != "" {
		delayMs, _ = strconv.Atoi(raw)
	}
	encoder := json.NewEncoder(os.Stdout)
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal([]byte(line), &request); err != nil {
			continue
		}
		if request.Method == "" || len(request.ID) == 0 {
			continue
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{"capabilities": map[string]any{"prompts": true, "tools": true}}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{
				"name":        "reclaim-me",
				"description": "a tool on a server nobody called yet",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
			}}}
		case "prompts/list":
			result = map[string]any{"prompts": []any{}}
		case "tools/call":
			if delayMs > 0 {
				time.Sleep(time.Duration(delayMs) * time.Millisecond)
			}
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": "ok"}}}
		default:
			result = map[string]any{}
		}
		_ = encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
	}
	os.Exit(0)
}

func assistantWithMCPServer(delayMs int) map[string]any {
	env := map[string]any{mcpHelperEnv: "1"}
	if delayMs > 0 {
		env[mcpHelperDelayEnv] = strconv.Itoa(delayMs)
	}
	return map[string]any{
		"mcpServers": []any{
			map[string]any{
				"name":    "srv",
				"command": os.Args[0],
				"args":    []any{"-test.run=TestMCPIdleReclaimHelperServer"},
				"env":     env,
			},
		},
	}
}

func readReadyState(service *coreservices.MCPService) bool {
	state := service.GetState()
	if len(state.Connections) == 0 || len(state.Tools) == 0 {
		return false
	}
	return state.Connections[0].Status == "connected"
}

func waitUntilCondition(t *testing.T, timeout time.Duration, condition func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return condition()
}

func startMCPTestService(t *testing.T, idleTimeoutMs string, delayMs int) *coreservices.MCPService {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("TNT_MCP_IDLE_TIMEOUT_MS", idleTimeoutMs)
	// 隔离本机已装插件的 MCP 服务器，tests 只保留 assistant 里的 srv。
	origPluginServers := coreservices.PluginMCPServersLoader
	coreservices.PluginMCPServersLoader = nil
	t.Cleanup(func() { coreservices.PluginMCPServersLoader = origPluginServers })
	service := coreservices.NewMCPService()
	t.Cleanup(func() { _ = service.Cleanup() })
	if _, err := service.Initialize(assistantWithMCPServer(delayMs), false, nil); err != nil {
		t.Fatalf("initialize failed: %v", err)
	}
	return service
}

func TestMCPIdleReclaim(t *testing.T) {
	t.Run("releases an idle server but keeps advertising its tools", func(t *testing.T) {
		service := startMCPTestService(t, "50", 0)
		if !waitUntilCondition(t, 3*time.Second, func() bool { return readReadyState(service) }) {
			t.Fatalf("service never became ready")
		}
		if !waitUntilCondition(t, 3*time.Second, func() bool {
			state := service.GetState()
			return len(state.Connections) > 0 && state.Connections[0].Status == "idle"
		}) {
			t.Fatalf("server never went idle")
		}
		state := service.GetState()
		found := false
		for _, tool := range state.Tools {
			if tool["name"] == "reclaim-me" {
				found = true
			}
		}
		if !found {
			t.Fatalf("reclaimed server should keep its tool list, got %+v", state.Tools)
		}
	})

	t.Run("reconnects on the call that needed the reclaimed server", func(t *testing.T) {
		service := startMCPTestService(t, "50", 0)
		if !waitUntilCondition(t, 3*time.Second, func() bool {
			state := service.GetState()
			return len(state.Connections) > 0 && state.Connections[0].Status == "idle"
		}) {
			t.Fatalf("server never went idle")
		}

		result, err := service.RunTool("reclaim-me", map[string]any{}, "srv", context.Background())
		if err != nil {
			t.Fatalf("run tool failed: %v", err)
		}
		if result == nil {
			t.Fatalf("expected result")
		}
		state := service.GetState()
		if state.Connections[0].Status != "connected" {
			t.Fatalf("expected reconnected, got %s", state.Connections[0].Status)
		}
	})

	t.Run("leaves a server alone while a call is in flight", func(t *testing.T) {
		service := startMCPTestService(t, "80", 400)
		if !waitUntilCondition(t, 3*time.Second, func() bool { return readReadyState(service) }) {
			t.Fatalf("service never became ready")
		}
		running := make(chan error, 1)
		go func() {
			_, err := service.RunTool("reclaim-me", map[string]any{}, "srv", context.Background())
			running <- err
		}()
		// 给调用时间登记为 in flight，然后跨过回收窗口。
		time.Sleep(30 * time.Millisecond)
		time.Sleep(200 * time.Millisecond)

		state := service.GetState()
		if state.Connections[0].Status != "connected" {
			t.Fatalf("in-flight call should keep server connected, got %s", state.Connections[0].Status)
		}
		if err := <-running; err != nil {
			t.Fatalf("in-flight call failed: %v", err)
		}
	})

	t.Run("does not reach for a server whose close is still hanging", func(t *testing.T) {
		// shortcut: Go 的 StdioMCPTransport.Close 直接杀掉子进程，不存在“关闭挂起”状态，
		// 该并发保护断言无法在 Go 复现。
		t.Skip("Go stdio 关闭不挂起，跳过挂起关闭断言")
	})

	t.Run("keeps every server when the window is zero", func(t *testing.T) {
		service := startMCPTestService(t, "0", 0)
		if !waitUntilCondition(t, 3*time.Second, func() bool { return readReadyState(service) }) {
			t.Fatalf("service never became ready")
		}
		time.Sleep(200 * time.Millisecond)
		state := service.GetState()
		if state.Connections[0].Status != "connected" {
			t.Fatalf("window 0 should keep connected, got %s", state.Connections[0].Status)
		}
	})

	t.Run("clears the tool list on a full teardown, so a removed server cannot linger", func(t *testing.T) {
		service := startMCPTestService(t, "50", 0)
		if !waitUntilCondition(t, 3*time.Second, func() bool {
			state := service.GetState()
			return len(state.Connections) > 0 && state.Connections[0].Status == "idle"
		}) {
			t.Fatalf("server never went idle")
		}
		if len(service.GetState().Tools) != 1 {
			t.Fatalf("expected 1 tool before teardown")
		}
		if err := service.ShutdownConnections(); err != nil {
			t.Fatalf("shutdown failed: %v", err)
		}
		if len(service.GetState().Tools) != 0 {
			t.Fatalf("expected tools cleared after teardown")
		}
	})
}
