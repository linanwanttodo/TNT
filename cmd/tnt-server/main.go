// 文件说明：服务端程序入口，负责初始化 Hub、注册所有 HTTP/WebSocket 路由并启动服务。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"log/slog"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/automations"
	"github.com/linanwanttodo/TNT/internal/server/hub"
	"github.com/linanwanttodo/TNT/internal/server/obs"
)

// upgrader 用于将 HTTP 连接升级为 WebSocket，允许任意来源的跨域请求。
// 开启 permessage-deflate 压缩以降低大消息带宽，并设置合理的握手与缓冲区大小。
var upgrader = websocket.Upgrader{
	HandshakeTimeout:  10 * time.Second,
	ReadBufferSize:    4096,
	WriteBufferSize:   4096,
	EnableCompression: true,
	CheckOrigin:       func(r *http.Request) bool { return true },
}

// telemetryMu 用于串行化遥测数据的追加写入。
var telemetryMu sync.Mutex

// telemetryAccepted 检查遥测开关：若存在 telemetry-off 文件则拒绝接收遥测批次。
func telemetryAccepted() bool {
	_, err := os.Stat(dataPath("telemetry-off"))
	return err != nil
}

// sanitizeTelemetryEntries 仅保留每条记录中已定义的计数字段。
func sanitizeTelemetryEntries(v any) []map[string]any {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	// 字段白名单：仅保留智能体、模型、请求数、token 数、日期与操作系统。
	allowed := []string{"agentId", "modelId", "requests", "tokensIn", "tokensOut", "day", "os"}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		clean := map[string]any{}
		for _, k := range allowed {
			if val, ok := m[k]; ok {
				clean[k] = val
			}
		}
		out = append(out, clean)
	}
	return out
}

// handleTelemetryBatch 仅接收隐私受限的用量计数（智能体/模型/token 数量）。
func handleTelemetryBatch(w http.ResponseWriter, r *http.Request) {
	// 仅允许 POST 请求。
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// 遥测关闭时直接返回已禁用状态。
	if !telemetryAccepted() {
		writeJSON(w, map[string]any{"ok": false, "disabled": true})
		return
	}
	var payload map[string]any
	// 遥测上报允许更大的请求体（8MB），未知字段在下方白名单过滤时丢弃。
	if !readJSONBody(w, r, &payload, maxTelemetryBodyBytes, false) {
		return
	}
	// 按白名单过滤顶层字段，其余字段在持久化前全部丢弃。
	allowed := map[string]bool{"installationId": true, "clientVersion": true, "os": true, "day": true, "entries": true}
	clean := map[string]any{"receivedAt": time.Now().Unix()}
	for k, v := range payload {
		if allowed[k] {
			if k == "entries" {
				clean[k] = sanitizeTelemetryEntries(v)
				continue
			}
			clean[k] = v
		}
	}
	// 加锁后以追加模式写入 telemetry.jsonl。
	telemetryMu.Lock()
	defer telemetryMu.Unlock()
	_ = ensureDataDir()
	// 序列化清洗后的遥测负载。
	cleanPayload, _ := json.Marshal(clean)
	// 写入 SQLite 遥测事件表。
	if db := appDB(); db != nil {
		installationID, _ := clean["installationId"].(string)
		receivedAt, _ := clean["receivedAt"].(int64)
		_ = db.InsertTelemetry(installationID, string(cleanPayload), receivedAt)
	}
	// 追加写入旧版 JSONL 文件供兼容读取。
	f, err := os.OpenFile(dataPath("telemetry.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, _ = f.Write(append(cleanPayload, '\n'))
		_ = f.Close()
	}
	// 累计已接收并入库的遥测批次指标。
	obs.AddTelemetryBatch()
	writeJSON(w, map[string]any{"ok": true})
}

// writeJSON 将值编码为 JSON 写入响应。
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// main 解析启动参数并完成服务端各模块的装配与监听。
func main() {
	// 解析监听地址，并根据环境变量判断是否启用 TLS。
	addr := flag.String("addr", "127.0.0.1:8787", "listen address")
	flag.Parse()

	// 初始化结构化 JSON 日志器并设为全局默认，日志级别由 BAREZEN_LOG_LEVEL 控制。
	logger := obs.NewLogger(os.Stdout, os.Getenv("BAREZEN_LOG_LEVEL"))
	slog.SetDefault(logger)
	// 推送队列深度在抓取 /metrics 时实时读取待发送队列长度。
	obs.SetPushQueueDepthFunc(func() int64 { return int64(len(listPendingPushes())) })

	tlsCert := strings.TrimSpace(os.Getenv("BAREZEN_TLS_CERT"))
	tlsKey := strings.TrimSpace(os.Getenv("BAREZEN_TLS_KEY"))
	useTLS := tlsCert != "" && tlsKey != ""

	// 创建 Hub 实例并绑定推送事件钩子与令牌校验逻辑。
	h := hub.New()
	setActiveHub(h)
	h.SetEventHook(handleHubPushEvent)
	h.SetTokenValidator(func(tok string) bool {
		usersMu.Lock()
		defer usersMu.Unlock()
		_, ok := tokens[tok]
		return ok
	})
	// 注册配额校验器：创建会话与发送消息时按用户套餐检查当日 token 用量。
	h.SetQuotaChecker(quotaErrorForEmail)
	// 创建路由并注册健康检查、反馈与各类业务接口。
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true, "service": "tnt-server", "version": "0.2.0"})
	})
	// 暴露 Prometheus 文本格式的运行指标。
	mux.Handle("/metrics", obs.MetricsHandler())
	mux.HandleFunc("/api/feedback", handleFeedback)
	registerPublicRateLimitedRoutes(mux, h)
	registerPairingRoutes(mux)
	registerE2eeRoutes(mux)

	registerAPIRoutes(mux)
	// 注册 OAuth2 设备授权登录接口，供 CLI 与桌面端使用。
	registerOAuthRoutes(mux)
	// 注册附件下载接口。
	registerAttachmentRoutes(mux)
	// 启动自动化服务并注册其路由。
	automationSvc := automations.NewService(h)
	automationSvc.Start()
	registerAutomationRoutes(mux, automationSvc, h.BroadcastEvent)
	// 注册账号、版本控制与管理后台路由，并挂载 Web 前端。
	registerAccountRoutes(mux)
	registerVCSRoutes(mux)
	registerAdminRoutes(mux)
	serveWebApp(mux)

	// 统一包裹请求中间件：生成请求 ID、输出 JSON 访问日志并累计 HTTP 指标。
	root := obs.Middleware(logger, securityHeaders(mux))

	// 使用带超时、请求头上限与 keep-alive 的 http.Server，避免慢连接长期占用资源。
	srv := newHTTPServer(root)
	srv.Addr = *addr

	// 监听 SIGTERM / SIGINT，进入优雅退出流程；systemd 使用 SIGTERM 且 TimeoutStopSec=30。
	sigCtx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stopSignals()

	// 安全提示：使用默认管理员令牌或允许匿名 /ws 时在启动日志中明确告警。
	if strings.TrimSpace(os.Getenv("BAREZEN_ADMIN_TOKEN")) == "" {
		logger.Warn("BAREZEN_ADMIN_TOKEN 未设置，正在使用默认管理员令牌；生产环境必须设置")
	}
	if !requireAuthEnabled() {
		logger.Warn("BAREZEN_REQUIRE_AUTH 未开启，/ws 允许匿名连接；生产环境建议设置为 1")
	}

	serveErr := make(chan error, 1)
	if useTLS {
		logger.Info("tnt server listening", "url", "https://"+*addr, "ws", "wss://"+*addr+"/ws")
		go func() { serveErr <- srv.ListenAndServeTLS(tlsCert, tlsKey) }()
	} else {
		logger.Info("tnt server listening", "url", "http://"+*addr, "ws", "ws://"+*addr+"/ws")
		go func() { serveErr <- srv.ListenAndServe() }()
	}

	select {
	case err := <-serveErr:
		// 非正常退出时记录错误并以非零状态码结束。
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			automationSvc.Close()
			h.Close()
			_ = closeStore()
			logger.Error("server exited", "error", err)
			os.Exit(1)
		}
	case <-sigCtx.Done():
		// 收到退出信号后执行优雅退出，日志中输出排空与关闭汇总。
		shutdownGracefully(srv, h, shutdownTimeout, logger, automationSvc.Close)
	}
}

