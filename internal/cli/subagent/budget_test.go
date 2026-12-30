// 子代理预算记账测试（对应 extensions/cli/src/subagent/budget.test.ts）。
//
// 来源：extensions/cli/src/subagent/budget.test.ts
package subagent

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

func floatPointer(v float64) *float64 { return &v }

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestBudgetTracker(t *testing.T) {
	t.Cleanup(subagent.ResetSessionSubagentBudgets)

	t.Run("accumulates usage and reports what remains", func(t *testing.T) {
		tracker, err := subagent.CreateBudgetTracker(subagent.BudgetTrackerOptions{
			BudgetUsd:    floatPointer(1),
			BudgetTokens: floatPointer(1000),
		})
		if err != nil {
			t.Fatal(err)
		}
		status := tracker.Record(subagent.SubagentUsageReport{PromptTokens: 400, CompletionTokens: 100, CostUsd: 0.25})
		if status.Exceeded {
			t.Fatal("exceeded = true")
		}
		if status.Tokens != 500 {
			t.Fatalf("tokens = %v", status.Tokens)
		}
		if status.RemainingUsd == nil || !near(*status.RemainingUsd, 0.75) {
			t.Fatalf("remainingUsd = %v", status.RemainingUsd)
		}
		if status.RemainingTokens == nil || *status.RemainingTokens != 500 {
			t.Fatalf("remainingTokens = %v", status.RemainingTokens)
		}
		if err := tracker.AssertWithinBudget(); err != nil {
			t.Fatalf("assertWithinBudget = %v", err)
		}
	})

	t.Run("flags a crossed dollar ceiling without throwing on record", func(t *testing.T) {
		tracker, err := subagent.CreateBudgetTracker(subagent.BudgetTrackerOptions{BudgetUsd: floatPointer(0.5)})
		if err != nil {
			t.Fatal(err)
		}
		tracker.Record(subagent.SubagentUsageReport{PromptTokens: 10, CompletionTokens: 5, CostUsd: 0.4})
		status := tracker.Record(subagent.SubagentUsageReport{PromptTokens: 10, CompletionTokens: 5, CostUsd: 0.2})
		if !status.Exceeded || status.Reason == nil || *status.Reason != "budget_usd" {
			t.Fatalf("status = %+v", status)
		}
		if status.RemainingUsd == nil || *status.RemainingUsd != 0 {
			t.Fatalf("remainingUsd = %v", status.RemainingUsd)
		}
		// 花掉的钱留在总数里；宿主据此拦住下一次派发。
		if !near(status.CostUsd, 0.6) {
			t.Fatalf("costUsd = %v", status.CostUsd)
		}
		var budgetErr *subagent.BudgetExceededError
		if assertErr := tracker.AssertWithinBudget(); assertErr == nil || !errors.As(assertErr, &budgetErr) {
			t.Fatalf("assertErr = %v", assertErr)
		}
	})

	t.Run("flags a crossed token ceiling", func(t *testing.T) {
		tracker, err := subagent.CreateBudgetTracker(subagent.BudgetTrackerOptions{BudgetTokens: floatPointer(100)})
		if err != nil {
			t.Fatal(err)
		}
		status := tracker.Record(subagent.SubagentUsageReport{PromptTokens: 90, CompletionTokens: 20, CostUsd: 0})
		if !status.Exceeded || status.Reason == nil || *status.Reason != "budget_tokens" {
			t.Fatalf("status = %+v", status)
		}
		assertErr := tracker.AssertWithinBudget()
		if assertErr == nil || !strings.Contains(assertErr.Error(), "token budget") {
			t.Fatalf("assertErr = %v", assertErr)
		}
	})

	t.Run("treats landing exactly on a ceiling as within budget", func(t *testing.T) {
		tracker, err := subagent.CreateBudgetTracker(subagent.BudgetTrackerOptions{
			BudgetUsd:    floatPointer(0.5),
			BudgetTokens: floatPointer(100),
		})
		if err != nil {
			t.Fatal(err)
		}
		status := tracker.Record(subagent.SubagentUsageReport{PromptTokens: 60, CompletionTokens: 40, CostUsd: 0.5})
		if status.Exceeded {
			t.Fatalf("status = %+v", status)
		}
	})

	t.Run("counts a resumed child's cumulative report once, by difference", func(t *testing.T) {
		tracker, err := subagent.CreateBudgetTracker(subagent.BudgetTrackerOptions{BudgetUsd: floatPointer(10)})
		if err != nil {
			t.Fatal(err)
		}
		tracker.Record(subagent.SubagentUsageReport{PromptTokens: 100, CompletionTokens: 10, CostUsd: 0.5, SessionID: "child-1"})
		status := tracker.Record(subagent.SubagentUsageReport{PromptTokens: 250, CompletionTokens: 30, CostUsd: 1.25, SessionID: "child-1"})
		if status.PromptTokens != 250 || status.CompletionTokens != 30 || !near(status.CostUsd, 1.25) {
			t.Fatalf("status = %+v", status)
		}
	})

	t.Run("rejects a non-positive ceiling as a programming error", func(t *testing.T) {
		if _, err := subagent.CreateBudgetTracker(subagent.BudgetTrackerOptions{BudgetUsd: floatPointer(0)}); err == nil {
			t.Fatal("budgetUsd 0 accepted")
		}
		if _, err := subagent.CreateBudgetTracker(subagent.BudgetTrackerOptions{BudgetTokens: floatPointer(-5)}); err == nil {
			t.Fatal("budgetTokens -5 accepted")
		}
		if _, err := subagent.CreateBudgetTracker(subagent.BudgetTrackerOptions{BudgetUsd: floatPointer(math.NaN())}); err == nil {
			t.Fatal("budgetUsd NaN accepted")
		}
	})

	t.Run("ignores negative or non-finite usage figures", func(t *testing.T) {
		tracker, err := subagent.CreateBudgetTracker(subagent.BudgetTrackerOptions{})
		if err != nil {
			t.Fatal(err)
		}
		status := tracker.Record(subagent.SubagentUsageReport{PromptTokens: -10, CompletionTokens: math.NaN(), CostUsd: -1})
		if status.Tokens != 0 || status.CostUsd != 0 || status.Exceeded {
			t.Fatalf("status = %+v", status)
		}
	})
}

func TestSessionSubagentBudgetLedger(t *testing.T) {
	t.Cleanup(subagent.ResetSessionSubagentBudgets)

	t.Run("accumulates per spawning session", func(t *testing.T) {
		subagent.RecordSessionSubagentUsage("root-a", subagent.SubagentUsageReport{PromptTokens: 100, CompletionTokens: 10, CostUsd: 0.5, SessionID: "child-1"})
		subagent.RecordSessionSubagentUsage("root-a", subagent.SubagentUsageReport{PromptTokens: 50, CompletionTokens: 5, CostUsd: 0.25, SessionID: "child-2"})
		subagent.RecordSessionSubagentUsage("root-b", subagent.SubagentUsageReport{PromptTokens: 7, CompletionTokens: 1, CostUsd: 0.01, SessionID: "child-3"})

		a := subagent.GetSessionSubagentBudget("root-a")
		if a == nil || !near(a.CostUsd, 0.75) || a.Tokens != 165 {
			t.Fatalf("root-a = %+v", a)
		}
		b := subagent.GetSessionSubagentBudget("root-b")
		if b == nil || b.Tokens != 8 {
			t.Fatalf("root-b = %+v", b)
		}
		if c := subagent.GetSessionSubagentBudget("root-c"); c != nil {
			t.Fatalf("root-c = %+v", c)
		}
	})
}
