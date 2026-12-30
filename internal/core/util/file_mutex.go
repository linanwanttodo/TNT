// 跨进程文件互斥量：O_EXCL 锁文件 + 过期锁改名复查，支持同步/异步等待。
//
// 来源：core/util/fileMutex.ts
package util

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/google/uuid"
)

// FileMutexOptions 是互斥量选项；0 值使用默认值。
type FileMutexOptions struct {
	TimeoutMs    int
	StaleMs      int
	PollMs       int
	RunOnTimeout bool
}

const (
	defaultFileMutexTimeoutMs = 5_000
	defaultFileMutexStaleMs   = 30_000
	defaultFileMutexPollMs    = 10
)

func isLockHeld(err error) bool {
	if errors.Is(err, fs.ErrExist) {
		return true
	}
	if runtime.GOOS == "windows" && (errors.Is(err, fs.ErrPermission) || os.IsPermission(err)) {
		return true
	}
	return false
}

// BreakStaleLockFile 把过期锁改名移开，返回是否真的移开了一个有效的新锁之外的锁。
func BreakStaleLockFile(lockPath string, staleMs int64) bool {
	info, err := os.Stat(lockPath)
	if err != nil {
		return false
	}
	if time.Since(info.ModTime()).Milliseconds() <= staleMs {
		return false
	}
	parked := fmt.Sprintf("%s.stale.%d.%s", lockPath, os.Getpid(), uuid.NewString())
	if err := os.Rename(lockPath, parked); err != nil {
		return false
	}
	parkedFresh := false
	if parkedInfo, err := os.Stat(parked); err == nil {
		parkedFresh = time.Since(parkedInfo.ModTime()).Milliseconds() <= staleMs
	}
	if parkedFresh {
		// 被移开的是新锁：链回原名，避免两个写者同时进入临界区。
		_ = os.Link(parked, lockPath)
	}
	_ = os.Remove(parked)
	return !parkedFresh
}

func resolveMutexOptions(options *FileMutexOptions) (timeoutMs, staleMs, pollMs int, runOnTimeout bool) {
	timeoutMs = defaultFileMutexTimeoutMs
	staleMs = defaultFileMutexStaleMs
	pollMs = defaultFileMutexPollMs
	if options != nil {
		if options.TimeoutMs > 0 {
			timeoutMs = options.TimeoutMs
		}
		if options.StaleMs > 0 {
			staleMs = options.StaleMs
		}
		if options.PollMs > 0 {
			pollMs = options.PollMs
		}
		runOnTimeout = options.RunOnTimeout
	}
	return
}

// WithFileMutexSync 在文件互斥量内同步执行 fn。
func WithFileMutexSync[T any](lockPath string, fn func() (T, error), options *FileMutexOptions) (T, error) {
	timeoutMs, staleMs, pollMs, runOnTimeout := resolveMutexOptions(options)
	_ = os.MkdirAll(filepath.Dir(lockPath), 0o755)
	token := fmt.Sprintf("%d:%s", os.Getpid(), uuid.NewString())
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	acquired := false
	for {
		err := createLockFile(lockPath, token)
		if err == nil {
			acquired = true
			break
		}
		if !isLockHeld(err) {
			var zero T
			return zero, err
		}
		if BreakStaleLockFile(lockPath, int64(staleMs)) {
			continue
		}
		if !time.Now().Before(deadline) {
			if runOnTimeout {
				break
			}
			var zero T
			return zero, fmt.Errorf("Timed out waiting for the file lock (%s)", lockPath)
		}
		time.Sleep(time.Duration(pollMs) * time.Millisecond)
	}
	defer func() {
		if acquired {
			releaseLockFile(lockPath, token)
		}
	}()
	return fn()
}

// WithFileMutexAsync 异步等待文件互斥量；ctx 取消时中止等待。
func WithFileMutexAsync[T any](ctx context.Context, lockPath string, fn func() (T, error), options *FileMutexOptions) (T, error) {
	timeoutMs, staleMs, pollMs, runOnTimeout := resolveMutexOptions(options)
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		var zero T
		return zero, err
	}
	token := fmt.Sprintf("%d:%s", os.Getpid(), uuid.NewString())
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	acquired := false
	for {
		err := createLockFile(lockPath, token)
		if err == nil {
			acquired = true
			break
		}
		if !isLockHeld(err) {
			var zero T
			return zero, err
		}
		if BreakStaleLockFile(lockPath, int64(staleMs)) {
			continue
		}
		if !time.Now().Before(deadline) {
			if runOnTimeout {
				break
			}
			var zero T
			return zero, fmt.Errorf("Timed out waiting for the file lock (%s)", lockPath)
		}
		select {
		case <-ctx.Done():
			var zero T
			return zero, ctx.Err()
		case <-time.After(time.Duration(pollMs) * time.Millisecond):
		}
	}
	defer func() {
		if acquired {
			releaseLockFile(lockPath, token)
		}
	}()
	return fn()
}
