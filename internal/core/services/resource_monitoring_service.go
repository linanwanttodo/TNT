// 资源监控服务：按固定间隔采集内存、CPU、系统与文件描述符指标并保留最近 300 条，
// 超过阈值时记录告警。Go 侧无 process.memoryUsage 等价物，采用 runtime 指标近似。
//
// 来源：core/services/ResourceMonitoringService.ts
package services

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// ResourceMemoryUsage 是内存指标。
type ResourceMemoryUsage struct {
	RSS          uint64 `json:"rss"`
	HeapTotal    uint64 `json:"heapTotal"`
	HeapUsed     uint64 `json:"heapUsed"`
	External     uint64 `json:"external"`
	ArrayBuffers uint64 `json:"arrayBuffers"`
}

// ResourceCPUUsage 是 CPU 指标。
type ResourceCPUUsage struct {
	User    float64  `json:"user"`
	System  float64  `json:"system"`
	Percent *float64 `json:"percent,omitempty"`
}

// ResourceSystemUsage 是系统指标。
type ResourceSystemUsage struct {
	LoadAverage []float64 `json:"loadAverage"`
	Uptime      float64   `json:"uptime"`
	FreeMemory  uint64    `json:"freeMemory"`
	TotalMemory uint64    `json:"totalMemory"`
}

// ResourceEventLoopUsage 是事件循环/调度滞后指标。
type ResourceEventLoopUsage struct {
	Lag float64 `json:"lag"`
}

// ResourceUsage 是一次采样。
type ResourceUsage struct {
	Timestamp       int64                  `json:"timestamp"`
	Memory          ResourceMemoryUsage    `json:"memory"`
	CPU             ResourceCPUUsage       `json:"cpu"`
	System          ResourceSystemUsage    `json:"system"`
	EventLoop       ResourceEventLoopUsage `json:"eventLoop"`
	FileDescriptors *int                   `json:"fileDescriptors,omitempty"`
}

// ResourceMonitoringState 是监控状态。
type ResourceMonitoringState struct {
	IsMonitoring    bool            `json:"isMonitoring"`
	ResourceHistory []ResourceUsage `json:"resourceHistory"`
}

// ResourceSummary 是汇总结果。
type ResourceSummary struct {
	Current ResourceUsage `json:"current"`
	Peak    struct {
		Memory uint64  `json:"memory"`
		CPU    float64 `json:"cpu"`
	} `json:"peak"`
	Average struct {
		Memory float64 `json:"memory"`
		CPU    float64 `json:"cpu"`
	} `json:"average"`
}

// monitorProcessStart 在包初始化时记下进程起点，避免同一次时钟跳动内
// 构造服务后立刻采样得到 0 秒 uptime。
var monitorProcessStart = time.Now()

// ResourceMonitoringService 采集资源使用。
type ResourceMonitoringService struct {
	mu                sync.Mutex
	isMonitoring      bool
	stopCh            chan struct{}
	intervalMs        int
	resourceHistory   []ResourceUsage
	maxHistorySize    int
	lastCpuUser       float64
	lastCpuSystem     float64
	lastTimestamp     int64
	lastFdCheckTime   int64
	fdCheckIntervalMs int64
	cacheFileCount    *int
	processStart      time.Time
}

// NewResourceMonitoringService 创建资源监控服务。
func NewResourceMonitoringService() *ResourceMonitoringService {
	now := time.Now().UnixMilli()
	return &ResourceMonitoringService{
		intervalMs:        1000,
		resourceHistory:   []ResourceUsage{},
		maxHistorySize:    300,
		lastTimestamp:     now,
		lastFdCheckTime:   now,
		fdCheckIntervalMs: 5000,
		processStart:      monitorProcessStart,
	}
}

// Initialize 在 verbose 模式下启动监控并注册退出回调。
func (s *ResourceMonitoringService) Initialize() {
	for _, arg := range os.Args {
		if arg == "--verbose" {
			s.StartMonitoring(1000)
			break
		}
	}
	utils.RegisterShutdownCallback("resource-monitoring", func() {
		s.Cleanup()
	})
}

