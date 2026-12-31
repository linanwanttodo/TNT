// 文件说明：实现基于令牌桶的按 IP 限流器及其 HTTP 中间件，保护公共端点。
package main

import (
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 默认每个 IP 每分钟允许的请求数，可通过 BAREZEN_RATE_LIMIT 覆盖。
const defaultRateLimitPerMinute = 300

// rateBucket 记录某个 IP 当前的令牌数与上次补充时间。
type rateBucket struct {
	tokens float64
	last   time.Time
}

// rateLimiter 是基于令牌桶的按 IP 限流器。
type rateLimiter struct {
	mu      sync.Mutex
	rate    float64 // 每秒补充的令牌数
	burst   float64 // 桶容量
	buckets map[string]*rateBucket
	now     func() time.Time
}

// newRateLimiter 根据每分钟请求数与突发容量创建限流器。
func newRateLimiter(perMinute float64, burst int) *rateLimiter {
	if perMinute <= 0 || math.IsNaN(perMinute) || math.IsInf(perMinute, 0) {
		perMinute = defaultRateLimitPerMinute
	}
	if burst <= 0 {
		burst = int(math.Ceil(perMinute / 6))
	}
	if burst < 1 {
		burst = 1
	}
	return &rateLimiter{
		rate:    perMinute / 60,
		burst:   float64(burst),
		buckets: map[string]*rateBucket{},
		now:     time.Now,
	}
}

// rateLimitPerMinuteFromEnv 读取环境变量 BAREZEN_RATE_LIMIT（每分钟请求数）。
func rateLimitPerMinuteFromEnv() float64 {
	raw := strings.TrimSpace(os.Getenv("BAREZEN_RATE_LIMIT"))
	if raw == "" {
		return defaultRateLimitPerMinute
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return defaultRateLimitPerMinute
	}
	return v
}

// rateLimitBurstFromEnv 读取可选的令牌桶容量覆盖值 BAREZEN_RATE_LIMIT_BURST。
// 压测高并发 WebSocket 握手时可通过该变量提高突发容量，避免被默认的 60 上限拦截。
func rateLimitBurstFromEnv() (int, bool) {
	raw := strings.TrimSpace(os.Getenv("BAREZEN_RATE_LIMIT_BURST"))
	if raw == "" {
		return 0, false
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 {
		return 0, false
	}
	return v, true
}

// newRateLimiterFromEnv 使用环境变量配置构造限流器，非法值回退到默认配置。
func newRateLimiterFromEnv() *rateLimiter {
	perMinute := rateLimitPerMinuteFromEnv()
	burst := int(math.Ceil(perMinute / 6))
	if burst < 1 {
		burst = 1
	}
	if burst > 60 {
		burst = 60
	}
	// 显式配置的突发容量优先级最高，用于压测或高并发部署。
	if v, ok := rateLimitBurstFromEnv(); ok {
		burst = v
	}
	return newRateLimiter(perMinute, burst)
}

// allow 尝试为 key 消耗一个令牌，失败时返回建议的重试等待时间。
func (l *rateLimiter) allow(key string) (bool, time.Duration) {
	now := time.Now()
	if l.now != nil {
		now = l.now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[key]
	if b == nil {
		b = &rateBucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = math.Min(l.burst, b.tokens+elapsed*l.rate)
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	need := (1 - b.tokens) / l.rate
	if need < 0 {
		need = 0
	}
	return false, time.Duration(need * float64(time.Second))
}

// clientIP 从请求中提取客户端 IP，仅信任 TCP 连接的远端地址。
func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	if ip := strings.TrimSpace(r.RemoteAddr); ip != "" {
		return ip
	}
	return "unknown"
}

// handleRateLimited 对请求做限流，超限时返回 429 与 Retry-After。
func handleRateLimited(l *rateLimiter, next http.HandlerFunc, w http.ResponseWriter, r *http.Request) {
	ok, wait := l.allow(clientIP(r))
	if !ok {
		secs := int(math.Ceil(wait.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeErr(w, http.StatusTooManyRequests, "请求过于频繁，请稍后再试")
		return
	}
	next(w, r)
}

// rateLimitMiddleware 返回一个受指定限流器保护的处理函数。
func rateLimitMiddleware(l *rateLimiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		handleRateLimited(l, next, w, r)
	}
}

// publicLimiter 是公共端点共用的限流器，测试可替换。
var publicLimiter = newRateLimiterFromEnv()

// authLimiter 是账号相关端点（登录、注册、重置、管理员登录）的独立严格限流器。
// 默认每分钟 20 次、突发 10 次，防止撞库与口令爆破。
var authLimiter = newRateLimiter(20, 10)

// protectAuth 使用严格限流器包装账号相关处理器：先经过公共限流，再经过账号严格限流。
func protectAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		handleRateLimited(publicLimiter, func(w http.ResponseWriter, r *http.Request) {
			handleRateLimited(authLimiter, next, w, r)
		}, w, r)
	}
}

// protectPublic 使用全局公共限流器包装处理函数（运行时读取 publicLimiter，便于测试替换）。
func protectPublic(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		handleRateLimited(publicLimiter, next, w, r)
	}
}

// resetPublicLimiter 仅供测试在替换限流器后恢复。
func resetPublicLimiter(l *rateLimiter) func() {
	old := publicLimiter
	publicLimiter = l
	return func() { publicLimiter = old }
}

// resetAuthLimiter 仅供测试在替换账号限流器后恢复。
func resetAuthLimiter(l *rateLimiter) func() {
	old := authLimiter
	authLimiter = l
	return func() { authLimiter = old }
}
