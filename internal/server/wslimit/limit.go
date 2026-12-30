// 文件说明：进程级 WebSocket 连接预算控制，防止连接数无限增长导致内存与文件句柄耗尽。
package wslimit

import (
	"os"
	"strconv"
	"strings"
	"sync/atomic"
)

// EnvMaxConnections 是设置全局 WebSocket 连接上限的环境变量名。
const EnvMaxConnections = "BAREZEN_MAX_WS_CONNS"

// DefaultMaxConnections 是未配置环境变量时的默认连接上限。
const DefaultMaxConnections = 4096

// Budget 是并发安全的全局连接预算，达到上限后拒绝新连接。
type Budget struct {
	limit int
	inUse atomic.Int64
}

// New 创建指定上限的连接预算；非法值回退到默认上限。
func New(limit int) *Budget {
	if limit <= 0 {
		limit = DefaultMaxConnections
	}
	return &Budget{limit: limit}
}

// NewFromEnv 读取 BAREZEN_MAX_WS_CONNS 构造预算，缺失或非法时使用默认上限。
func NewFromEnv() *Budget {
	return New(MaxFromEnv())
}

// MaxFromEnv 解析环境变量中的连接上限，缺失或非法时返回默认值。
func MaxFromEnv() int {
	raw := strings.TrimSpace(os.Getenv(EnvMaxConnections))
	if raw == "" {
		return DefaultMaxConnections
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return DefaultMaxConnections
	}
	return v
}

// Acquire 尝试占用一个连接名额，预算已满时返回 false。
func (b *Budget) Acquire() bool {
	for {
		cur := b.inUse.Load()
		if cur >= int64(b.limit) {
			return false
		}
		if b.inUse.CompareAndSwap(cur, cur+1) {
			return true
		}
	}
}

// Release 归还一个连接名额，重复归还时不会低于零。
func (b *Budget) Release() {
	for {
		cur := b.inUse.Load()
		if cur <= 0 {
			return
		}
		if b.inUse.CompareAndSwap(cur, cur-1) {
			return
		}
	}
}

// InUse 返回当前已占用的连接数。
func (b *Budget) InUse() int { return int(b.inUse.Load()) }

// Limit 返回连接上限。
func (b *Budget) Limit() int { return b.limit }
