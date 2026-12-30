// 文件说明：服务端优雅退出流程，收到 SIGTERM 后停止接受新连接、排空进行中的回合、关闭存储并输出汇总日志。
package main

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/hub"
)

// shutdownTimeout 是排空进行中回合的最长等待时间，需小于 systemd 的 TimeoutStopSec=30。
const shutdownTimeout = 25 * time.Second

// cancelSettleTimeout 是超时后取消回合时等待运行协程清理状态的最长时间。
const cancelSettleTimeout = 2 * time.Second

// shuttingDown 标记服务端是否已进入优雅退出流程，置位后拒绝新的 WebSocket 升级。
var shuttingDown atomic.Bool

// shuttingDownNow 返回服务端是否正在关闭。
func shuttingDownNow() bool {
	return shuttingDown.Load()
}

// shutdownResult 记录一次优雅退出的统计结果，用于输出汇总日志与测试断言。
type shutdownResult struct {
	// Drained 表示所有进行中的回合是否在超时前自然结束。
	Drained bool
	// ActiveTurns 是开始关闭时仍在运行的回合数。
	ActiveTurns int
	// CancelledTurns 是因超时被强制取消的回合数。
	CancelledTurns int
	// ClosedConns 是关闭的 WebSocket 客户端连接数。
	ClosedConns int
	// StoreErr 是关闭存储时遇到的错误，nil 表示成功。
	StoreErr error
	// Duration 是整个退出流程的耗时。
	Duration time.Duration
}

// shutdownGracefully 执行优雅退出：拒绝新 WebSocket、停止 HTTP 监听、等待回合排空（超时则取消）、
// 关闭剩余客户端连接与存储，并返回汇总结果。extraStops 中注册的清理函数会在排空前依次执行。
func shutdownGracefully(srv *http.Server, h *hub.Hub, timeout time.Duration, logger *slog.Logger, extraStops ...func()) shutdownResult {
	started := time.Now()
	shuttingDown.Store(true)
	result := shutdownResult{
		ActiveTurns: h.ActiveTurns(),
	}
	logger.Info("graceful shutdown started",
		"active_turns", result.ActiveTurns, "timeout", timeout.String())

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// 先关闭 HTTP 监听与业务后台服务，停止接收新的 HTTP 请求和定时任务产生的回合。
	httpDone := make(chan error, 1)
	go func() { httpDone <- srv.Shutdown(ctx) }()
	for _, stop := range extraStops {
		if stop != nil {
			stop()
		}
	}

	// 等待进行中的回合自然结束，超时后强制取消。
	if err := h.WaitActiveTurns(ctx); err != nil {
		result.Drained = false
		result.CancelledTurns = h.CancelActiveTurns()
		logger.Warn("turn drain timeout, cancelling active turns", "cancelled", result.CancelledTurns)
		settleCtx, settleCancel := context.WithTimeout(context.Background(), cancelSettleTimeout)
		_ = h.WaitActiveTurns(settleCtx)
		settleCancel()
	} else {
		result.Drained = true
	}

	// 关闭仍保持连接的 WebSocket 客户端，避免进程被长连接阻塞。
	result.ClosedConns = h.CloseClients()

	// 等待 HTTP Shutdown 结束；超时则强制关闭剩余连接。
	select {
	case err := <-httpDone:
		if err != nil {
			_ = srv.Close()
		}
	case <-ctx.Done():
		_ = srv.Close()
		<-httpDone
	}

	// 关闭 Hub 与全局 SQLite 存储，确保数据落盘释放句柄。
	h.Close()
	result.StoreErr = closeStore()
	result.Duration = time.Since(started)
	logger.Info("graceful shutdown complete",
		"drained", result.Drained,
		"active_turns", result.ActiveTurns,
		"cancelled_turns", result.CancelledTurns,
		"closed_conns", result.ClosedConns,
		"store_error", result.StoreErr,
		"duration", result.Duration.String())
	return result
}