// Cleanup 停止监控。
func (s *ResourceMonitoringService) Cleanup() {
	s.StopMonitoring()
}

// StartMonitoring 启动周期采集。
func (s *ResourceMonitoringService) StartMonitoring(intervalMs int) {
	s.mu.Lock()
	if s.isMonitoring {
		s.mu.Unlock()
		return
	}
	if intervalMs <= 0 {
		intervalMs = 1000
	}
	s.intervalMs = intervalMs
	s.isMonitoring = true
	s.lastTimestamp = time.Now().UnixMilli()
	s.lastFdCheckTime = s.lastTimestamp
	stop := make(chan struct{})
	s.stopCh = stop
	s.mu.Unlock()
	s.updateFileDescriptorCount()
	util.GetLogger().Debug("Resource monitoring started", map[string]any{"intervalMs": intervalMs})
	go func() {
		ticker := time.NewTicker(time.Duration(intervalMs) * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				s.collectResourceUsage()
			}
		}
	}()
}

// StopMonitoring 停止周期采集。
func (s *ResourceMonitoringService) StopMonitoring() {
	s.mu.Lock()
	if !s.isMonitoring {
		s.mu.Unlock()
		return
	}
	s.isMonitoring = false
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
	s.mu.Unlock()
	util.GetLogger().Debug("Resource monitoring stopped")
}

// GetCurrentResourceUsage 返回当前采样。
func (s *ResourceMonitoringService) GetCurrentResourceUsage() ResourceUsage {
	now := time.Now().UnixMilli()
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	s.mu.Lock()
	timeDiff := now - s.lastTimestamp
	cpuPercent := 0.0
	if timeDiff > 0 {
		totalDiff := (s.lastCpuUser + s.lastCpuSystem)
		cpuPercent = (totalDiff / float64(timeDiff*1000)) * 100
	}
	cachedFD := s.cacheFileCount
	s.mu.Unlock()
	if cpuPercent > 100 {
		cpuPercent = 100
	}
	percent := cpuPercent
	usage := ResourceUsage{
		Timestamp: now,
		Memory: ResourceMemoryUsage{
			RSS:          memStats.Sys,
			HeapTotal:    memStats.HeapSys,
			HeapUsed:     memStats.HeapAlloc,
			External:     memStats.StackSys,
			ArrayBuffers: memStats.StackInuse,
		},
		CPU: ResourceCPUUsage{User: s.lastCpuUser, System: s.lastCpuSystem, Percent: &percent},
		System: ResourceSystemUsage{
			LoadAverage: s.getLoadAverage(),
			Uptime:      s.getProcessUptime(),
			FreeMemory:  s.getFreeMemory(),
			TotalMemory: s.getTotalMemory(),
		},
		EventLoop: ResourceEventLoopUsage{Lag: s.measureEventLoopLag()},
	}
	if cachedFD != nil {
		value := *cachedFD
		usage.FileDescriptors = &value
	}
	return usage
}

// GetResourceHistory 返回采样历史副本。
func (s *ResourceMonitoringService) GetResourceHistory() []ResourceUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ResourceUsage{}, s.resourceHistory...)
}

// GetResourceSummary 返回当前、峰值与平均指标。
func (s *ResourceMonitoringService) GetResourceSummary() ResourceSummary {
	current := s.GetCurrentResourceUsage()
	history := s.GetResourceHistory()
	summary := ResourceSummary{Current: current}
	currentCPU := 0.0
	if current.CPU.Percent != nil {
		currentCPU = *current.CPU.Percent
	}
	if len(history) == 0 {
		summary.Peak.Memory = current.Memory.RSS
		summary.Peak.CPU = currentCPU
		summary.Average.Memory = float64(current.Memory.RSS)
		summary.Average.CPU = currentCPU
		return summary
	}
	var peakMemory uint64
	var peakCPU float64
	var sumMemory, sumCPU float64
	for _, entry := range history {
		if entry.Memory.RSS > peakMemory {
			peakMemory = entry.Memory.RSS
		}
		cpu := 0.0
		if entry.CPU.Percent != nil {
			cpu = *entry.CPU.Percent
		}
		if cpu > peakCPU {
			peakCPU = cpu
		}
		sumMemory += float64(entry.Memory.RSS)
		sumCPU += cpu
	}
	if current.Memory.RSS > peakMemory {
		peakMemory = current.Memory.RSS
	}
	if currentCPU > peakCPU {
		peakCPU = currentCPU
	}
	summary.Peak.Memory = peakMemory
	summary.Peak.CPU = peakCPU
	summary.Average.Memory = sumMemory / float64(len(history))
	summary.Average.CPU = sumCPU / float64(len(history))
	return summary
}

