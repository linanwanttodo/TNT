// 文件说明：定义服务端运行指标及其 Prometheus 文本格式输出，不依赖第三方客户端库。
package obs

import (
	"fmt"
	"io"
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// httpKey 是 HTTP 请求计数的标签组合：请求方法与响应状态码。
type httpKey struct {
	method string
	status int
}

// Metrics 汇总服务端运行期的计数器与队列深度指标，所有方法均可并发调用。
type Metrics struct {
	mu             sync.Mutex
	httpRequests   map[httpKey]uint64
	wsConnections  uint64
	turnsStarted   uint64
	turnsCompleted uint64
	telemetryBatch uint64
	pushDepthFn    func() int64
}

// NewMetrics 创建一组初始为零值的指标集合。
func NewMetrics() *Metrics {
	return &Metrics{httpRequests: map[httpKey]uint64{}}
}

// Default 是服务端全局共享的指标集合，供各模块直接累计。
var Default = NewMetrics()

// ObserveHTTP 累计一次已处理的 HTTP 请求，按请求方法与状态码区分。
func (m *Metrics) ObserveHTTP(method string, status int) {
	if method == "" {
		method = http.MethodGet
	}
	m.mu.Lock()
	m.httpRequests[httpKey{method: method, status: status}]++
	m.mu.Unlock()
}

// AddWSConnection 累计一次成功建立的 WebSocket 连接。
func (m *Metrics) AddWSConnection() {
	m.mu.Lock()
	m.wsConnections++
	m.mu.Unlock()
}

// AddTurnStarted 累计一次开始的对话回合。
func (m *Metrics) AddTurnStarted() {
	m.mu.Lock()
	m.turnsStarted++
	m.mu.Unlock()
}

// AddTurnCompleted 累计一次结束的对话回合（包括正常完成、失败与取消）。
func (m *Metrics) AddTurnCompleted() {
	m.mu.Lock()
	m.turnsCompleted++
	m.mu.Unlock()
}

// AddTelemetryBatch 累计一次接收并入库的遥测批次。
func (m *Metrics) AddTelemetryBatch() {
	m.mu.Lock()
	m.telemetryBatch++
	m.mu.Unlock()
}

// SetPushQueueDepthFunc 注册推送队列深度的实时计算函数，在抓取指标时调用。
func (m *Metrics) SetPushQueueDepthFunc(fn func() int64) {
	m.mu.Lock()
	m.pushDepthFn = fn
	m.mu.Unlock()
}

// pushQueueDepth 读取当前推送队列深度；未注册计算函数时返回 0。
func (m *Metrics) pushQueueDepth() int64 {
	m.mu.Lock()
	fn := m.pushDepthFn
	m.mu.Unlock()
	if fn == nil {
		return 0
	}
	if n := fn(); n > 0 {
		return n
	}
	return 0
}

// WritePrometheus 按 Prometheus 文本格式输出全部指标。
func (m *Metrics) WritePrometheus(w io.Writer) {
	m.mu.Lock()
	// 复制一份计数快照，避免在排序与输出期间持锁。
	http := make(map[httpKey]uint64, len(m.httpRequests))
	for k, v := range m.httpRequests {
		http[k] = v
	}
	ws := m.wsConnections
	turnsStarted := m.turnsStarted
	turnsCompleted := m.turnsCompleted
	telemetry := m.telemetryBatch
	m.mu.Unlock()

	var b strings.Builder
	b.WriteString("# HELP http_requests_total Total number of HTTP requests handled, by method and status.\n")
	b.WriteString("# TYPE http_requests_total counter\n")
	// 对标签组合排序，保证每次抓取的输出顺序稳定。
	keys := make([]httpKey, 0, len(http))
	for k := range http {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].method != keys[j].method {
			return keys[i].method < keys[j].method
		}
		return keys[i].status < keys[j].status
	})
	for _, k := range keys {
		fmt.Fprintf(&b, "http_requests_total{method=\"%s\",status=\"%s\"} %d\n",
			escapeLabel(k.method), escapeLabel(strconv.Itoa(k.status)), http[k])
	}

	b.WriteString("# HELP ws_connections_total Total number of accepted WebSocket connections.\n")
	b.WriteString("# TYPE ws_connections_total counter\n")
	fmt.Fprintf(&b, "ws_connections_total %d\n", ws)

	b.WriteString("# HELP turns_started_total Total number of conversation turns started.\n")
	b.WriteString("# TYPE turns_started_total counter\n")
	fmt.Fprintf(&b, "turns_started_total %d\n", turnsStarted)

	b.WriteString("# HELP turns_completed_total Total number of conversation turns completed.\n")
	b.WriteString("# TYPE turns_completed_total counter\n")
	fmt.Fprintf(&b, "turns_completed_total %d\n", turnsCompleted)

	b.WriteString("# HELP telemetry_batches_total Total number of telemetry batches accepted.\n")
	b.WriteString("# TYPE telemetry_batches_total counter\n")
	fmt.Fprintf(&b, "telemetry_batches_total %d\n", telemetry)

	b.WriteString("# HELP push_queue_depth Current number of pending push notifications.\n")
	b.WriteString("# TYPE push_queue_depth gauge\n")
	fmt.Fprintf(&b, "push_queue_depth %d\n", m.pushQueueDepth())

	// 进程级指标：供压测工具采集服务端 CPU、常驻内存与 goroutine 数量。
	cpuSeconds, rssBytes := processSnapshot()
	b.WriteString("# HELP process_cpu_seconds_total Total user and system CPU time spent in seconds.\n")
	b.WriteString("# TYPE process_cpu_seconds_total counter\n")
	fmt.Fprintf(&b, "process_cpu_seconds_total %.3f\n", cpuSeconds)
	b.WriteString("# HELP process_resident_memory_bytes Resident memory size in bytes.\n")
	b.WriteString("# TYPE process_resident_memory_bytes gauge\n")
	fmt.Fprintf(&b, "process_resident_memory_bytes %d\n", rssBytes)
	b.WriteString("# HELP go_goroutines Number of goroutines that currently exist.\n")
	b.WriteString("# TYPE go_goroutines gauge\n")
	fmt.Fprintf(&b, "go_goroutines %d\n", runtime.NumGoroutine())

	_, _ = io.WriteString(w, b.String())
}

