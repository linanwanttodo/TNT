// 文件说明：服务端 HTTP/WebSocket 容量调优参数，包含 HTTP 超时、请求头上限、全局连接预算与过载时的优雅拒绝。
package main

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/wslimit"
)

const (
	// httpReadHeaderTimeout 限制读取请求头的最长时间，缓解 Slowloris 类慢速攻击。
	httpReadHeaderTimeout = 10 * time.Second
	// httpReadTimeout 限制读取完整请求（含请求体）的最长时间。
	httpReadTimeout = 120 * time.Second
	// httpWriteTimeout 限制写出响应（含大附件下载）的最长时间。
	httpWriteTimeout = 120 * time.Second
	// httpIdleTimeout 是 keep-alive 空闲连接的保留时间，超时后关闭以释放句柄。
	httpIdleTimeout = 120 * time.Second
	// httpMaxHeaderBytes 限制请求头总字节数，防止超大请求头占用内存。
	httpMaxHeaderBytes = 1 << 20
	// wsRetryAfterSeconds 是连接预算耗尽时建议客户端重试的等待秒数。
	wsRetryAfterSeconds = 5
)

// wsBudget 是服务端全局 WebSocket 连接预算，测试可替换以验证过载拒绝。
var wsBudget = wslimit.NewFromEnv()

// newHTTPServer 创建带合理超时与请求头上限的 HTTP 服务实例，并显式启用 keep-alive。
func newHTTPServer(handler http.Handler) *http.Server {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
		MaxHeaderBytes:    httpMaxHeaderBytes,
	}
	// 启用 HTTP keep-alive，配合 IdleTimeout 复用连接，减少重复握手开销。
	srv.SetKeepAlivesEnabled(true)
	return srv
}

// rejectWSBusy 在连接预算耗尽时返回 503 与 Retry-After，优雅拒绝新的 WebSocket 连接。
func rejectWSBusy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Retry-After", strconv.Itoa(wsRetryAfterSeconds))
	w.Header().Set("Connection", "close")
	slog.Warn("ws rejected: connection budget exhausted",
		"limit", wsBudget.Limit(), "in_use", wsBudget.InUse(), "remote", clientIP(r))
	writeErr(w, http.StatusServiceUnavailable, "too many concurrent connections, retry later")
}
