// 文件说明：测试请求中间件的请求 ID、结构化访问日志、状态码捕获、指标累计与 WebSocket 升级兼容性。
package obs

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// syncBuffer 是并发安全的日志缓冲区，避免服务端协程写入与测试读取产生竞态。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write 追加写入日志字节。
func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String 返回当前缓冲区内容快照。
func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestMiddlewareLogsRequestAndCounts 验证中间件透传请求 ID、写入响应头、记录日志并累计指标。
func TestMiddlewareLogsRequestAndCounts(t *testing.T) {
	var logs syncBuffer
	logger := NewLogger(&logs, "info")
	m := NewMetrics()

	var gotID string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID = RequestID(r)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	})
	handler := m.Middleware(logger, next)

	req := httptest.NewRequest(http.MethodPost, "/api/things?x=1", strings.NewReader("body"))
	req.Header.Set(RequestIDHeader, "req-123")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if gotID != "req-123" {
		t.Fatalf("context request id = %q, want req-123", gotID)
	}
	if rec.Header().Get(RequestIDHeader) != "req-123" {
		t.Fatalf("response request id = %q", rec.Header().Get(RequestIDHeader))
	}
	if rec.Code != http.StatusCreated || rec.Body.String() != "created" {
		t.Fatalf("response = %d %q", rec.Code, rec.Body.String())
	}

	line := strings.TrimSpace(logs.String())
	var entry map[string]any
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		t.Fatalf("access log not JSON: %v (%q)", err, line)
	}
	if entry["msg"] != "http request" {
		t.Fatalf("msg = %v", entry["msg"])
	}
	if entry["method"] != "POST" || entry["path"] != "/api/things" {
		t.Fatalf("method/path = %v %v", entry["method"], entry["path"])
	}
	if entry["status"] != float64(http.StatusCreated) {
		t.Fatalf("status = %v, want 201", entry["status"])
	}
	if entry["request_id"] != "req-123" {
		t.Fatalf("request_id = %v", entry["request_id"])
	}
	if _, ok := entry["duration_ms"].(float64); !ok {
		t.Fatalf("duration_ms missing or not numeric: %v", entry["duration_ms"])
	}

	var out strings.Builder
	m.WritePrometheus(&out)
	if !strings.Contains(out.String(), `http_requests_total{method="POST",status="201"} 1`) {
		t.Fatalf("metrics missing request counter:\n%s", out.String())
	}
}

// TestMiddlewareGeneratesRequestID 验证未携带请求 ID 时自动生成并回写响应头。
func TestMiddlewareGeneratesRequestID(t *testing.T) {
	var logs syncBuffer
	m := NewMetrics()
	handler := m.Middleware(NewLogger(&logs, "error"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(RequestID(r)) != 32 {
			t.Errorf("generated request id length = %d, want 32", len(RequestID(r)))
		}
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	id := rec.Header().Get(RequestIDHeader)
	if len(id) != 32 {
		t.Fatalf("response request id = %q, want 32 hex chars", id)
	}
}

// TestMiddlewareDefaultsStatusOK 验证空处理器未显式写入状态码时按 200 记录并计数。
func TestMiddlewareDefaultsStatusOK(t *testing.T) {
	var logs syncBuffer
	m := NewMetrics()
	handler := m.Middleware(NewLogger(&logs, "info"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/empty", nil))

	var entry map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(logs.String())), &entry); err != nil {
		t.Fatalf("access log not JSON: %v", err)
	}
	if entry["status"] != float64(http.StatusOK) {
		t.Fatalf("status = %v, want 200", entry["status"])
	}
	var out strings.Builder
	m.WritePrometheus(&out)
	if !strings.Contains(out.String(), `http_requests_total{method="GET",status="200"} 1`) {
		t.Fatalf("metrics = %s", out.String())
	}
}

// TestMiddlewareWebSocketUpgrade 验证中间件保留 Hijack 能力，WebSocket 升级后可记录 101 状态。
func TestMiddlewareWebSocketUpgrade(t *testing.T) {
	var logs syncBuffer
	m := NewMetrics()
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_, msg, err := conn.ReadMessage()
		if err == nil {
			_ = conn.WriteMessage(websocket.TextMessage, msg)
		}
	})
	srv := httptest.NewServer(m.Middleware(NewLogger(&logs, "info"), next))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial through middleware failed: %v", err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("ping")); err != nil {
		t.Fatalf("websocket write: %v", err)
	}
	if _, msg, err := conn.ReadMessage(); err != nil || string(msg) != "ping" {
		t.Fatalf("websocket echo = %q, %v", msg, err)
	}
	_ = conn.Close()

	// 升级完成后中间件才写访问日志，这里短暂轮询等待日志落盘。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(logs.String(), `"status":101`) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	line := logs.String()
	if !strings.Contains(line, `"status":101`) {
		t.Fatalf("expected websocket request logged with status 101, got %q", line)
	}
	if !strings.Contains(line, `"request_id":"`) {
		t.Fatalf("expected websocket access log to carry request_id: %q", line)
	}
}
