// rtk 命令改写测试（mock 命令执行）。
//
// 来源：core/util/rtk.vitest.ts
package util

import (
	"errors"
	"testing"
	"time"
)

func mockRtkExec(t *testing.T, impl func(name string, args []string) rtkCommandResult) {
	t.Helper()
	original := rtkExec
	invalidatePathCache()
	rtkExec = func(name string, args []string, timeout time.Duration) rtkCommandResult {
		return impl(name, args)
	}
	t.Cleanup(func() {
		rtkExec = original
		invalidatePathCache()
	})
}

func TestRewriteCommandWithRtkKeepsApprovalStdout(t *testing.T) {
	mockRtkExec(t, func(name string, args []string) rtkCommandResult {
		if name == "which" {
			return rtkCommandResult{stdout: "/fake/rtk\n"}
		}
		if name == "where" {
			return rtkCommandResult{}
		}
		if len(args) > 0 && args[0] == "rewrite" {
			return rtkCommandResult{stdout: "rtk git status\n", exitCode: 3, err: errors.New("approval required")}
		}
		return rtkCommandResult{err: errors.New("unexpected command")}
	})
	got, ok := RewriteCommandWithRtk("git status")
	if !ok || got != "rtk git status" {
		t.Fatalf("RewriteCommandWithRtk = (%q, %v), want (rtk git status, true)", got, ok)
	}
}

func TestRewriteCommandWithRtkDoesNotReturnDenialStdout(t *testing.T) {
	mockRtkExec(t, func(name string, args []string) rtkCommandResult {
		if name == "which" {
			return rtkCommandResult{stdout: "/fake/rtk\n"}
		}
		if len(args) > 0 && args[0] == "rewrite" {
			return rtkCommandResult{stdout: "rtk rm -rf /\n", stderr: "denied by rule", exitCode: 2, err: errors.New("denied")}
		}
		return rtkCommandResult{err: errors.New("unexpected command")}
	})
	got, ok := RewriteCommandWithRtk("rm -rf /")
	if ok || got != "" {
		t.Fatalf("RewriteCommandWithRtk = (%q, %v), want (\"\", false)", got, ok)
	}
}
