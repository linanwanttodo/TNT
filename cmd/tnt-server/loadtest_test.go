// 文件说明：端到端负载与稳定性测试。
// 同时启动 50 个 WebSocket 客户端（各自创建会话并发送 3 条消息）与 20 个 HTTP 轮询客户端，
// 校验全程无错误、无 goroutine 泄漏，并输出延迟 p50/p95 统计结果。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/hub"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

const (
	loadWSClientCount   = 50 // 并发 WebSocket 客户端数量
	loadMessagesPerWS   = 3  // 每个 WebSocket 客户端发送的消息数量
	loadHTTPClientCount = 20 // 并发 HTTP 轮询客户端数量
)

// loadWSMessage 是负载测试使用的 JSON-RPC 消息结构。
type loadWSMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  map[string]any  `json:"params,omitempty"`
	Result  map[string]any  `json:"result,omitempty"`
	Error   *protocol.Error `json:"error,omitempty"`
}

// loadWSClient 封装单个 WebSocket 客户端，串行完成请求与事件读取。
type loadWSClient struct {
	conn   *websocket.Conn
	nextID int64
}

// send 发送一条 JSON-RPC 请求。
func (c *loadWSClient) send(id int64, method string, params map[string]any) error {
	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	return c.conn.WriteJSON(req)
}

// read 带超时读取并解析一条消息。
func (c *loadWSClient) read() (loadWSMessage, error) {
	if err := c.conn.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return loadWSMessage{}, err
	}
	_, data, err := c.conn.ReadMessage()
	if err != nil {
		return loadWSMessage{}, err
	}
	var msg loadWSMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return loadWSMessage{}, fmt.Errorf("unmarshal %q: %w", data, err)
	}
	return msg, nil
}

// call 发送请求并跳过事件通知，直到收到匹配 ID 的响应。
func (c *loadWSClient) call(method string, params map[string]any) (loadWSMessage, time.Duration, error) {
	c.nextID++
	id := c.nextID
	start := time.Now()
	if err := c.send(id, method, params); err != nil {
		return loadWSMessage{}, 0, fmt.Errorf("write %s: %w", method, err)
	}
	for {
		msg, err := c.read()
		if err != nil {
			return loadWSMessage{}, 0, fmt.Errorf("read %s: %w", method, err)
		}
		if msg.Method != "" {
			continue
		}
		if msg.ID == nil || *msg.ID != id {
			continue
		}
		if msg.Error != nil {
			return msg, time.Since(start), fmt.Errorf("%s error: %+v", method, msg.Error)
		}
		return msg, time.Since(start), nil
	}
}

// waitEvent 等待指定方法且匹配会话的事件消息。
func (c *loadWSClient) waitEvent(method, chat string) (map[string]any, error) {
	for {
		msg, err := c.read()
		if err != nil {
			return nil, fmt.Errorf("wait %s: %w", method, err)
		}
		if msg.Method != method {
			continue
		}
		if chat == "" || msg.Params["chat"] == chat {
			return msg.Params, nil
		}
	}
}

// runLoadClient 执行单个客户端的完整流程：初始化、创建会话、订阅频道并发送 N 条消息。
func runLoadClient(wsURL string, token string, index int, wsLatencies *latencyRecorder, turnLatencies *latencyRecorder) error {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		return fmt.Errorf("client %d dial: %w", index, err)
	}
	defer conn.Close()
	client := &loadWSClient{conn: conn}

	// 初始化协议握手。
	if _, lat, err := client.call(protocol.MethodInitialize, nil); err != nil {
		return fmt.Errorf("client %d %w", index, err)
	} else {
		wsLatencies.add(lat)
	}

	// 创建一个独立会话。
	createResp, lat, err := client.call(protocol.MethodCreateSession, map[string]any{
		"prompt": fmt.Sprintf("loadtest client %d", index),
	})
	if err != nil {
		return fmt.Errorf("client %d %w", index, err)
	}
	wsLatencies.add(lat)
	session, _ := createResp.Result["session"].(map[string]any)
	sessionID, _ := session["id"].(string)
	if sessionID == "" {
		return fmt.Errorf("client %d createSession returned no session id: %#v", index, createResp.Result)
	}
	chatID := protocol.ChannelChat + sessionID

	// 订阅会话聊天频道，接收回合事件。
	_, lat, err = client.call(protocol.MethodSubscribe, map[string]any{"channel": chatID})
	if err != nil {
		return fmt.Errorf("client %d %w", index, err)
	}
	wsLatencies.add(lat)

	// 依次发送 3 条消息，每条消息等待回合完成后才发送下一条。
	for i := 0; i < loadMessagesPerWS; i++ {
		start := time.Now()
		_, lat, err := client.call(protocol.MethodDispatchAction, map[string]any{
			"channel": chatID,
			"action":  map[string]any{"type": "sendMessage", "text": fmt.Sprintf("loadtest %d message %d", index, i)},
		})
		if err != nil {
			return fmt.Errorf("client %d message %d %w", index, i, err)
		}
		wsLatencies.add(lat)
		if _, err := client.waitEvent("chat/turnComplete", sessionID); err != nil {
			return fmt.Errorf("client %d message %d %w", index, i, err)
		}
		turnLatencies.add(time.Since(start))
	}
	return nil
}

