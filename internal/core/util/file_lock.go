// 跨进程文件锁：围绕共享文件（settings、模型列表）的同步读改写。
// 锁是写有 pid + nonce 的 O_EXCL 文件；过期锁先改名移开再复查年龄，
// 避免按路径 unlink 时误删后继者刚建的新锁。
//
// 来源：core/util/fileLock.ts
package util

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

// FileLockOptions 是锁选项；0 表示使用默认值。
type FileLockOptions struct {
	TimeoutMs int
	StaleMs   int
}

const (
	defaultFileLockTimeoutMs = 5_000
	defaultFileLockStaleMs   = 30_000
)

// breakStaleLock 把过期锁改名移开，且绝不删除仍活跃的锁。
func breakStaleLock(lockPath string, staleMs int64) bool {
	info, err := os.Stat(lockPath)
	if err != nil {
		return false // 已被释放，调用方重试创建。
	}
	if time.Since(info.ModTime()).Milliseconds() <= staleMs {
		return false
	}
	parked := fmt.Sprintf("%s.stale.%d.%s", lockPath, os.Getpid(), uuid.NewString())
	if err := os.Rename(lockPath, parked); err != nil {
		return false
	}
	parkedNew := false
	if parkedInfo, err := os.Stat(parked); err == nil {
		parkedNew = time.Since(parkedInfo.ModTime()).Milliseconds() <= staleMs
	}
	if parkedNew {
		// stat 与 rename 之间被后继者抢到了锁：把移开的锁链回原名，保持互斥。
		_ = os.Link(parked, lockPath)
	}
	_ = os.Remove(parked)
	return true
}

func createLockFile(lockPath, token string) error {
	file, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	_, writeErr := file.WriteString(token)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func releaseLockFile(lockPath, token string) {
	if content, err := os.ReadFile(lockPath); err == nil && string(content) == token {
		_ = os.Remove(lockPath)
	}
}

// WithFileLockSync 在文件锁内同步执行 fn；超时返回错误。
func WithFileLockSync[T any](lockPath string, fn func() (T, error), options *FileLockOptions) (T, error) {
	timeoutMs := defaultFileLockTimeoutMs
	staleMs := defaultFileLockStaleMs
	if options != nil {
		if options.TimeoutMs > 0 {
			timeoutMs = options.TimeoutMs
		}
		if options.StaleMs > 0 {
			staleMs = options.StaleMs
		}
	}
	token := fmt.Sprintf("%d:%s", os.Getpid(), uuid.NewString())
	_ = os.MkdirAll(filepath.Dir(lockPath), 0o755)
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	for {
		err := createLockFile(lockPath, token)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			var zero T
			return zero, err
		}
		if breakStaleLock(lockPath, int64(staleMs)) {
			continue
		}
		if !time.Now().Before(deadline) {
			var zero T
			return zero, fmt.Errorf("Timed out waiting for the file lock (%s)", lockPath)
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer releaseLockFile(lockPath, token)
	return fn()
}
