// 远程同步测试：SSE 块解析、事件流断开后重连并重取状态、待处理权限展示与
// 应答、/pause 打断、带 token 的鉴权调用。
//
// 来源：extensions/cli/src/ui/hooks/useChat.remote.sync.test.ts
package hooks

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core"
)

type mockRemoteServer struct {
	t        *testing.T
	mu       sync.Mutex
	token    string
	response string
	delay    time.Duration

	history             []core.ChatHistoryItem
	processing          bool
	pendingPermission   map[string]any
	messages            []map[string]any
	permissionResponses []map[string]any
	pauseCount          int
	stateRequests       int
	openConnections     int

	clients   map[int]chan string
	nextCli   int
	server    *http.Server
	listener  net.Listener
	stopBroad chan struct{}
}

func newMockRemoteServer(t *testing.T, token, response string) *mockRemoteServer {
	return &mockRemoteServer{
		t:        t,
		token:    token,
		response: response,
		clients:  map[int]chan string{},
	}
}

func (s *mockRemoteServer) start(port int) int {
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		s.t.Fatalf("listen: %v", err)
	}
	s.listener = listener
	s.stopBroad = make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/state", s.handleState)
	mux.HandleFunc("/message", s.handleMessage)
	mux.HandleFunc("/pause", s.handlePause)
	mux.HandleFunc("/permission", s.handlePermission)
	mux.HandleFunc("/events", s.handleEvents)
	server := &http.Server{Handler: mux}
	s.server = server
	go func() { _ = server.Serve(listener) }()
	return listener.Addr().(*net.TCPAddr).Port
}

func (s *mockRemoteServer) stop() {
	s.mu.Lock()
	server := s.server
	broad := s.stopBroad
	s.server = nil
	s.mu.Unlock()
	if broad != nil {
		close(broad)
	}
	if server != nil {
		_ = server.Close()
	}
	s.disconnectClients()
}

func (s *mockRemoteServer) disconnectClients() {
	s.mu.Lock()
	for id, ch := range s.clients {
		close(ch)
		delete(s.clients, id)
	}
	s.mu.Unlock()
}

func (s *mockRemoteServer) broadcast(eventType string) {
	s.mu.Lock()
	channels := make([]chan string, 0, len(s.clients))
	for _, ch := range s.clients {
		channels = append(channels, ch)
	}
	s.mu.Unlock()
	for _, ch := range channels {
		select {
		case ch <- eventType:
		default:
		}
	}
}

func (s *mockRemoteServer) authorized(r *http.Request) bool {
	if s.token == "" {
		return true
	}
	return strings.TrimSpace(r.Header.Get("Authorization")) == "Bearer "+s.token
}

func (s *mockRemoteServer) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.stateRequests++
	history := append([]core.ChatHistoryItem{}, s.history...)
	processing := s.processing
	pending := s.pendingPermission
	stateCount := s.stateRequests
	s.mu.Unlock()
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	payload := map[string]any{
		"session":            map[string]any{"sessionId": "s1", "history": history},
		"isProcessing":       processing,
		"messageQueueLength": 0,
	}
	if pending != nil {
		payload["pendingPermission"] = pending
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
	_ = stateCount
}

func (s *mockRemoteServer) handleMessage(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "valid serve token required"})
		return
	}
	var payload map[string]any
	_ = json.NewDecoder(r.Body).Decode(&payload)
	s.mu.Lock()
	s.messages = append(s.messages, payload)
	s.processing = true
	delay := s.delay
	response := s.response
	s.mu.Unlock()
	go func() {
		if delay > 0 {
			time.Sleep(delay)
		}
		s.mu.Lock()
		s.history = append(s.history, core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "assistant", Content: response},
			ContextItems: []core.ContextItemWithID{},
		})
		s.processing = false
		s.mu.Unlock()
		s.broadcast("turn.completed")
	}()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte("{}"))
}

func (s *mockRemoteServer) handlePause(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.pauseCount++
	s.processing = false
	s.mu.Unlock()
	_, _ = w.Write([]byte("{}"))
}

func (s *mockRemoteServer) handlePermission(w http.ResponseWriter, r *http.Request) {
	var payload map[string]any
	_ = json.NewDecoder(r.Body).Decode(&payload)
	s.mu.Lock()
	s.permissionResponses = append(s.permissionResponses, payload)
	s.pendingPermission = nil
	s.mu.Unlock()
	_, _ = w.Write([]byte("{}"))
	s.broadcast("permission.resolved")
}

