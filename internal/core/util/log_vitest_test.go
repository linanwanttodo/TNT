// 会话日志测试：级别解析、传输器关闭超时、close 后不再重新打开日志文件。
// 来源：core/util/log.vitest.ts
package util

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestResolveLogLevel(t *testing.T) {
	t.Run("accepts every level the logger knows", func(t *testing.T) {
		if level, ok := ResolveLogLevel("debug"); !ok || level != "debug" {
			t.Errorf("ResolveLogLevel(debug) = %q, %v", level, ok)
		}
		if level, ok := ResolveLogLevel("info"); !ok || level != "info" {
			t.Errorf("ResolveLogLevel(info) = %q, %v", level, ok)
		}
	})

	t.Run("ignores case and surrounding space", func(t *testing.T) {
		if level, ok := ResolveLogLevel("  DEBUG "); !ok || level != "debug" {
			t.Errorf("ResolveLogLevel(  DEBUG ) = %q, %v", level, ok)
		}
	})

	t.Run("ignores a level it does not know", func(t *testing.T) {
		for _, value := range []string{"verbose", ""} {
			if level, ok := ResolveLogLevel(value); ok {
				t.Errorf("ResolveLogLevel(%q) = %q, want not accepted", value, level)
			}
		}
	})
}

func TestFlushTransports(t *testing.T) {
	t.Run("waits for a transport that reports done", func(t *testing.T) {
		var calls int32
		done := make(chan struct{})
		transport := ClosableTransport{Close: func(callback func()) {
			atomic.AddInt32(&calls, 1)
			callback()
		}}
		go func() {
			FlushTransports([]ClosableTransport{transport})
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("flush hung")
		}
		if atomic.LoadInt32(&calls) != 1 {
			t.Errorf("close calls = %d, want 1", calls)
		}
	})

	t.Run("resolves when a transport has nothing to close", func(t *testing.T) {
		FlushTransports([]ClosableTransport{{}})
	})

	t.Run("resolves when closing throws", func(t *testing.T) {
		FlushTransports([]ClosableTransport{{Close: func(func()) {
			panic("already closed")
		}}})
	})

	t.Run("gives up on a transport that never reports done", func(t *testing.T) {
		var calls int32
		start := time.Now()
		FlushTransports([]ClosableTransport{{Close: func(func()) {
			atomic.AddInt32(&calls, 1)
		}}}, 10)
		if atomic.LoadInt32(&calls) != 1 {
			t.Errorf("close calls = %d, want 1", calls)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Errorf("flush took %v, should give up after timeout", elapsed)
		}
	})
}

func TestCloseLogsLeavesNothingThatReopens(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)

	logger := NewSessionLogger()
	logger.Info("written while the transport is attached")
	logFile := filepath.Join(home, "logs", "tnt.log")
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(logFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the log file never appeared")
		}
		time.Sleep(20 * time.Millisecond)
	}

	logger.Close()
	if err := os.RemoveAll(home); err != nil {
		t.Fatal(err)
	}

	logger.Warn("written after the close")
	time.Sleep(250 * time.Millisecond)

	if _, err := os.Stat(filepath.Join(home, "logs")); err == nil {
		t.Error("logs directory was recreated after close")
	}
}
