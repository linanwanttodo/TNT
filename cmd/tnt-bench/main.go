// 文件说明：WebSocket 合成客户端压测工具。
// 生成指定数量的并发 WebSocket 客户端，每个客户端执行 initialize + listSessions，
// 并按概率创建会话、发送消息；期间采集服务端 CPU/RSS/goroutine 指标与请求延迟分位数，
// 最后输出汇总表格和调优建议。默认 10000 客户端，笔记本可用 -clients 500 之类的小规模运行。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// config 保存本次压测的全部参数。
type config struct {
	url        string
	token      string
	metricsURL string
	clients    int
	msgProb    float64
	reserveFDs int
	ramp       time.Duration
	hold       time.Duration
	timeout    time.Duration
	requested  int
	actual     int
	fdCap      uint64
	capFDs     bool
	noMetrics  bool
	fdRaised   bool
	fdCapped   bool
}

// rpcMessage 是客户端解析服务端 JSON-RPC 响应与事件所需的最小结构。
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// rpcError 表示 JSON-RPC 错误对象。
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// latencyRecorder 并发安全地按阶段收集延迟样本。
type latencyRecorder struct {
	mu      sync.Mutex
	samples map[string][]time.Duration
}

// newLatencyRecorder 创建延迟记录器。
func newLatencyRecorder() *latencyRecorder {
	return &latencyRecorder{samples: map[string][]time.Duration{}}
}

// add 记录一次某阶段的请求耗时。
func (r *latencyRecorder) add(kind string, d time.Duration) {
	r.mu.Lock()
	r.samples[kind] = append(r.samples[kind], d)
	r.mu.Unlock()
}

// summary 返回指定阶段的排序后样本快照。
func (r *latencyRecorder) snapshot(kind string) []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	src := r.samples[kind]
	out := make([]time.Duration, len(src))
	copy(out, src)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// errorTracker 按阶段统计错误次数，并为每个阶段保留第一条错误信息。
type errorTracker struct {
	mu     sync.Mutex
	counts map[string]int64
	first  map[string]string
}

// newErrorTracker 创建错误记录器。
func newErrorTracker() *errorTracker {
	return &errorTracker{counts: map[string]int64{}, first: map[string]string{}}
}

// add 记录某阶段的一次错误。
func (t *errorTracker) add(phase string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.counts[phase]++
	if _, ok := t.first[phase]; !ok {
		t.first[phase] = err.Error()
	}
}

// total 返回错误总数。
func (t *errorTracker) total() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	var n int64
	for _, c := range t.counts {
		n += c
	}
	return n
}

// snapshot 返回错误计数与首个错误样本的副本。
func (t *errorTracker) snapshot() (map[string]int64, map[string]string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	counts := make(map[string]int64, len(t.counts))
	for k, v := range t.counts {
		counts[k] = v
	}
	first := make(map[string]string, len(t.first))
	for k, v := range t.first {
		first[k] = v
	}
	return counts, first
}

// benchClient 表示一个合成 WebSocket 客户端。
type benchClient struct {
	cfg       *config
	idx       int
	conn      *websocket.Conn
	nextID    int64
	pendingMu sync.Mutex
	pending   map[int64]chan rpcMessage
	closed    chan struct{}
}

// call 发送一条 JSON-RPC 请求并等待匹配 ID 的响应；服务端广播事件会被读循环丢弃。
func (c *benchClient) call(method string, params map[string]any) (json.RawMessage, time.Duration, error) {
	c.nextID++
	id := c.nextID
	ch := make(chan rpcMessage, 1)
	c.pendingMu.Lock()
	c.pending[id] = ch
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
	}()

	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	start := time.Now()
	_ = c.conn.SetWriteDeadline(time.Now().Add(c.cfg.timeout))
	if err := c.conn.WriteJSON(req); err != nil {
		return nil, time.Since(start), fmt.Errorf("写入 %s 失败: %w", method, err)
	}
	timer := time.NewTimer(c.cfg.timeout)
	defer timer.Stop()
	select {
	case msg := <-ch:
		d := time.Since(start)
		if msg.Error != nil {
			return nil, d, fmt.Errorf("%s 返回错误 %d: %s", method, msg.Error.Code, msg.Error.Message)
		}
		return msg.Result, d, nil
	case <-c.closed:
		return nil, time.Since(start), fmt.Errorf("%s 等待响应时连接已关闭", method)
	case <-timer.C:
		return nil, time.Since(start), fmt.Errorf("%s 等待响应超时（%s）", method, c.cfg.timeout)
	}
}