// escapeLabel 转义 Prometheus 标签值中的反斜杠、引号与换行符。
func escapeLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return v
}

// Handler 返回暴露指标文本的 HTTP 处理器，仅允许 GET 请求。
func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		m.WritePrometheus(w)
	})
}

// 以下为面向全局默认指标集合的便捷函数，供各业务模块直接调用。

// ObserveHTTP 累计一次默认指标集合中的 HTTP 请求。
func ObserveHTTP(method string, status int) { Default.ObserveHTTP(method, status) }

// AddWSConnection 累计一次默认指标集合中的 WebSocket 连接。
func AddWSConnection() { Default.AddWSConnection() }

// AddTurnStarted 累计一次默认指标集合中开始的回合。
func AddTurnStarted() { Default.AddTurnStarted() }

// AddTurnCompleted 累计一次默认指标集合中结束的回合。
func AddTurnCompleted() { Default.AddTurnCompleted() }

// AddTelemetryBatch 累计一次默认指标集合中的遥测批次。
func AddTelemetryBatch() { Default.AddTelemetryBatch() }

// SetPushQueueDepthFunc 为默认指标集合注册推送队列深度计算函数。
func SetPushQueueDepthFunc(fn func() int64) { Default.SetPushQueueDepthFunc(fn) }

// MetricsHandler 返回默认指标集合的 HTTP 处理器。
func MetricsHandler() http.Handler { return Default.Handler() }
