// 持久 shell 会话 detach 测试，对应 TS 的 shellSession.vitest.ts。
// 来源：core/tools/shellSession.vitest.ts
package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func waitForCondition(t *testing.T, predicate func() bool, timeout time.Duration) {
	t.Helper()
	started := time.Now()
	for !predicate() {
		if time.Since(started) > timeout {
			t.Fatal("condition was not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestShellSessionDetach(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("persistent shell is not used on Windows")
	}
	root, err := os.MkdirTemp("", "tnt-shell-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	session := NewShellSession(root)
	defer session.Dispose()

	token := new(int) // 唯一 token 对象，对应 TS 的 {}
	finishCh := make(chan ShellRunResult, 1)
	resultCh := make(chan ShellRunResult, 1)
	go func() {
		resultCh <- session.Run("sleep 30", ShellRunOptions{TimeoutMs: 20000, Token: token})
	}()
	waitForCondition(t, func() bool { return session.CanDetach(token) }, 3*time.Second)

	detached := session.Detach(ShellDetachHandlers{
		OnOutput: func(chunk string) {},
		OnFinish: func(result ShellRunResult) {
			select {
			case finishCh <- result:
			default:
			}
		},
	}, token)
	if detached == nil {
		t.Fatal("expected detach to return a detachment")
	}
	select {
	case detachedResult := <-resultCh:
		if !detachedResult.Detached {
			t.Fatalf("expected detached result, got %+v", detachedResult)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("running command did not resolve after detach")
	}

	next := session.Run("echo after-detach", ShellRunOptions{TimeoutMs: 5000})
	if !contains(next.Output, "after-detach") {
		t.Fatalf("output %q does not contain after-detach", next.Output)
	}
	if next.ExitCode == nil || *next.ExitCode != 0 {
		t.Fatalf("expected exit code 0, got %v", next.ExitCode)
	}

	if !session.StopDetached(token) {
		t.Fatal("expected StopDetached to return true")
	}
	select {
	case finish := <-finishCh:
		if !finish.Aborted {
			t.Fatalf("expected aborted finish, got %+v", finish)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("detached run did not report finish")
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}

var _ = fmt.Sprintf
var _ = filepath.Join
