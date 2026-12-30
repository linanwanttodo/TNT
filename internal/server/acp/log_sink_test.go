// 文件说明：验证 ACP 日志接收器能够捕获子进程标准错误与启动退出生命周期事件。
package acp

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// TestLogSinkCapturesStderrAndLifecycle 启动一个立即退出并输出错误流的子进程，检查日志内容与级别。
func TestLogSinkCapturesStderrAndLifecycle(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	SetLogSink(func(level, line string) {
		mu.Lock()
		lines = append(lines, level+"|"+line)
		mu.Unlock()
	})
	defer SetLogSink(nil)

	if _, err := Start(Options{Command: "printf 'boot ok\\n' >&2; printf 'warning: slow\\n' >&2; exit 0"}); err != nil {
		t.Fatalf("start: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		joined := strings.Join(lines, "\n")
		mu.Unlock()
		if strings.Contains(joined, "warning: slow") && strings.Contains(joined, "exited code=0") {
			if !strings.Contains(joined, "warn|stderr: warning: slow") {
				t.Fatalf("warning level not classified: %q", joined)
			}
			if !strings.Contains(joined, "acp process started") {
				t.Fatalf("missing start lifecycle log: %q", joined)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for acp logs: %q", joined)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