// readLoop 持续读取服务端消息，将响应分发给对应请求并丢弃广播事件。
// 保持读取可以避免服务端推送事件填满缓冲区导致写阻塞。
func (c *benchClient) readLoop() {
	defer close(c.closed)
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg rpcMessage
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		// 事件通知没有 ID，直接丢弃；只需消费掉即可。
		if msg.Method != "" || msg.ID == nil {
			continue
		}
		c.pendingMu.Lock()
		ch := c.pending[*msg.ID]
		c.pendingMu.Unlock()
		if ch != nil {
			select {
			case ch <- msg:
			default:
			}
		}
	}
}

// run 执行单个客户端的完整生命周期：拨号、握手、查询会话、偶发消息，并保持连接直到释放。
func (c *benchClient) run(rec *latencyRecorder, errs *errorTracker, connected *atomic.Int64, setupDone, done *sync.WaitGroup, release <-chan struct{}) {
	defer done.Done()
	setupPending := true
	signalSetup := func() {
		if setupPending {
			setupPending = false
			setupDone.Done()
		}
	}
	defer signalSetup()

	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = c.cfg.timeout
	header := http.Header{}
	if c.cfg.token != "" {
		header.Set("Authorization", "Bearer "+c.cfg.token)
	}
	conn, _, err := dialer.Dial(c.cfg.url, header)
	if err != nil {
		errs.add("dial", err)
		return
	}
	c.conn = conn
	c.closed = make(chan struct{})
	go c.readLoop()
	defer func() { _ = c.conn.Close() }()
	connected.Add(1)

	// 1. 协议初始化握手。
	if _, d, err := c.call(protocol.MethodInitialize, nil); err != nil {
		errs.add("initialize", err)
		return
	} else {
		rec.add("initialize", d)
	}

	// 2. 拉取会话列表。
	if _, d, err := c.call(protocol.MethodListSessions, nil); err != nil {
		errs.add("listSessions", err)
		return
	} else {
		rec.add("listSessions", d)
	}

	// 3. 按概率模拟“偶发消息”：创建独立会话并发送一条消息。
	if rand.Float64() < c.cfg.msgProb {
		raw, d, err := c.call(protocol.MethodCreateSession, map[string]any{
			"prompt": fmt.Sprintf("bench client %d", c.idx),
		})
		if err != nil {
			errs.add("createSession", err)
		} else {
			rec.add("createSession", d)
			if sessionID := sessionIDFromResult(raw); sessionID != "" {
				_, d, err := c.call(protocol.MethodDispatchAction, map[string]any{
					"channel": protocol.ChannelChat + sessionID,
					"action":  map[string]any{"type": "sendMessage", "text": "bench ping"},
				})
				if err != nil {
					errs.add("sendMessage", err)
				} else {
					rec.add("sendMessage", d)
				}
			}
		}
	}

	signalSetup()
	// 保持连接直到主流程释放，用于观察稳态资源占用。
	select {
	case <-release:
	case <-c.closed:
	}
}

// sessionIDFromResult 从 createSession 响应中提取会话 ID。
func sessionIDFromResult(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var payload struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}
	return payload.Session.ID
}

// serverMetrics 是从服务端 /metrics 解析出的关键运行指标。
type serverMetrics struct {
	cpuSeconds    float64
	rssBytes      float64
	goroutines    float64
	wsConnections float64
	turnsStarted  float64
}

// scrapeMetrics 抓取并解析服务端 Prometheus 指标。
func scrapeMetrics(client *http.Client, metricsURL string) (*serverMetrics, error) {
	resp, err := client.Get(metricsURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("指标接口返回状态码 %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	m := &serverMetrics{}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseFloat(fields[1], 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "process_cpu_seconds_total":
			m.cpuSeconds = val
		case "process_resident_memory_bytes":
			m.rssBytes = val
		case "go_goroutines":
			m.goroutines = val
		case "ws_connections_total":
			m.wsConnections = val
		case "turns_started_total":
			m.turnsStarted = val
		}
	}
	return m, nil
}

