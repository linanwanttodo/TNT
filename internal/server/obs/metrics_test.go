// 文件说明：测试指标累计、Prometheus 文本输出以及 /metrics 处理器的请求方法限制。
package obs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// TestMetricsWritePrometheus 验证全部指标的类型、标签与数值输出正确。
func TestMetricsWritePrometheus(t *testing.T) {
	m := NewMetrics()
	m.ObserveHTTP("GET", 200)
	m.ObserveHTTP("GET", 200)
	m.ObserveHTTP("POST", 500)
	m.AddWSConnection()
	m.AddTurnStarted()
	m.AddTurnStarted()
	m.AddTurnCompleted()
	m.AddTelemetryBatch()
	m.SetPushQueueDepthFunc(func() int64 { return 7 })

	var b strings.Builder
	m.WritePrometheus(&b)
	out := b.String()

	wants := []string{
		"# TYPE http_requests_total counter",
		`http_requests_total{method="GET",status="200"} 2`,
		`http_requests_total{method="POST",status="500"} 1`,
		"# TYPE ws_connections_total counter",
		"ws_connections_total 1",
		"turns_started_total 2",
		"turns_completed_total 1",
		"telemetry_batches_total 1",
		"push_queue_depth 7",
		"# TYPE push_queue_depth gauge",
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Fatalf("metrics output missing %q:\n%s", want, out)
		}
	}
	// GET(200) 应排在 POST(500) 之前，保证输出顺序稳定。
	if strings.Index(out, `http_requests_total{method="GET"`) > strings.Index(out, `http_requests_total{method="POST"`) {
		t.Fatalf("http metrics not sorted by method:\n%s", out)
	}
}

// TestMetricsZeroPushDepth 验证未注册队列深度函数时输出 0，且负值被规整为 0。
func TestMetricsZeroPushDepth(t *testing.T) {
	m := NewMetrics()
	if got := m.pushQueueDepth(); got != 0 {
		t.Fatalf("pushQueueDepth = %d, want 0", got)
	}
	m.SetPushQueueDepthFunc(func() int64 { return -3 })
	if got := m.pushQueueDepth(); got != 0 {
		t.Fatalf("pushQueueDepth = %d, want 0", got)
	}
}

// TestMetricsHandler 验证 /metrics 仅允许 GET 并返回 Prometheus 文本内容类型。
func TestMetricsHandler(t *testing.T) {
	m := NewMetrics()
	m.AddWSConnection()
	h := m.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("content-type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "ws_connections_total 1") {
		t.Fatalf("metrics body = %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/metrics", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", rec.Code)
	}
	if rec.Header().Get("Allow") != http.MethodGet {
		t.Fatalf("Allow = %q", rec.Header().Get("Allow"))
	}
}

// TestMetricsConcurrent 验证并发累计不会丢失计数且可通过竞态检测。
func TestMetricsConcurrent(t *testing.T) {
	m := NewMetrics()
	const workers = 8
	const perWorker = 50
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				m.ObserveHTTP("GET", 200)
				m.AddTurnStarted()
				m.AddTurnCompleted()
				m.AddWSConnection()
				m.AddTelemetryBatch()
				var b strings.Builder
				m.WritePrometheus(&b)
			}
		}()
	}
	wg.Wait()
	if got := m.httpRequests[httpKey{method: "GET", status: 200}]; got != workers*perWorker {
		t.Fatalf("http count = %d, want %d", got, workers*perWorker)
	}
	if got := m.turnsStarted; got != workers*perWorker {
		t.Fatalf("turns started = %d, want %d", got, workers*perWorker)
	}
	if got := m.turnsCompleted; got != workers*perWorker {
		t.Fatalf("turns completed = %d, want %d", got, workers*perWorker)
	}
	if got := m.wsConnections; got != workers*perWorker {
		t.Fatalf("ws connections = %d, want %d", got, workers*perWorker)
	}
	if got := m.telemetryBatch; got != workers*perWorker {
		t.Fatalf("telemetry batches = %d, want %d", got, workers*perWorker)
	}
}
