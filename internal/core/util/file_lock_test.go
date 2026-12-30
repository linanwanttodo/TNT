// 文件锁/互斥量的 Go 版自检。
// 来源：core/util/fileLock.ts, core/util/fileMutex.ts
package util

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWithFileLockSyncHoldsReleasesAndReturnsValue(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "resource.lock")
	value, err := WithFileLockSync(lockPath, func() (int, error) {
		if _, statErr := os.Stat(lockPath); statErr != nil {
			t.Errorf("lock file missing inside critical section")
		}
		return 41, nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if value != 41 {
		t.Fatalf("value = %d, want 41", value)
	}
	if _, err := os.Stat(lockPath); err == nil {
		t.Fatal("lock file should be released")
	}
}

func TestWithFileMutexTimesOutAndCanRunOnTimeout(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "mutex.lock")
	if err := os.WriteFile(lockPath, []byte("1:held"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := WithFileMutexSync(lockPath, func() (int, error) { return 1, nil }, &FileMutexOptions{
		TimeoutMs: 20,
		StaleMs:   60_000,
		PollMs:    5,
	})
	if err == nil || !strings.Contains(err.Error(), "Timed out waiting for the file lock") {
		t.Fatalf("err = %v", err)
	}

	value, err := WithFileMutexSync(lockPath, func() (int, error) { return 7, nil }, &FileMutexOptions{
		TimeoutMs:    20,
		StaleMs:      60_000,
		PollMs:       5,
		RunOnTimeout: true,
	})
	if err != nil || value != 7 {
		t.Fatalf("runOnTimeout = (%d, %v), want (7, nil)", value, err)
	}
}

func TestWithFileMutexBreaksStaleLock(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "stale.lock")
	if err := os.WriteFile(lockPath, []byte("1:old"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(lockPath, old, old); err != nil {
		t.Fatal(err)
	}
	value, err := WithFileMutexSync(lockPath, func() (int, error) { return 9, nil }, &FileMutexOptions{
		TimeoutMs: 100,
		StaleMs:   10,
	})
	if err != nil || value != 9 {
		t.Fatalf("stale mutex = (%d, %v), want (9, nil)", value, err)
	}
}
