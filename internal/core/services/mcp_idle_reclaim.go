// MCP 空闲回收：连接空闲超过窗口后释放进程，但保留已发布的工具列表。
//
// 来源：core/services/mcpIdleReclaim.ts
package services

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultMCPIdleTimeoutMs = 300_000
	idleSweepIntervalMs     = 30_000
	minSweepIntervalMs      = 25
)

// ReclaimableConnection 是扫描空闲连接需要的结构字段。
type ReclaimableConnection struct {
	Status     MCPServerStatus
	InFlight   int
	LastUsedAt int64
	Reclaiming bool
	Client     any
}

// IdleTimeoutMs 返回回收窗口（TNT_MCP_IDLE_TIMEOUT_MS，0 或负值关闭回收）。
func IdleTimeoutMs() int {
	raw := os.Getenv("TNT_MCP_IDLE_TIMEOUT_MS")
	if strings.TrimSpace(raw) == "" {
		return defaultMCPIdleTimeoutMs
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return defaultMCPIdleTimeoutMs
	}
	return int(parsed)
}

// SweepIntervalMs 返回扫描间隔：短窗口检查得更勤，且不超过窗口本身。
func SweepIntervalMs(idleMs int) int {
	value := idleMs / 2
	if value < minSweepIntervalMs {
		value = minSweepIntervalMs
	}
	if value > idleSweepIntervalMs {
		value = idleSweepIntervalMs
	}
	return value
}

// IdleReclaimer 管理空闲回收定时器。
type IdleReclaimer struct {
	connections func() []*ReclaimableConnection
	release     func(*ReclaimableConnection) error
	mu          sync.Mutex
	stopCh      chan struct{}
	running     bool
}

// NewIdleReclaimer 创建回收器。
func NewIdleReclaimer(connections func() []*ReclaimableConnection, release func(*ReclaimableConnection) error) *IdleReclaimer {
	return &IdleReclaimer{connections: connections, release: release}
}

// Start 为每个新连接安全调用；只有第一个启动定时器。
func (r *IdleReclaimer) Start() {
	idleMs := IdleTimeoutMs()
	if idleMs <= 0 {
		return
	}
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return
	}
	r.running = true
	stop := make(chan struct{})
	r.stopCh = stop
	r.mu.Unlock()

	interval := time.Duration(SweepIntervalMs(idleMs)) * time.Millisecond
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				_ = r.Sweep()
			}
		}
	}()
}

// Stop 停止定时器。
func (r *IdleReclaimer) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.running {
		return
	}
	r.running = false
	if r.stopCh != nil {
		close(r.stopCh)
		r.stopCh = nil
	}
}

// Sweep 执行一轮空闲扫描；释放前先标记 reclaiming，避免重复释放同一连接。
func (r *IdleReclaimer) Sweep() error {
	idleMs := IdleTimeoutMs()
	if idleMs <= 0 {
		r.Stop()
		return nil
	}
	now := time.Now().UnixMilli()
	connections := r.connections()
	reclaimable := []*ReclaimableConnection{}
	for _, connection := range connections {
		if connection.Status == MCPServerStatusConnected &&
			!connection.Reclaiming &&
			connection.InFlight == 0 &&
			now-connection.LastUsedAt >= int64(idleMs) {
			reclaimable = append(reclaimable, connection)
		}
	}
	if len(reclaimable) == 0 {
		if len(connections) > 0 {
			allClosed := true
			for _, connection := range connections {
				if connection.Client != nil {
					allClosed = false
					break
				}
			}
			if allClosed {
				r.Stop()
			}
		}
		return nil
	}
	var wg sync.WaitGroup
	for _, connection := range reclaimable {
		connection.Reclaiming = true
		wg.Add(1)
		go func(target *ReclaimableConnection) {
			defer wg.Done()
			defer func() { target.Reclaiming = false }()
			_ = r.release(target)
		}(connection)
	}
	wg.Wait()
	return nil
}