// deriveMetricsURL 将 ws/wss 地址转换为同主机的 http/https /metrics 地址。
func deriveMetricsURL(wsURL string) string {
	u, err := url.Parse(wsURL)
	if err != nil || u.Host == "" {
		return ""
	}
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	}
	u.Path = "/metrics"
	u.RawQuery = ""
	return u.String()
}

// resolveFDs 根据文件描述符上限计算实际客户端数量。
func resolveFDs(cfg *config) {
	cfg.actual = cfg.requested
	capacity, raised, err := fdCapacity()
	if err != nil || capacity == 0 {
		// 无法检测上限时不做截断，交由运行时直接报错。
		return
	}
	cfg.fdCap = capacity
	cfg.fdRaised = raised
	avail := int(capacity) - cfg.reserveFDs
	if avail < 1 {
		avail = 1
	}
	if cfg.requested > avail {
		if cfg.capFDs {
			cfg.actual = avail
			cfg.fdCapped = true
		}
	}
}

// percentile 返回已排序样本的百分位延迟（p 取 0~1，最近秩法）。
func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// meanDuration 返回样本平均耗时。
func meanDuration(sorted []time.Duration) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	var sum time.Duration
	for _, d := range sorted {
		sum += d
	}
	return sum / time.Duration(len(sorted))
}

// formatDuration 以毫秒为单位格式化延迟。
func formatDuration(d time.Duration) string {
	return fmt.Sprintf("%.2fms", float64(d)/float64(time.Millisecond))
}

// formatBytes 将字节数格式化为人类可读的 MB。
func formatMB(bytes float64) string {
	return fmt.Sprintf("%.1f MB", bytes/(1024*1024))
}

// printLatencyTable 打印各阶段延迟统计表。
func printLatencyTable(rec *latencyRecorder) []latencySummary {
	kinds := []struct {
		key   string
		label string
	}{
		{"initialize", "initialize"},
		{"listSessions", "listSessions"},
		{"createSession", "createSession"},
		{"sendMessage", "sendMessage"},
	}
	out := make([]latencySummary, 0, len(kinds))
	fmt.Println()
	fmt.Println("请求延迟（客户端观测）:")
	fmt.Printf("%-14s %8s %10s %10s %10s %10s %10s\n", "阶段", "样本数", "平均", "p50", "p95", "p99", "最大")
	fmt.Println(strings.Repeat("-", 80))
	for _, k := range kinds {
		ss := rec.snapshot(k.key)
		s := latencySummary{key: k.key, count: len(ss)}
		if len(ss) > 0 {
			s.mean = meanDuration(ss)
			s.p50 = percentile(ss, 0.50)
			s.p95 = percentile(ss, 0.95)
			s.p99 = percentile(ss, 0.99)
			s.max = ss[len(ss)-1]
		}
		fmt.Printf("%-14s %8d %10s %10s %10s %10s %10s\n",
			k.label, s.count, formatDuration(s.mean), formatDuration(s.p50),
			formatDuration(s.p95), formatDuration(s.p99), formatDuration(s.max))
		out = append(out, s)
	}
	return out
}

// latencySummary 保存某阶段的汇总延迟，用于生成调优建议。
type latencySummary struct {
	key   string
	count int
	mean  time.Duration
	p50   time.Duration
	p95   time.Duration
	p99   time.Duration
	max   time.Duration
}

