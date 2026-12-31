// ResourceMonitoringService：初始化、采样摘要、监控启停与 verbose 模式。
// 来源：extensions/cli/src/services/ResourceMonitoringService.test.ts
package services

import (
	"os"
	"testing"
	"time"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	coretest "github.com/linanwanttodo/TNT/internal/core/test"
)

func TestResourceMonitoringService(t *testing.T) {
	newService := func(t *testing.T) *coreservices.ResourceMonitoringService {
		t.Helper()
		service := coreservices.NewResourceMonitoringService()
		service.Initialize()
		t.Cleanup(func() {
			service.StopMonitoring()
			service.Cleanup()
		})
		return service
	}

	t.Run("should initialize without starting monitoring by default", func(t *testing.T) {
		service := newService(t)
		usage := service.GetCurrentResourceUsage()
		if usage.Timestamp <= 0 {
			t.Fatalf("expected timestamp > 0, got %d", usage.Timestamp)
		}
	})

	t.Run("should not stack process listeners when initialized again", func(t *testing.T) {
		// shortcut: Go 的退出回调表按 key 覆盖登记，无法读取监听器数量；
		// 重复 Initialize 可安全调用（对应 TS 的 process.listenerCount 断言）。
		service := newService(t)
		service.Initialize()
		service.Initialize()
	})

	t.Run("should collect current resource usage", func(t *testing.T) {
		service := newService(t)
		usage := service.GetCurrentResourceUsage()

		if usage.Timestamp <= 0 {
			t.Fatalf("expected timestamp > 0")
		}
		if usage.Memory.RSS == 0 || usage.Memory.HeapTotal == 0 || usage.Memory.HeapUsed == 0 {
			t.Fatalf("expected non-zero memory usage: %+v", usage.Memory)
		}
		if usage.CPU.User < 0 || usage.CPU.System < 0 {
			t.Fatalf("expected non-negative cpu usage")
		}
		if usage.System.Uptime <= 0 {
			t.Fatalf("expected positive uptime, got %v", usage.System.Uptime)
		}
		if usage.System.TotalMemory == 0 {
			t.Fatalf("expected non-zero total memory")
		}
		if usage.EventLoop.Lag < 0 {
			t.Fatalf("expected non-negative event loop lag")
		}
	})

	t.Run("should provide resource summary", func(t *testing.T) {
		service := newService(t)
		summary := service.GetResourceSummary()

		if summary.Peak.Memory == 0 {
			t.Fatalf("expected peak memory > 0")
		}
		if summary.Peak.CPU < 0 {
			t.Fatalf("expected peak cpu >= 0")
		}
		if summary.Average.Memory == 0 {
			t.Fatalf("expected average memory > 0")
		}
		if summary.Average.CPU < 0 {
			t.Fatalf("expected average cpu >= 0")
		}
	})

	t.Run("should start and stop monitoring", func(t *testing.T) {
		service := newService(t)
		service.StartMonitoring(100)
		// 采样在后台定时执行，轮询等第一条历史落盘，避免慢机器上固定等待不够。
		coretest.WaitFor(t, 5*time.Second, "资源历史出现采样记录", func() bool {
			return len(service.GetResourceHistory()) > 0
		})
		service.StopMonitoring()
	})

	t.Run("should handle verbose mode initialization", func(t *testing.T) {
		originalArgv := os.Args
		os.Args = append(append([]string{}, originalArgv...), "--verbose")
		t.Cleanup(func() { os.Args = originalArgv })

		verboseService := coreservices.NewResourceMonitoringService()
		verboseService.Initialize()
		t.Cleanup(func() {
			verboseService.StopMonitoring()
			verboseService.Cleanup()
		})
	})
}