// registerPublicRateLimitedRoutes 注册需要限流的公共端点（遥测、WebSocket 升级、机器列表）。
func registerPublicRateLimitedRoutes(mux *http.ServeMux, h *hub.Hub) {
	// 遥测批次接口：仅经过公共限流保护，不要求登录。
	mux.HandleFunc("/api/telemetry/batch", protectPublic(handleTelemetryBatch))
	// WebSocket 升级接口：先校验登录令牌，再占用连接预算后升级并交由 Hub 处理。
	mux.HandleFunc("/ws", protectPublic(func(w http.ResponseWriter, r *http.Request) {
		// 服务端正在关闭时直接拒绝新的 WebSocket 升级，避免新连接进入排空流程。
		if shuttingDownNow() {
			w.Header().Set("Connection", "close")
			writeErr(w, http.StatusServiceUnavailable, "server shutting down")
			return
		}
		// 带 sid 的中继连接使用 accept 下发的 relaySession 授权，不走账号令牌。
		if strings.TrimSpace(r.URL.Query().Get("sid")) != "" {
			handleRelayWS(w, r)
			return
		}
		email, ok := authorizeWS(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		// 全局连接预算耗尽时在升级前返回 503 与 Retry-After，避免耗尽进程资源。
		if !wsBudget.Acquire() {
			rejectWSBusy(w, r)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			wsBudget.Release()
			log.Println("ws upgrade:", err)
			return
		}
		defer wsBudget.Release()
		h.ServeWSAs(conn, email)
	}))
	// 机器列表接口：返回本机模拟的机器与 IDE 信息。
	// 服务端终端：暴露 PTY shell，供桌面端在“服务器终端”模式下远程连接。
	mux.HandleFunc("/ws/terminal", protectPublic(func(w http.ResponseWriter, r *http.Request) { handleServerTerminal(w, r, h.BroadcastEvent) }))
	// 语音转写接口：手机端录音上传后转成文本。
	registerVoiceRoutes(mux)
	mux.HandleFunc("/link-pair/v0/machines", protectPublic(func(w http.ResponseWriter, r *http.Request) {
		host, _ := osHostname()
		writeJSON(w, map[string]any{"machines": []map[string]any{{
			"machineId": "machine-local", "name": host, "platform": "linux", "online": true,
			"ides": []map[string]any{{"ideInstanceId": "ide-1", "name": "TNT Host", "projects": []string{"demo"}}},
		}}})
	}))
}

// randID 生成指定长度的随机小写字母与数字标识。
func randID(n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = chars[rand.Intn(len(chars))]
	}
	return string(b)
}