func (s *mockRemoteServer) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no flusher", http.StatusInternalServerError)
		return
	}
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	ch := make(chan string, 8)
	s.mu.Lock()
	id := s.nextCli
	s.nextCli++
	s.clients[id] = ch
	s.openConnections++
	broad := s.stopBroad
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		if _, exists := s.clients[id]; exists {
			delete(s.clients, id)
			s.openConnections--
		}
		s.mu.Unlock()
	}()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-broad:
			return
		case eventType, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: {\"type\":\"%s\"}\n\n", eventType, eventType)
			flusher.Flush()
		}
	}
}

func (s *mockRemoteServer) requestPermission(requestID, toolName string) {
	s.mu.Lock()
	s.pendingPermission = map[string]any{
		"requestId": requestID,
		"toolName":  toolName,
		"toolArgs":  map[string]any{"command": "ls"},
	}
	s.mu.Unlock()
	s.broadcast("permission.requested")
}

func (s *mockRemoteServer) openEventConnections() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openConnections
}

func (s *mockRemoteServer) stateRequestCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateRequests
}

func (s *mockRemoteServer) pauseCountValue() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pauseCount
}

func (s *mockRemoteServer) permissionResponsesSnapshot() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any{}, s.permissionResponses...)
}

func (s *mockRemoteServer) isProcessing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.processing
}

func (s *mockRemoteServer) hasMessage(content string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, message := range s.messages {
		if message["message"] == content {
			return true
		}
	}
	return false
}

func resetRemoteTestState() {
	services.Services.ChatHistory = freshUninitializedHistoryService()
}

func TestParseSseBlockReadsEventNameAndPayload(t *testing.T) {
	type parsedEvent struct {
		eventType string
		data      any
	}
	events := []parsedEvent{}
	ParseSseBlock(": keep-alive\n\nevent: turn.completed\ndata: {\"type\":\"turn.completed\",\"content\":\"hi\"}", func(eventType string, data any) {
		events = append(events, parsedEvent{eventType: eventType, data: data})
	})
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].eventType != "turn.completed" {
		t.Fatalf("unexpected event type: %s", events[0].eventType)
	}
	payload, ok := events[0].data.(map[string]any)
	if !ok || payload["content"] != "hi" {
		t.Fatalf("unexpected payload: %+v", events[0].data)
	}
}

func TestRemoteSyncReconnectsAndRefetchesState(t *testing.T) {
	resetRemoteTestState()
	server := newMockRemoteServer(t, "", "hello from remote")
	server.delay = 1 * time.Millisecond
	port := server.start(0)
	defer server.stop()

	remoteURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	var mu sync.Mutex
	connectionStates := []bool{}
	cleanup := SetupRemoteSync(SetupRemoteSyncOptions{
		RemoteURL:               remoteURL,
		SetIsWaitingForResponse: func(bool) {},
		SetResponseStartTime:    func(updater func(prev *int64) *int64) { updater(nil) },
		OnConnectionChange: func(connected bool) {
			mu.Lock()
			connectionStates = append(connectionStates, connected)
			mu.Unlock()
		},
		RetryInitialMs:    20,
		RetryMaxMs:        80,
		FallbackPollMs:    60000,
		RefreshDebounceMs: 5,
	})
	defer cleanup()

	waitUntil(t, "first event stream", func() bool { return server.openEventConnections() == 1 })
	waitUntil(t, "initial state fetch", func() bool { return server.stateRequestCount() >= 1 })

	HandleRemoteMessage(HandleRemoteMessageOptions{RemoteURL: remoteURL, MessageContent: "hi"})
	waitUntil(t, "assistant answer in state", func() bool {
		for _, item := range services.Services.ChatHistory.GetHistory() {
			if content, ok := item.Message.Content.(string); ok && content == "hello from remote" {
				return true
			}
		}
		return false
	})

	requestsBeforeDrop := server.stateRequestCount()
	server.disconnectClients()
	waitUntil(t, "fresh event stream after drop", func() bool { return server.openEventConnections() == 1 })
	waitUntil(t, "reconnect state fetch", func() bool { return server.stateRequestCount() > requestsBeforeDrop })

	server.stop()
	time.Sleep(60 * time.Millisecond)
	server.start(port)
	waitUntil(t, "event stream after server restart", func() bool { return server.openEventConnections() >= 1 })
	waitUntil(t, "restored history after restart", func() bool {
		for _, item := range services.Services.ChatHistory.GetHistory() {
			if content, ok := item.Message.Content.(string); ok && content == "hello from remote" {
				return true
			}
		}
		return false
	})
	mu.Lock()
	connectedCount := 0
	for _, state := range connectionStates {
		if state {
			connectedCount++
		}
	}
	mu.Unlock()
	if connectedCount < 2 {
		t.Fatalf("expected at least 2 connections, got %d", connectedCount)
	}
}

