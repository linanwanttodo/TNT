// 文件说明：测试服务端优雅退出流程，覆盖新连接拒绝、回合排空、超时取消与存储关闭。
package main

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/hub"
)

// discardLogger 返回丢弃全部输出的日志器，用于测试优雅退出流程。
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// resetShuttingDown 在测试结束后恢复关闭标记，避免影响其他测试。
func resetShuttingDown(t *testing.T) {
	t.Helper()
	old := shuttingDown.Load()
	t.Cleanup(func() { shuttingDown.Store(old) })
}

// TestShutdownRejectsNewWebSocket 验证进入关闭流程后 /ws 直接返回 503 且拒绝升级。
func TestShutdownRejectsNewWebSocket(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	t.Setenv("BAREZEN_REQUIRE_AUTH", "")
	resetShuttingDown(t)

	h := hub.New()
	t.Cleanup(h.Close)
	mux := http.NewServeMux()
	registerPublicRateLimitedRoutes(mux, h)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	shuttingDown.Store(true)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	_, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		t.Fatalf("关闭期间新 WebSocket 连接应被拒绝")
	}
	if resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("拒绝响应 = %+v, 期望 503", resp)
	}
}

// newTestServer 启动一个本地 HTTP 服务用于优雅退出测试。
func newTestServer(t *testing.T) *http.Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := newHTTPServer(http.NotFoundHandler())
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

// TestShutdownGracefullyDrainsActiveTurns 验证优雅退出会等待进行中的回合自然结束并关闭存储。
func TestShutdownGracefullyDrainsActiveTurns(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	resetShuttingDown(t)

	h := hub.New()
	t.Cleanup(h.Close)
	if _, err := h.CreateSessionAndPrompt("repo", "hello"); err != nil {
		t.Fatalf("启动回合失败: %v", err)
	}
	if got := h.ActiveTurns(); got != 1 {
		t.Fatalf("进行中回合数 = %d, 期望 1", got)
	}
	srv := newTestServer(t)
	result := shutdownGracefully(srv, h, 5*time.Second, discardLogger())
	if !result.Drained {
		t.Fatalf("回合应在超时前自然排空: %+v", result)
	}
	if result.ActiveTurns != 1 || result.CancelledTurns != 0 {
		t.Fatalf("汇总回合数异常: %+v", result)
	}
	if result.StoreErr != nil {
		t.Fatalf("关闭存储失败: %v", result.StoreErr)
	}
	if h.ActiveTurns() != 0 {
		t.Fatalf("退出后仍有进行中回合")
	}
	if !shuttingDownNow() {
		t.Fatalf("退出后应保持关闭标记")
	}
}

// TestShutdownGracefullyCancelsAfterTimeout 验证排空超时会强制取消进行中的回合。
func TestShutdownGracefullyCancelsAfterTimeout(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	resetShuttingDown(t)

	h := hub.New()
	t.Cleanup(h.Close)
	if _, err := h.CreateSessionAndPrompt("repo", "hello"); err != nil {
		t.Fatalf("启动回合失败: %v", err)
	}
	srv := newTestServer(t)
	result := shutdownGracefully(srv, h, 50*time.Millisecond, discardLogger())
	if result.Drained {
		t.Fatalf("超时较短的回合不应被标记为自然排空: %+v", result)
	}
	if result.CancelledTurns != 1 {
		t.Fatalf("取消回合数 = %d, 期望 1", result.CancelledTurns)
	}
	if h.ActiveTurns() != 0 {
		t.Fatalf("取消后仍有进行中回合")
	}
	if result.StoreErr != nil {
		t.Fatalf("关闭存储失败: %v", result.StoreErr)
	}
}
