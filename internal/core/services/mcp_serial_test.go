package services

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// blockingTransport 是可控的 MCP 传输：Send 记录并发峰值，直到 release 放行后才回复 tools/call。
type blockingTransport struct {
	client   *mcpClient
	inFlight *atomic.Int32
	peak     *atomic.Int32
	arrived  chan struct{}
	release  chan struct{}
}

func (t *blockingTransport) Start(_ context.Context, _ func([]byte), _ func(error)) error { return nil }

func (t *blockingTransport) Send(_ context.Context, raw []byte) error {
	var request struct {
		ID     int64  `json:"id"`
		Method string `json:"method"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		return err
	}
	if request.Method != "tools/call" {
		response, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": map[string]any{}})
		t.client.handleMessage(response)
		return nil
	}
	current := t.inFlight.Add(1)
	for {
		seen := t.peak.Load()
		if current <= seen || t.peak.CompareAndSwap(seen, current) {
			break
		}
	}
	if t.arrived != nil {
		select {
		case t.arrived <- struct{}{}:
		default:
		}
	}
	if t.release != nil {
		<-t.release
	}
	response, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      request.ID,
		"result":  map[string]any{"content": []any{map[string]any{"type": "text", "text": "ok"}}},
	})
	t.client.handleMessage(response)
	t.inFlight.Add(-1)
	return nil
}

func (t *blockingTransport) Close() error { return nil }

func serviceWithTransport(t *testing.T, config MCPServerConfig, transport *blockingTransport) *MCPService {
	t.Helper()
	service := NewMCPService()
	client := newLocalMCPClient()
	client.transport = transport
	transport.client = client
	connection := &serverConnection{
		MCPConnectionInfo: MCPConnectionInfo{
			Config: config,
			Status: MCPServerStatusConnected,
			Tools:  []MCPTool{{"name": "ping"}},
		},
		client: client,
	}
	connection.reclaimable.Status = MCPServerStatusConnected
	service.connections[config.Name] = connection
	service.connectionIndex[&connection.reclaimable] = connection
	return service
}

func TestMCPSerialServerRejectsOverlappingCalls(t *testing.T) {
	var inFlight, peak atomic.Int32
	release := make(chan struct{})
	arrived := make(chan struct{}, 2)
	transport := &blockingTransport{inFlight: &inFlight, peak: &peak, arrived: arrived, release: release}
	service := serviceWithTransport(t, MCPServerConfig{Name: "browser", Concurrency: "serial"}, transport)

	var wg sync.WaitGroup
	start := func() {
		defer wg.Done()
		if _, err := service.RunTool("ping", map[string]any{}, "browser", context.Background()); err != nil {
			t.Errorf("RunTool: %v", err)
		}
	}
	wg.Add(2)
	go start()
	select {
	case <-arrived:
	case <-time.After(time.Second):
		t.Fatal("first call did not reach transport")
	}
	go start()
	select {
	case <-arrived:
		t.Fatal("second serial call entered the transport while the first was still running")
	case <-time.After(60 * time.Millisecond):
	}
	close(release)
	wg.Wait()
	if got := peak.Load(); got != 1 {
		t.Fatalf("peak concurrent calls = %d, want 1", got)
	}
}

func TestMCPParallelServerAllowsConcurrentCalls(t *testing.T) {
	var inFlight, peak atomic.Int32
	release := make(chan struct{})
	arrived := make(chan struct{}, 2)
	transport := &blockingTransport{inFlight: &inFlight, peak: &peak, arrived: arrived, release: release}
	service := serviceWithTransport(t, MCPServerConfig{Name: "github"}, transport)

	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := service.RunTool("ping", map[string]any{}, "github", context.Background()); err != nil {
				t.Errorf("RunTool: %v", err)
			}
		}()
	}
	for range 2 {
		select {
		case <-arrived:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("parallel calls did not reach the transport concurrently")
		}
	}
	close(release)
	wg.Wait()
	if got := peak.Load(); got != 2 {
		t.Fatalf("peak concurrent calls = %d, want 2", got)
	}
}

func TestMCPSerialWaitHonoursCancellation(t *testing.T) {
	var inFlight, peak atomic.Int32
	release := make(chan struct{})
	arrived := make(chan struct{}, 1)
	transport := &blockingTransport{inFlight: &inFlight, peak: &peak, arrived: arrived, release: release}
	service := serviceWithTransport(t, MCPServerConfig{Name: "browser"}, transport)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = service.RunTool("ping", map[string]any{}, "browser", context.Background())
	}()
	<-arrived
	waitCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := service.RunTool("ping", map[string]any{}, "browser", waitCtx)
	if err == nil || !strings.Contains(err.Error(), "exclusive access") {
		close(release)
		t.Fatalf("err = %v, want exclusive access cancellation", err)
	}
	close(release)
	<-done
}
