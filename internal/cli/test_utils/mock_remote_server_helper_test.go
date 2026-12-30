// 测试用「远端服务」：/state、/events(SSE)、/message、/pause、/permission、/exit。
//
// 来源：extensions/cli/test-utils/mockRemoteServer.ts
package test_utils

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MockRemoteServerConfig 是 mock 远端服务配置。
type MockRemoteServerConfig struct {
	Port      int
	Responses []string
	// Token 要求每个路由带这个 bearer，模拟 `tnt serve --token`。
	Token string
	// StreamDelayMs 是每个 tick 流出的字符数延迟；越小测试越快。
	StreamDelayMs int
}

// MockPendingPermission 是一条待回答的工具权限请求。
type MockPendingPermission struct {
	ToolName        string
	ToolArgs        any
	RequestID       string
	Timestamp       *int64
	ToolCallPreview []any
}

// MockPermissionResponse 是一次权限回答。
type MockPermissionResponse struct {
	RequestID string
	Approved  bool
}

// MockRemoteServer 是模拟的远端 TNT 服务。
type MockRemoteServer struct {
	mu                   sync.Mutex
	server               *http.Server
	listener             net.Listener
	messages             []map[string]any
	responses            []string
	currentResponseIndex int
	isProcessing         bool
	stopStream           chan struct{}
	pendingPermission    *MockPendingPermission
	permissionResponses  []MockPermissionResponse
	pauseCount           int
	stateRequestCount    int
	eventConnections     map[chan string]struct{}
	streamDelayMs        int
	token                string
}

// NewMockRemoteServer 创建 mock 远端服务（尚未开始监听）。
func NewMockRemoteServer(config MockRemoteServerConfig) *MockRemoteServer {
	responses := config.Responses
	if len(responses) == 0 {
		responses = []string{"Mock response"}
	}
	delay := config.StreamDelayMs
	if delay == 0 {
		delay = 10
	}
	return &MockRemoteServer{
		responses:        responses,
		streamDelayMs:    delay,
		token:            config.Token,
		eventConnections: map[chan string]struct{}{},
	}
}

func (s *MockRemoteServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if s.token != "" {
			header := r.Header.Get("Authorization")
			queryToken := r.URL.Query().Get("token")
			if header != "Bearer "+s.token && queryToken != s.token {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "A valid serve token is required."})
				return
			}
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/state":
			s.mu.Lock()
			s.stateRequestCount++
			snapshot := s.snapshotLocked()
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, snapshot)
		case r.Method == http.MethodGet && r.URL.Path == "/events":
			s.handleEvents(w, r)
		case r.Method == http.MethodPost && r.URL.Path == "/message":
			s.handleMessage(w, r)
		case r.Method == http.MethodPost && r.URL.Path == "/pause":
			s.handlePause(w, r)
		case r.Method == http.MethodPost && r.URL.Path == "/permission":
			s.handlePermission(w, r)
		case r.Method == http.MethodPost && r.URL.Path == "/exit":
			writeJSON(w, http.StatusOK, map[string]any{"message": "Server shutting down", "success": true})
			go func() { _ = s.Stop() }()
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
		}
	})
	return mux
}

func (s *MockRemoteServer) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	if flusher != nil {
		flusher.Flush()
	}
	ch := make(chan string, 32)
	s.mu.Lock()
	s.eventConnections[ch] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.eventConnections, ch)
		s.mu.Unlock()
	}()
	for {
		select {
		case <-r.Context().Done():
			return
		case chunk, open := <-ch:
			if !open {
				return
			}
			if _, err := w.Write([]byte(chunk)); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func (s *MockRemoteServer) handleMessage(w http.ResponseWriter, r *http.Request) {
	body := decodeBody(r)
	message, _ := body["message"].(string)
	if message == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Message field is required"})
		return
	}
	s.mu.Lock()
	s.messages = append(s.messages, map[string]any{"role": "user", "content": message})
	historyLength := len(s.messages)
	s.broadcastLocked("turn.started", map[string]any{
		"type":          "turn.started",
		"model":         "mock-model",
		"historyLength": historyLength,
		"userInput":     message,
	})
	s.mu.Unlock()
	s.processResponse()
	writeJSON(w, http.StatusOK, map[string]any{"queued": true, "position": 1})
}

func (s *MockRemoteServer) handlePause(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.pauseCount++
	processing := s.isProcessing
	if !processing {
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": "No active processing to pause"})
		return
	}
	s.stopProcessingLocked()
	s.broadcastLocked("turn.interrupted", map[string]any{
		"type":   "turn.interrupted",
		"reason": "user",
		"notice": "Paused",
	})
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Agent run paused"})
}

func (s *MockRemoteServer) handlePermission(w http.ResponseWriter, r *http.Request) {
	body := decodeBody(r)
	requestID, _ := body["requestId"].(string)
	approved, _ := body["approved"].(bool)
	s.mu.Lock()
	if s.pendingPermission == nil {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "No pending permission request"})
		return
	}
	if s.pendingPermission.RequestID != requestID {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid request ID"})
		return
	}
	s.pendingPermission = nil
	s.permissionResponses = append(s.permissionResponses, MockPermissionResponse{RequestID: requestID, Approved: approved})
	s.broadcastLocked("permission.resolved", map[string]any{
		"type":      "permission.resolved",
		"requestId": requestID,
		"approved":  approved,
	})
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "approved": approved})
}

