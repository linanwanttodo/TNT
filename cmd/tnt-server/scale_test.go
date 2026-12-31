// 文件说明：测试服务端 HTTP 超时与请求头上限配置、全局 WebSocket 连接预算及过载时的优雅拒绝。
package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/hub"
	"github.com/linanwanttodo/TNT/internal/server/wslimit"
)

// TestNewHTTPServerConfig 验证 HTTP 服务配置了合理超时、请求头上限与 keep-alive。
func TestNewHTTPServerConfig(t *testing.T) {
	srv := newHTTPServer(http.NewServeMux())
	if srv.ReadHeaderTimeout <= 0 || srv.ReadHeaderTimeout > 30*time.Second {
		t.Fatalf("ReadHeaderTimeout = %v, 期望合理的短超时", srv.ReadHeaderTimeout)
	}
	if srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 {
		t.Fatalf("ReadTimeout = %v, WriteTimeout = %v, 均需为正数", srv.ReadTimeout, srv.WriteTimeout)
	}
	if srv.IdleTimeout <= 0 {
		t.Fatalf("IdleTimeout = %v, 需为正数以回收空闲 keep-alive 连接", srv.IdleTimeout)
	}
	if srv.MaxHeaderBytes != 1<<20 {
		t.Fatalf("MaxHeaderBytes = %d, 期望 1MiB", srv.MaxHeaderBytes)
	}
}

// TestHTTPServerReusesConnections 验证 keep-alive 生效，同一 TCP 连接可复用处理多次请求。
func TestHTTPServerReusesConnections(t *testing.T) {
	srv := newHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true})
	}))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	client := &http.Client{Transport: &http.Transport{}}
	url := "http://" + ln.Addr().String() + "/health"
	// 第一次请求建立连接并读尽响应体，连接回到空闲池。
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("first get: %v", err)
	}
	_, _ = resp.Body.Read(make([]byte, 64))
	resp.Body.Close()

	reused := false
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) { reused = info.Reused },
	}))
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("second get: %v", err)
	}
	resp.Body.Close()
	if !reused {
		t.Fatalf("第二次请求未复用 keep-alive 连接")
	}
}

// TestWSEndpointRejectsWhenBudgetExhausted 验证连接预算耗尽时返回 503 与 Retry-After，连接关闭后名额归还。
func TestWSEndpointRejectsWhenBudgetExhausted(t *testing.T) {
	setTestDataDir(t, t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	t.Setenv("BAREZEN_REQUIRE_AUTH", "")
	useHighLimit(t)

	oldBudget := wsBudget
	wsBudget = wslimit.New(1)
	t.Cleanup(func() { wsBudget = oldBudget })

	h := hub.New()
	t.Cleanup(h.Close)
	mux := http.NewServeMux()
	registerPublicRateLimitedRoutes(mux, h)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("首个连接应被允许: %v", err)
	}
	defer conn.Close()
	if got := wsBudget.InUse(); got != 1 {
		t.Fatalf("预算占用 = %d, 期望 1", got)
	}

	_, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		t.Fatalf("预算耗尽后新连接应被拒绝")
	}
	if resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("拒绝响应 = %+v, 期望 503", resp)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatalf("拒绝响应缺少 Retry-After 头")
	}
	if got := wsBudget.InUse(); got != 1 {
		t.Fatalf("拒绝后预算占用 = %d, 期望 1", got)
	}

	// 关闭首个连接后名额应归还，新连接可以再次建立。
	_ = conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for wsBudget.InUse() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := wsBudget.InUse(); got != 0 {
		t.Fatalf("连接关闭后预算占用 = %d, 期望 0", got)
	}
	conn2, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("名额归还后新连接应被允许: %v", err)
	}
	_ = conn2.Close()
}