// printResourceTable 打印服务端资源指标表。
func printResourceTable(base, steady, final *serverMetrics, holdElapsed time.Duration) {
	if steady == nil {
		fmt.Println()
		fmt.Println("服务端资源: 未能采集 /metrics（服务端未暴露或地址不可达）")
		return
	}
	if base == nil {
		// 基线抓取失败时以稳态快照作为基线，避免出现空指针。
		base = &serverMetrics{}
	}
	cpuStart := base.cpuSeconds
	cpuEnd := steady.cpuSeconds
	if final != nil {
		cpuEnd = final.cpuSeconds
	}
	cpuDelta := cpuEnd - cpuStart
	cpuPct := 0.0
	if holdElapsed > 0 {
		cpuPct = cpuDelta / holdElapsed.Seconds() * 100
	}
	rssDelta := steady.rssBytes - base.rssBytes
	gorDelta := steady.goroutines - base.goroutines
	wsDelta := steady.wsConnections - base.wsConnections

	fmt.Println()
	fmt.Println("服务端资源（/metrics）:")
	fmt.Printf("%-22s %14s %14s %16s\n", "指标", "基线", "稳态", "变化")
	fmt.Println(strings.Repeat("-", 72))
	fmt.Printf("%-22s %14s %14s %16s\n", "CPU 时间(秒)",
		fmt.Sprintf("%.3f", base.cpuSeconds), fmt.Sprintf("%.3f", cpuEnd),
		fmt.Sprintf("+%.3f (%.1f%% 单核)", cpuDelta, cpuPct))
	fmt.Printf("%-22s %14s %14s %16s\n", "RSS(常驻内存)",
		formatMB(base.rssBytes), formatMB(steady.rssBytes), "+"+formatMB(rssDelta))
	fmt.Printf("%-22s %14.0f %14.0f %16s\n", "Goroutines",
		base.goroutines, steady.goroutines, fmt.Sprintf("+%.0f", gorDelta))
	fmt.Printf("%-22s %14.0f %14.0f %16s\n", "累计 WebSocket 连接",
		base.wsConnections, steady.wsConnections, fmt.Sprintf("+%.0f", wsDelta))
	if steady.turnsStarted > 0 || base.turnsStarted > 0 {
		fmt.Printf("%-22s %14.0f %14.0f %16s\n", "累计回合数",
			base.turnsStarted, steady.turnsStarted,
			fmt.Sprintf("+%.0f", steady.turnsStarted-base.turnsStarted))
	}
}

// printRecommendations 根据本次测量结果输出针对性的调优建议。
func printRecommendations(cfg *config, connected int64, base, steady *serverMetrics, lat []latencySummary, errs *errorTracker) {
	fmt.Println()
	fmt.Println("推荐调优:")
	if cfg.fdCap > 0 {
		if cfg.fdCapped {
			fmt.Printf("- 文件描述符：请求 %d 个客户端，但 RLIMIT_NOFILE=%d（预留 %d）仅能容纳 %d 个。请先执行 `ulimit -n 65536`（或更高），再用多台压测机/多进程分摊到 10k 客户端。\n",
				cfg.requested, cfg.fdCap, cfg.reserveFDs, cfg.actual)
		} else {
			fmt.Printf("- 文件描述符：当前 RLIMIT_NOFILE=%d，运行 %d 客户端充足；要压测 10k 以上建议 `ulimit -n 65536`，并确保服务端进程的 ulimit 同样足够。\n",
				cfg.fdCap, cfg.actual)
		}
	} else {
		fmt.Println("- 文件描述符：无法读取 RLIMIT_NOFILE，请确认宿主机 `ulimit -n` 至少为 客户端数 + 服务端连接数 + 预留系统 FD。")
	}
	fmt.Println("- 连接模型：每个 WebSocket 连接在服务端消耗读/写两个 goroutine；当前每连接约 2 个 goroutine，10k 连接即约 2 万 goroutine。可考虑合并读写（单 goroutine + epoll）或提高连接上限前先压测内存与调度开销。")
	if steady != nil && base != nil && connected > 0 {
		gorPer := (steady.goroutines - base.goroutines) / float64(connected)
		rssPerKB := (steady.rssBytes - base.rssBytes) / 1024 / float64(connected)
		fmt.Printf("- 内存：本次测量每连接约 %.1f KB 常驻内存（RSS 增量 / 连接数）。内存偏高时优先限制事件日志长度、裁剪会话轮次与广播队列，并调大 GOGC（例如 GOGC=200）以减少 GC CPU。\n", rssPerKB)
		fmt.Printf("- Goroutine：本次测量每连接约 %.2f 个服务端 goroutine；连接数继续提升前请确认 GOMAXPROCS=%d 下的调度与 GC 压力。\n", gorPer, runtime.GOMAXPROCS(0))
	} else {
		fmt.Println("- 内存：请在服务端 /metrics 可访问时观察 RSS 与 goroutine 增量，按“每连接 KB”评估 10k 规模所需内存。")
	}
	fmt.Println("- 广播扇出：当前 Hub 的 broadcast 会向所有连接推送事件，并向客户端 send 队列非阻塞投递（满则丢弃）；10k 连接下事件风暴会放大 CPU 与带宽。建议按订阅频道路由事件、合并 chat/delta 增量、批量写入并保留背压策略。")
	fmt.Println("- 会话语义：listSessions 在全局锁内遍历 h.order 并转换会话；会话数很大时会成为锁竞争点。建议分页/缓存快照，并避免每次广播都 O(连接数) 拷贝客户端列表。")
	// 按实测 p95 给出延迟建议。
	var slow []string
	for _, s := range lat {
		if s.count > 0 && s.p95 > 50*time.Millisecond {
			slow = append(slow, fmt.Sprintf("%s p95=%s", s.key, formatDuration(s.p95)))
		}
	}
	if len(slow) > 0 {
		fmt.Printf("- 延迟：以下阶段 p95 超过 50ms：%s。优先排查 sqlite 同步持久化（saveLocked）、全局锁竞争与服务端 GC；可通过减少持久化频率、批量化写入、提升 GOMAXPROCS 改善。\n", strings.Join(slow, "，"))
	} else {
		fmt.Println("- 延迟：本次各阶段 p95 均在 50ms 以内；若在 10k 规模下 p95 上升，优先观察 sqlite 持久化与全局锁竞争。")
	}
	if total := errs.total(); total > 0 {
		counts, _ := errs.snapshot()
		fmt.Printf("- 错误：本次共 %d 次失败（%v）。10k 规模下连接失败通常来自 FD 上限、端口耗尽或 accept 队列溢出，请提高 ulimit、收紧重试退避并调整 net.core.somaxconn。\n", total, counts)
	}
	fmt.Printf("- 笔记本压测：使用 `go run ./cmd/tnt-bench -clients 500` 或 `CLIENTS=500 ./scripts/loadtest.sh` 即可小规模复现；10k 客户端需要把 ulimit 和 GOMAXPROCS/内存一起调高。\n")
}

