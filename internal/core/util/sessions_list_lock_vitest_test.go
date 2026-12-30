// sessions.json 跨进程锁测试。
//
// 来源：core/util/sessionsListLock.vitest.ts
package util

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionsListLockHelperProcess(t *testing.T) {
	if os.Getenv("TNT_LOCK_HELPER") != "1" {
		return
	}
	time.Sleep(8 * time.Second)
}

func TestWithSessionsListLockKeepsStaleLockWithLiveHolder(t *testing.T) {
	dir := t.TempDir()
	listPath := filepath.Join(dir, "sessions.json")
	helper := exec.Command(os.Args[0], "-test.run=^TestSessionsListLockHelperProcess$")
	helper.Env = append(os.Environ(), "TNT_LOCK_HELPER=1")
	if err := helper.Start(); err != nil {
		t.Skipf("cannot start helper process: %v", err)
	}
	t.Cleanup(func() {
		if helper.Process != nil {
			_ = helper.Process.Kill()
			_, _ = helper.Process.Wait()
		}
	})

	lockPath := listPath + ".lock"
	token := fmt.Sprintf("%d:token", helper.Process.Pid)
	if err := os.WriteFile(lockPath, []byte(token), 0o644); err != nil {
		t.Fatalf("write lock: %v", err)
	}
	old := time.Now().Add(-60 * time.Second)
	if err := os.Chtimes(lockPath, old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	_, err := WithSessionsListLock(listPath, func() (int, error) { return 1, nil })
	if err == nil || !strings.Contains(err.Error(), "Timed out waiting for the sessions.json lock") {
		t.Fatalf("error = %v, want timeout", err)
	}
	data, readErr := os.ReadFile(lockPath)
	if readErr != nil {
		t.Fatalf("read lock: %v", readErr)
	}
	if string(data) != token {
		t.Errorf("lock file changed: %q", string(data))
	}
}

func TestWithSessionsListLockBreaksStaleDeadPidLock(t *testing.T) {
	dir := t.TempDir()
	listPath := filepath.Join(dir, "sessions.json")
	lockPath := listPath + ".lock"
	if err := os.WriteFile(lockPath, []byte("2147483000:token"), 0o644); err != nil {
		t.Fatalf("write lock: %v", err)
	}
	old := time.Now().Add(-60 * time.Second)
	if err := os.Chtimes(lockPath, old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	value, err := WithSessionsListLock(listPath, func() (string, error) { return "ran", nil })
	if err != nil {
		t.Fatalf("WithSessionsListLock error: %v", err)
	}
	if value != "ran" {
		t.Errorf("value = %q", value)
	}
	if _, statErr := os.Stat(lockPath); statErr == nil {
		t.Error("lock file should be removed")
	}
}
