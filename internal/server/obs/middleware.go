// 文件说明：提供 HTTP 请求中间件，负责生成/透传请求 ID、记录结构化访问日志并累计 HTTP 指标。
package obs

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

// requestIDKey 是请求 ID 在 context 中的私有键类型，避免与其它包冲突。
type requestIDKey struct{}

// RequestIDHeader 是请求 ID 使用的 HTTP 头名称。
const RequestIDHeader = "X-Request-ID"

// WithRequestID 将请求 ID 写入 context。
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestIDFromContext 从 context 中读取请求 ID，不存在时返回空字符串。
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// RequestID 返回当前请求携带（或由中间件生成）的请求 ID。
func RequestID(r *http.Request) string {
	if r == nil {
		return ""
	}
	return RequestIDFromContext(r.Context())
}

// newRequestID 生成 32 位十六进制随机请求 ID。
func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// 极端情况下随机源不可用时退化为时间戳，保证请求 ID 仍非空。
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// statusWriter 包装 ResponseWriter 以捕获响应状态码，并保留 Hijack/Flush 能力供 WebSocket 与流式响应使用。
type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

// WriteHeader 记录首次写入的状态码后转发。
func (w *statusWriter) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.status = code
	w.wrote = true
	w.ResponseWriter.WriteHeader(code)
}

// Write 在未显式调用 WriteHeader 时按默认 200 记录状态码。
func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.status = http.StatusOK
		w.wrote = true
	}
	return w.ResponseWriter.Write(b)
}

// Flush 透传到底层 ResponseWriter（若支持）。
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack 透传到底层 ResponseWriter（若支持），并将状态码视为 101 Switching Protocols 供 WebSocket 日志使用。
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("obs: underlying ResponseWriter does not support hijacking")
	}
	if !w.wrote {
		w.wrote = true
		w.status = http.StatusSwitchingProtocols
	}
	return hj.Hijack()
}

// Unwrap 暴露底层 ResponseWriter，兼容 http.ResponseController。
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Middleware 为默认指标集合包装 HTTP 处理器。
func Middleware(logger *slog.Logger, next http.Handler) http.Handler {
	return Default.Middleware(logger, next)
}

// Middleware 返回带请求日志与指标统计的处理器包装：
// 读取或生成 X-Request-ID 并写入响应头与 context，响应完成后记录方法、路径、状态码、耗时与请求 ID。
func (m *Metrics) Middleware(logger *slog.Logger, next http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		// 优先复用调用方传入的请求 ID，缺失或为空时生成新的随机 ID。
		reqID := strings.TrimSpace(r.Header.Get(RequestIDHeader))
		if reqID == "" {
			reqID = newRequestID()
		}
		w.Header().Set(RequestIDHeader, reqID)
		r = r.WithContext(WithRequestID(r.Context(), reqID))

		rec := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(rec, r)

		status := rec.status
		if !rec.wrote {
			status = http.StatusOK
		}
		m.ObserveHTTP(r.Method, status)
		// 记录访问日志：耗时以毫秒为单位的浮点数输出，便于日志系统聚合。
		logger.InfoContext(r.Context(), "http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", status,
			"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
			"request_id", reqID,
		)
	})
}