func TestRemoteSyncSurfacesPendingPermissionAndAnswersThroughPermission(t *testing.T) {
	resetRemoteTestState()
	server := newMockRemoteServer(t, "", "hello")
	port := server.start(0)
	defer server.stop()
	remoteURL := fmt.Sprintf("http://127.0.0.1:%d", port)

	var active *ActivePermissionRequest
	var mu sync.Mutex
	cleanup := SetupRemoteSync(SetupRemoteSyncOptions{
		RemoteURL:               remoteURL,
		SetIsWaitingForResponse: func(bool) {},
		SetResponseStartTime:    func(updater func(prev *int64) *int64) { updater(nil) },
		SetActivePermissionRequest: func(updater func(current *ActivePermissionRequest) *ActivePermissionRequest) {
			mu.Lock()
			active = updater(active)
			mu.Unlock()
		},
		RetryInitialMs:    20,
		RetryMaxMs:        80,
		FallbackPollMs:    60000,
		RefreshDebounceMs: 5,
	})
	defer cleanup()

	waitUntil(t, "event stream", func() bool { return server.openEventConnections() == 1 })
	server.requestPermission("req-1", "bash")

	waitUntil(t, "pending permission in UI", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return active != nil
	})
	mu.Lock()
	if active.RequestID != "req-1" || active.ToolName != "bash" {
		t.Fatalf("unexpected active permission: %+v", active)
	}
	mu.Unlock()

	answered := HandleRemotePermissionResponse(HandleRemotePermissionOptions{
		RemoteURL: remoteURL,
		RequestID: "req-1",
		Approved:  true,
	})
	if !answered {
		t.Fatalf("expected permission answered")
	}
	responses := server.permissionResponsesSnapshot()
	if len(responses) != 1 || responses[0]["requestId"] != "req-1" || responses[0]["approved"] != true {
		t.Fatalf("unexpected permission responses: %+v", responses)
	}
	waitUntil(t, "cleared permission in UI", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return active == nil
	})
}

func TestRemoteSyncPausesActiveRunThroughPause(t *testing.T) {
	resetRemoteTestState()
	server := newMockRemoteServer(t, "", "a long answer that takes a while to stream")
	server.delay = 25 * time.Millisecond
	port := server.start(0)
	defer server.stop()
	remoteURL := fmt.Sprintf("http://127.0.0.1:%d", port)

	HandleRemoteMessage(HandleRemoteMessageOptions{RemoteURL: remoteURL, MessageContent: "go"})
	waitUntil(t, "processing to start", func() bool { return server.isProcessing() })

	if !HandleRemotePause(remoteURL, "") {
		t.Fatalf("expected pause success")
	}
	if server.pauseCountValue() != 1 {
		t.Fatalf("expected pause count 1, got %d", server.pauseCountValue())
	}
	if server.isProcessing() {
		t.Fatalf("expected processing stopped")
	}
}

func TestRemoteSyncSendsBearerTokenOnAuthenticatedCalls(t *testing.T) {
	resetRemoteTestState()
	server := newMockRemoteServer(t, "s3cret", "ok")
	port := server.start(0)
	defer server.stop()
	remoteURL := fmt.Sprintf("http://127.0.0.1:%d", port)

	HandleRemoteMessage(HandleRemoteMessageOptions{
		RemoteURL:      remoteURL,
		MessageContent: "with token",
		Token:          "s3cret",
	})
	waitUntil(t, "authenticated message", func() bool { return server.hasMessage("with token") })

	HandleRemoteMessage(HandleRemoteMessageOptions{
		RemoteURL:      remoteURL,
		MessageContent: "without token",
	})
	waitUntil(t, "rejected message notice", func() bool {
		for _, item := range services.Services.ChatHistory.GetHistory() {
			if content, ok := item.Message.Content.(string); ok && strings.Contains(content, "valid serve token") {
				return true
			}
		}
		return false
	})
	if server.hasMessage("without token") {
		t.Fatalf("expected unauthenticated message rejected")
	}
}

var _ = httptest.NewServer