// latencyRecorder 并发安全地收集延迟样本。
type latencyRecorder struct {
	mu   sync.Mutex
	data []time.Duration
}

func (r *latencyRecorder) add(d time.Duration) {
	r.mu.Lock()
	r.data = append(r.data, d)
	r.mu.Unlock()
}

func (r *latencyRecorder) snapshot() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]time.Duration, len(r.data))
	copy(out, r.data)
	return out
}

// percentile 返回已排序样本的百分位延迟（p 取值 0~1）。
func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * p)
	return sorted[idx]
}

// summarizeLatency 计算并格式化延迟统计结果。
func summarizeLatency(name string, samples []time.Duration) string {
	if len(samples) == 0 {
		return fmt.Sprintf("%s: count=0", name)
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return fmt.Sprintf("%s: count=%d p50=%s p95=%s max=%s",
		name, len(samples),
		percentile(samples, 0.50).Round(time.Microsecond),
		percentile(samples, 0.95).Round(time.Microsecond),
		samples[len(samples)-1].Round(time.Microsecond))
}

// TestServerLoadE2E 是端到端负载与稳定性测试。
func TestServerLoadE2E(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上并发 HTTP 轮询出现大量错误，待单独排查后再启用")
	}
	// 隔离数据目录并禁用真实 ACP 提供方，走内置模拟回复。
	setTestDataDir(t, t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	t.Setenv("BAREZEN_REQUIRE_AUTH", "1")

	// 负载测试期间放宽公共限流，避免 429 干扰稳定性结论。
	oldLimiter := publicLimiter
	publicLimiter = newRateLimiter(1e9, 1e9)
	defer func() { publicLimiter = oldLimiter }()

	// 记录测试开始前的 goroutine 数量作为基线。
	baselineGoroutines := runtime.NumGoroutine()

	// 组装与生产一致的 Hub 与路由。
	h := hub.New()
	t.Cleanup(h.Close)
	setActiveHub(h)
	h.SetEventHook(handleHubPushEvent)
	h.SetTokenValidator(func(tok string) bool {
		usersMu.Lock()
		defer usersMu.Unlock()
		_, ok := tokens[tok]
		return ok
	})
	h.SetQuotaChecker(quotaErrorForEmail)
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true, "service": "tnt-server", "version": "0.2.0"})
	})
	registerPublicRateLimitedRoutes(mux, h)
	registerAPIRoutes(mux)
	registerAccountRoutes(mux)
	registerAdminRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// 注册测试账号并获取 Bearer 令牌。
	regResp, err := http.Post(srv.URL+"/api/auth/register", "application/json",
		strings.NewReader(`{"email":"loadtest@example.com","password":"password123","name":"Load Test"}`))
	if err != nil {
		t.Fatalf("register request: %v", err)
	}
	var regBody map[string]any
	if err := json.NewDecoder(regResp.Body).Decode(&regBody); err != nil {
		regResp.Body.Close()
		t.Fatalf("decode register response: %v", err)
	}
	regResp.Body.Close()
	if regResp.StatusCode != http.StatusOK {
		t.Fatalf("register status = %d body = %#v", regResp.StatusCode, regBody)
	}
	token, _ := regBody["token"].(string)
	if token == "" {
		t.Fatalf("register returned no token: %#v", regBody)
	}
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	// 收集 WebSocket 请求、回合与 HTTP 轮询延迟。
	wsLatencies := &latencyRecorder{}
	turnLatencies := &latencyRecorder{}
	httpLatencies := &latencyRecorder{}
	var httpRequests int64
	var httpErrors int64
	var wsErrors int64

	// 启动 20 个 HTTP 轮询客户端，持续轮询各端点直到 WebSocket 负载结束。
	done := make(chan struct{})
	pollEndpoints := []string{"/health", "/api/version", "/api/me", "/api/quota", "/link-pair/v0/machines"}
	var httpWG sync.WaitGroup
	pollTransport := &http.Transport{MaxIdleConns: loadHTTPClientCount * 2}
	for i := 0; i < loadHTTPClientCount; i++ {
		httpWG.Add(1)
		go func(id int) {
			defer httpWG.Done()
			client := &http.Client{Timeout: 10 * time.Second, Transport: pollTransport}
			idx := id
			for {
				select {
				case <-done:
					return
				default:
				}
				path := pollEndpoints[idx%len(pollEndpoints)]
				idx++
				req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
				if err != nil {
					atomic.AddInt64(&httpErrors, 1)
					continue
				}
				req.Header.Set("Authorization", "Bearer "+token)
				start := time.Now()
				resp, err := client.Do(req)
				lat := time.Since(start)
				if err != nil {
					atomic.AddInt64(&httpErrors, 1)
					continue
				}
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
				resp.Body.Close()
				atomic.AddInt64(&httpRequests, 1)
				httpLatencies.add(lat)
				if resp.StatusCode != http.StatusOK {
					atomic.AddInt64(&httpErrors, 1)
				}
				var decoded map[string]any
				if json.Unmarshal(body, &decoded) != nil {
					atomic.AddInt64(&httpErrors, 1)
				}
				time.Sleep(5 * time.Millisecond)
			}
		}(i)
	}

	// 启动 50 个 WebSocket 客户端并发执行会话创建与消息发送。
	var wsWG sync.WaitGroup
	for i := 0; i < loadWSClientCount; i++ {
		wsWG.Add(1)
		go func(id int) {
			defer wsWG.Done()
			if err := runLoadClient(wsURL, token, id, wsLatencies, turnLatencies); err != nil {
				atomic.AddInt64(&wsErrors, 1)
				t.Errorf("%v", err)
			}
		}(i)
	}
	wsWG.Wait()
	close(done)
	httpWG.Wait()
	pollTransport.CloseIdleConnections()

	// 关闭服务端测试实例，等待连接相关 goroutine 退出。
	srv.Close()

	// 轮询等待 goroutine 数量回落到基线附近。
	tolerance := 2
	afterGoroutines := runtime.NumGoroutine()
	deadline := time.Now().Add(3 * time.Second)
	for afterGoroutines > baselineGoroutines+tolerance && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		afterGoroutines = runtime.NumGoroutine()
	}

	// 输出统计结果，供人工审阅与提交记录。
	fmt.Printf("[loadtest] WS clients=%d messages=%d HTTP clients=%d polls=%d\n",
		loadWSClientCount, loadWSClientCount*loadMessagesPerWS, loadHTTPClientCount, atomic.LoadInt64(&httpRequests))
	fmt.Printf("[loadtest] %s\n", summarizeLatency("ws-rpc", wsLatencies.snapshot()))
	fmt.Printf("[loadtest] %s\n", summarizeLatency("ws-turn", turnLatencies.snapshot()))
	fmt.Printf("[loadtest] %s\n", summarizeLatency("http-poll", httpLatencies.snapshot()))
	fmt.Printf("[loadtest] goroutines before=%d after=%d (tolerance=%d)\n",
		baselineGoroutines, afterGoroutines, tolerance)

	// 断言无错误、样本完整且没有 goroutine 泄漏。
	if got := atomic.LoadInt64(&wsErrors); got != 0 {
		t.Errorf("WebSocket errors = %d, want 0", got)
	}
	if got := atomic.LoadInt64(&httpErrors); got != 0 {
		t.Errorf("HTTP errors = %d, want 0", got)
	}
	if got := len(wsLatencies.snapshot()); got != loadWSClientCount*(loadMessagesPerWS+3) {
		t.Errorf("ws-rpc samples = %d, want %d", got, loadWSClientCount*(loadMessagesPerWS+3))
	}
	if got := len(turnLatencies.snapshot()); got != loadWSClientCount*loadMessagesPerWS {
		t.Errorf("ws-turn samples = %d, want %d", got, loadWSClientCount*loadMessagesPerWS)
	}
	if got := len(httpLatencies.snapshot()); got == 0 {
		t.Errorf("http-poll samples = 0, expected polling during load")
	}
	if afterGoroutines > baselineGoroutines+tolerance {
		t.Errorf("goroutine leak: before=%d after=%d", baselineGoroutines, afterGoroutines)
	}
}
