// 权限写入锁：第二个写者必须等第一个释放，过期锁被打破，等超时后仍继续写入。
// 来源：extensions/cli/src/permissions/permissionWriteLock.test.ts
package permissions

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type nop struct{}

func TestWithPermissionWriteLockKeepsSecondWriterOut(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "lock-0.lock")

	var mu sync.Mutex
	order := make([]string, 0, 3)
	record := func(entry string) {
		mu.Lock()
		order = append(order, entry)
		mu.Unlock()
	}
	snapshot := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), order...)
	}

	releaseFirst := make(chan struct{})
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		_, _ = WithPermissionWriteLock(lockPath, func() (nop, error) {
			record("first-start")
			<-releaseFirst
			record("first-end")
			return nop{}, nil
		}, &PermissionWriteLockOptions{PollMs: 5})
	}()
	time.Sleep(20 * time.Millisecond)

	secondDone := make(chan struct{})
	go func() {
		defer close(secondDone)
		_, _ = WithPermissionWriteLock(lockPath, func() (nop, error) {
			record("second-start")
			return nop{}, nil
		}, &PermissionWriteLockOptions{PollMs: 5})
	}()
	time.Sleep(30 * time.Millisecond)

	// 锁把顺序压在 first-start：没有锁的话第二个 body 已经跑完。
	if got := snapshot(); len(got) != 1 || got[0] != "first-start" {
		t.Fatalf("order while first holds lock = %v, want [first-start]", got)
	}

	close(releaseFirst)
	<-firstDone
	<-secondDone
	want := []string{"first-start", "first-end", "second-start"}
	got := snapshot()
	if len(got) != len(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestWithPermissionWriteLockRemovesLockAfterWriter(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "lock.lock")
	if _, err := WithPermissionWriteLock(lockPath, func() (nop, error) {
		return nop{}, nil
	}, nil); err != nil {
		t.Fatalf("with lock: %v", err)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Errorf("lock file still exists after writer: %v", err)
	}
}

func TestWithPermissionWriteLockRemovesLockWhenWriterThrows(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "lock.lock")
	_, err := WithPermissionWriteLock(lockPath, func() (nop, error) {
		return nop{}, errors.New("writer failed")
	}, nil)
	if err == nil || err.Error() != "writer failed" {
		t.Fatalf("err = %v, want writer failed", err)
	}
	if _, statErr := os.Stat(lockPath); !os.IsNotExist(statErr) {
		t.Errorf("lock file still exists after failure: %v", statErr)
	}
}

func TestWithPermissionWriteLockBreaksStaleLock(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "lock.lock")
	if err := os.WriteFile(lockPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-60 * time.Second)
	if err := os.Chtimes(lockPath, past, past); err != nil {
		t.Fatal(err)
	}

	ran := false
	if _, err := WithPermissionWriteLock(lockPath, func() (nop, error) {
		ran = true
		return nop{}, nil
	}, &PermissionWriteLockOptions{StaleMs: 1000}); err != nil {
		t.Fatalf("with lock: %v", err)
	}
	if !ran {
		t.Error("writer body did not run")
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Errorf("stale lock file still exists: %v", err)
	}
}

func TestWithPermissionWriteLockProceedsOnTimeout(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "lock.lock")
	// 新鲜的锁没人释放：看起来活着，所以不能被偷走。
	if err := os.WriteFile(lockPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	ran := false
	if _, err := WithPermissionWriteLock(lockPath, func() (nop, error) {
		ran = true
		return nop{}, nil
	}, &PermissionWriteLockOptions{WaitMs: 40, PollMs: 10, StaleMs: 60_000}); err != nil {
		t.Fatalf("with lock: %v", err)
	}
	if !ran {
		t.Error("writer body should run after wait timeout")
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Errorf("other writer's lock file should be left alone: %v", err)
	}
}
