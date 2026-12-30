// waitForCurrentSessionId 测试：立即返回、等待出现与超时放弃。
//
// 来源：extensions/cli/src/commands/waitForCurrentSessionId.test.ts
package commands

import "testing"

func TestWaitForCurrentSessionIDReturnsImmediatelyWhenExists(t *testing.T) {
	got := WaitForCurrentSessionID(func() string { return "current" }, WaitForCurrentSessionIDOptions{IntervalMs: 1})
	if got != "current" {
		t.Fatalf("got %q, want current", got)
	}
}

func TestWaitForCurrentSessionIDWaitsForSessionToAppear(t *testing.T) {
	polls := 0
	appeared := WaitForCurrentSessionID(func() string {
		polls++
		if polls >= 3 {
			return "current"
		}
		return ""
	}, WaitForCurrentSessionIDOptions{TimeoutMs: 1000, IntervalMs: 1})
	if appeared != "current" {
		t.Fatalf("appeared = %q, want current", appeared)
	}
	if polls != 3 {
		t.Fatalf("polls = %d, want 3", polls)
	}
}

func TestWaitForCurrentSessionIDGivesUpCleanly(t *testing.T) {
	got := WaitForCurrentSessionID(func() string { return "" }, WaitForCurrentSessionIDOptions{TimeoutMs: 5, IntervalMs: 1})
	if got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