func (s *MockRemoteServer) snapshotLocked() map[string]any {
	history := make([]any, 0, len(s.messages))
	for _, msg := range s.messages {
		history = append(history, map[string]any{"message": msg, "contextItems": []any{}})
	}
	var pending any
	if s.pendingPermission != nil {
		pending = s.pendingPermission
	}
	return map[string]any{
		"session": map[string]any{
			"sessionId":          "mock-session",
			"history":            history,
			"workspaceDirectory": "/mock/workspace",
		},
		"isProcessing":       s.isProcessing,
		"messageQueueLength": 0,
		"pendingPermission":  pending,
	}
}

func (s *MockRemoteServer) broadcastLocked(eventType string, event map[string]any) {
	payloadMap := map[string]any{
		"sessionId": "mock-session",
		"turnId":    "mock-turn",
		"seq":       0,
		"timestamp": time.Now().UnixMilli(),
	}
	for key, value := range event {
		payloadMap[key] = value
	}
	payload, _ := json.Marshal(payloadMap)
	chunk := "event: " + eventType + "\ndata: " + string(payload) + "\n\n"
	for connection := range s.eventConnections {
		select {
		case connection <- chunk:
		default:
		}
	}
}

func (s *MockRemoteServer) processResponse() {
	s.mu.Lock()
	if s.isProcessing {
		s.mu.Unlock()
		return
	}
	s.isProcessing = true
	response := s.responses[s.currentResponseIndex%len(s.responses)]
	s.currentResponseIndex++
	streaming := map[string]any{"role": "assistant", "content": ""}
	s.messages = append(s.messages, streaming)
	stop := make(chan struct{})
	s.stopStream = stop
	s.mu.Unlock()

	go func() {
		currentContent := ""
		for _, char := range response {
			select {
			case <-stop:
				return
			case <-time.After(time.Duration(s.streamDelayMs) * time.Millisecond):
			}
			currentContent += string(char)
			s.mu.Lock()
			streaming["content"] = currentContent
			s.broadcastLocked("content.delta", map[string]any{
				"type":  "content.delta",
				"delta": string(char),
			})
			s.mu.Unlock()
		}
		s.mu.Lock()
		s.isProcessing = false
		if s.stopStream == stop {
			s.stopStream = nil
		}
		s.broadcastLocked("turn.completed", map[string]any{
			"type":    "turn.completed",
			"content": currentContent,
		})
		s.mu.Unlock()
	}()
}

func (s *MockRemoteServer) stopProcessingLocked() {
	s.isProcessing = false
	if s.stopStream != nil {
		close(s.stopStream)
		s.stopStream = nil
	}
}

// RequestPermission 排队一条工具权限请求，如同被服务的引擎那样。
func (s *MockRemoteServer) RequestPermission(permission MockPendingPermission) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingPermission = &permission
	s.broadcastLocked("permission.requested", map[string]any{
		"type":      "permission.requested",
		"requestId": permission.RequestID,
		"toolName":  permission.ToolName,
		"toolArgs":  permission.ToolArgs,
	})
}

// DisconnectClients 断开所有打开的 SSE 流，但不停 HTTP 服务器。
func (s *MockRemoteServer) DisconnectClients() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for connection := range s.eventConnections {
		close(connection)
	}
	s.eventConnections = map[chan string]struct{}{}
}

// GetMessages 返回已收到消息的副本。
func (s *MockRemoteServer) GetMessages() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any{}, s.messages...)
}

// ClearMessages 清空消息。
func (s *MockRemoteServer) ClearMessages() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = nil
}

// SetResponses 替换回复队列并回到第一条。
func (s *MockRemoteServer) SetResponses(responses []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.responses = responses
	s.currentResponseIndex = 0
}

// GetStateRequestCount 返回 /state 被访问的次数。
func (s *MockRemoteServer) GetStateRequestCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateRequestCount
}

// GetOpenEventConnections 返回当前打开的 SSE 连接数。
func (s *MockRemoteServer) GetOpenEventConnections() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.eventConnections)
}

// GetPauseCount 返回 /pause 被调用次数。
func (s *MockRemoteServer) GetPauseCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pauseCount
}

// GetPermissionResponses 返回权限回答的副本。
func (s *MockRemoteServer) GetPermissionResponses() []MockPermissionResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]MockPermissionResponse{}, s.permissionResponses...)
}

// GetPendingPermission 返回待回答的权限请求。
func (s *MockRemoteServer) GetPendingPermission() *MockPendingPermission {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pendingPermission
}

// IsServerProcessing 返回是否正在流式响应。
func (s *MockRemoteServer) IsServerProcessing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isProcessing
}

// Start 监听 127.0.0.1:port（0 表示随机端口），返回实际端口。
func (s *MockRemoteServer) Start(port int) (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return 0, err
	}
	actual := listener.Addr().(*net.TCPAddr).Port
	s.mu.Lock()
	s.listener = listener
	s.server = &http.Server{Handler: s.handler()}
	server := s.server
	s.mu.Unlock()
	go func() {
		_ = server.Serve(listener)
	}()
	return actual, nil
}

// Stop 停止流式响应、断开客户端并关闭 HTTP 服务器。
func (s *MockRemoteServer) Stop() error {
	s.mu.Lock()
	s.stopProcessingLocked()
	for connection := range s.eventConnections {
		close(connection)
	}
	s.eventConnections = map[chan string]struct{}{}
	server := s.server
	s.server = nil
	s.listener = nil
	s.mu.Unlock()
	if server != nil {
		return server.Close()
	}
	return nil
}

func decodeBody(r *http.Request) map[string]any {
	body := map[string]any{}
	decoder := json.NewDecoder(r.Body)
	_ = decoder.Decode(&body)
	return body
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	encoded, _ := json.Marshal(payload)
	_, _ = w.Write(encoded)
}

var _ = strings.TrimSpace
var _ = fmt.Sprintf
