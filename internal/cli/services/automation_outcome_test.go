// 自动化调度结果映射：中断不等于调度失败，只有失败轮次进入退避。
// 来源：extensions/cli/src/services/automationOutcome.test.ts
package services

import (
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestAutomationOutcomeForTurnEvent(t *testing.T) {
	// 停止当前轮次不得计入失败连击或移动下次运行时间；只有失败轮次才退避。
	if got := coreservices.AutomationOutcomeForTurnEvent("turn.interrupted"); got != "interrupted" {
		t.Fatalf("expected interrupted, got %q", got)
	}
	if got := coreservices.AutomationOutcomeForTurnEvent("turn.failed"); got != "failed" {
		t.Fatalf("expected failed, got %q", got)
	}
	if got := coreservices.AutomationOutcomeForTurnEvent("turn.completed"); got != "succeeded" {
		t.Fatalf("expected succeeded, got %q", got)
	}
	if got := coreservices.AutomationOutcomeForTurnEvent("turn.started"); got != "" {
		t.Fatalf("expected empty outcome, got %q", got)
	}
}