// main 解析参数并执行完整压测流程。
func main() {
	wsURL := flag.String("url", "ws://127.0.0.1:8787/ws", "WebSocket 服务端地址")
	clients := flag.Int("clients", 10000, "并发客户端数量（笔记本可设为几百）")
	msgProb := flag.Float64("msg-prob", 0.05, "每个客户端创建会话并发送消息的概率（0~1，模拟偶发消息）")
	token := flag.String("token", os.Getenv("BENCH_TOKEN"), "WebSocket 鉴权令牌（可选，也可用 BENCH_TOKEN 环境变量）")
	capFDs := flag.Bool("cap-fds", true, "客户端数量超过可用 FD 上限时自动截断")
	reserveFDs := flag.Int("reserve-fds", 64, "为系统保留的文件描述符数量")
	ramp := flag.Duration("ramp", 0, "客户端拨号渐入时长（0 表示同时发起）")
	hold := flag.Duration("hold", 3*time.Second, "全部就绪后保持连接的时长")
	timeout := flag.Duration("timeout", 60*time.Second, "单次拨号/请求等待超时")
	metricsURL := flag.String("metrics-url", "", "服务端 /metrics 地址（默认由 -url 推导）")
	noMetrics := flag.Bool("no-metrics", false, "关闭服务端 /metrics 指标采集")
	flag.Parse()

	if *clients <= 0 {
		fmt.Fprintln(os.Stderr, "错误: -clients 必须大于 0")
		os.Exit(2)
	}
	if *msgProb < 0 || *msgProb > 1 {
		fmt.Fprintln(os.Stderr, "错误: -msg-prob 必须在 0~1 之间")
		os.Exit(2)
	}
	cfg := &config{
		url:        *wsURL,
		clients:    *clients,
		msgProb:    *msgProb,
		token:      *token,
		capFDs:     *capFDs,
		reserveFDs: *reserveFDs,
		ramp:       *ramp,
		hold:       *hold,
		timeout:    *timeout,
		metricsURL: *metricsURL,
		noMetrics:  *noMetrics,
		requested:  *clients,
	}
	if cfg.metricsURL == "" {
		cfg.metricsURL = deriveMetricsURL(cfg.url)
	}
	resolveFDs(cfg)

	fmt.Printf("========== WebSocket 压测开始 ==========\n")
	fmt.Printf("目标: %s\n", cfg.url)
	if cfg.fdCapped {
		fmt.Printf("客户端: 请求 %d，受 FD 上限(=%d，预留 %d)限制，实际启动 %d\n",
			cfg.requested, cfg.fdCap, cfg.reserveFDs, cfg.actual)
	} else {
		fmt.Printf("客户端: %d（FD 上限: %d）\n", cfg.actual, cfg.fdCap)
	}
	fmt.Printf("偶发消息概率: %.2f，保持连接: %s，渐入时长: %s\n", cfg.msgProb, cfg.hold, cfg.ramp)

	// 采集服务端基线指标（失败不影响压测本身）。
	var httpClient *http.Client
	var baseMetrics *serverMetrics
	if !cfg.noMetrics && cfg.metricsURL != "" {
		httpClient = &http.Client{Timeout: 5 * time.Second}
		if m, err := scrapeMetrics(httpClient, cfg.metricsURL); err == nil {
			baseMetrics = m
		} else {
			fmt.Printf("提示: 无法采集服务端指标 %s: %v\n", cfg.metricsURL, err)
		}
	}

	rec := newLatencyRecorder()
	errs := newErrorTracker()
	var connected atomic.Int64
	startAt := time.Now()
	release := make(chan struct{})
	n := cfg.actual
	setupDone := &sync.WaitGroup{}
	done := &sync.WaitGroup{}
	setupDone.Add(n)
	done.Add(n)

	for i := 0; i < n; i++ {
		client := &benchClient{cfg: cfg, idx: i, pending: map[int64]chan rpcMessage{}}
		go func(idx int) {
			// 渐入：按序号把拨号分散到整个 ramp 时间段内。
			if cfg.ramp > 0 && n > 0 {
				delay := time.Duration(int64(cfg.ramp) * int64(idx) / int64(n))
				if delay > 0 {
					time.Sleep(delay)
				}
			}
			client.run(rec, errs, &connected, setupDone, done, release)
		}(i)
	}

	// 等待所有客户端完成握手与查询（或超时）。
	setupFinished := make(chan struct{})
	go func() {
		setupDone.Wait()
		close(setupFinished)
	}()
	timedOut := false
	select {
	case <-setupFinished:
	case <-time.After(cfg.timeout):
		timedOut = true
		fmt.Fprintln(os.Stderr, "警告: 等待客户端就绪超时，将按当前已就绪连接继续采集并结束")
	}

	// 采集稳态指标并保持连接 hold 时长。
	var steadyMetrics, finalMetrics *serverMetrics
	holdStart := time.Now()
	if httpClient != nil {
		if m, err := scrapeMetrics(httpClient, cfg.metricsURL); err == nil {
			steadyMetrics = m
		}
	}
	if cfg.hold > 0 {
		time.Sleep(cfg.hold)
	}
	holdElapsed := time.Since(holdStart)
	if httpClient != nil {
		if m, err := scrapeMetrics(httpClient, cfg.metricsURL); err == nil {
			finalMetrics = m
		}
	}

	// 释放所有连接并等待客户端退出。
	close(release)
	done.Wait()
	totalElapsed := time.Since(startAt)
	okConnected := connected.Load()

	// 汇总输出。
	fmt.Println()
	fmt.Println("==================== 压测结果汇总 ====================")
	fmt.Printf("实际启动客户端: %d，连接成功: %d，总耗时: %s\n", n, okConnected, totalElapsed.Round(time.Millisecond))
	if timedOut {
		fmt.Println("注意: 客户端就绪阶段发生超时，结果包含尚未完成握手的连接。")
	}
	latSummary := printLatencyTable(rec)
	if steadyMetrics != nil {
		printResourceTable(baseMetrics, steadyMetrics, finalMetrics, holdElapsed)
	} else {
		fmt.Println()
		fmt.Println("服务端资源: 未采集到 /metrics 指标（可检查 -metrics-url 或服务端版本）")
	}
	counts, first := errs.snapshot()
	if len(counts) > 0 {
		fmt.Println()
		fmt.Println("错误统计:")
		for phase, c := range counts {
			fmt.Printf("- %-14s %6d  %s\n", phase, c, first[phase])
		}
	}
	printRecommendations(cfg, okConnected, baseMetrics, steadyMetrics, latSummary, errs)
	fmt.Println()
	if okConnected == 0 {
		fmt.Println("结果: 没有任何客户端连接成功，请检查服务端地址与鉴权配置。")
		os.Exit(1)
	}
	if errs.total() > 0 {
		// 存在部分失败时返回非零退出码，便于 CI 检测。
		fmt.Println("结果: 压测完成，但存在错误，请查看上方错误统计。")
		os.Exit(1)
	}
	fmt.Println("结果: 压测完成，全程无错误。")
}