func (s *ResourceMonitoringService) collectResourceUsage() {
	usage := s.GetCurrentResourceUsage()
	s.mu.Lock()
	s.lastCpuUser = 0
	s.lastCpuSystem = 0
	s.lastTimestamp = usage.Timestamp
	s.resourceHistory = append(s.resourceHistory, usage)
	if len(s.resourceHistory) > s.maxHistorySize {
		s.resourceHistory = s.resourceHistory[len(s.resourceHistory)-s.maxHistorySize:]
	}
	now := time.Now().UnixMilli()
	shouldUpdateFD := now-s.lastFdCheckTime >= s.fdCheckIntervalMs
	if shouldUpdateFD {
		s.lastFdCheckTime = now
	}
	s.mu.Unlock()
	if shouldUpdateFD {
		s.updateFileDescriptorCount()
	}
	s.checkResourceThresholds(usage)
}

func (s *ResourceMonitoringService) checkResourceThresholds(usage ResourceUsage) {
	memoryUsageMB := float64(usage.Memory.RSS) / 1024 / 1024
	cpuPercent := 0.0
	if usage.CPU.Percent != nil {
		cpuPercent = *usage.CPU.Percent
	}
	if memoryUsageMB > 500 {
		util.GetLogger().Warn("High memory usage detected", map[string]any{"memoryMB": int(memoryUsageMB + 0.5), "threshold": 500})
	}
	if cpuPercent > 80 {
		util.GetLogger().Warn("High CPU usage detected", map[string]any{"cpuPercent": int(cpuPercent + 0.5), "threshold": 80})
	}
	if usage.EventLoop.Lag > 100 {
		util.GetLogger().Warn("High event loop lag detected", map[string]any{"lagMs": int(usage.EventLoop.Lag + 0.5), "threshold": 100})
	}
}

func (s *ResourceMonitoringService) updateFileDescriptorCount() {
	count := s.getFileDescriptorCount()
	if count != nil {
		s.mu.Lock()
		s.cacheFileCount = count
		s.mu.Unlock()
	}
}

func (s *ResourceMonitoringService) getFileDescriptorCount() *int {
	if runtime.GOOS == "windows" {
		return nil
	}
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return nil
	}
	count := len(entries)
	return &count
}

func (s *ResourceMonitoringService) getLoadAverage() []float64 {
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) >= 3 {
			values := make([]float64, 3)
			for index := 0; index < 3; index++ {
				parsed, parseErr := strconv.ParseFloat(fields[index], 64)
				if parseErr == nil {
					values[index] = parsed
				}
			}
			return values
		}
	}
	return []float64{0, 0, 0}
}

func (s *ResourceMonitoringService) getProcessUptime() float64 {
	if s.processStart.IsZero() {
		return 0
	}
	return time.Since(s.processStart).Seconds()
}

func (s *ResourceMonitoringService) getFreeMemory() uint64 { return 0 }

func (s *ResourceMonitoringService) getTotalMemory() uint64 {
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	if memStats.Sys == 0 {
		return 1024 * 1024 * 1024
	}
	return memStats.Sys
}

func (s *ResourceMonitoringService) measureEventLoopLag() float64 {
	loadAvg := s.getLoadAverage()
	if len(loadAvg) > 0 && loadAvg[0] > 0 {
		lag := loadAvg[0] * 10
		if lag > 200 {
			lag = 200
		}
		return lag
	}
	return 0
}
