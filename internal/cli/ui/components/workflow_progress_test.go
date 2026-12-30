// WorkflowProgress 测试：进度条、进度行、选择规则、摘要行与实时登记表订阅。
// 来源：extensions/cli/src/ui/components/WorkflowProgress.test.tsx
package components

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/workflow"
)

const workflowTestNow int64 = 1_000_000

func workflowTestRun(overrides func(*WorkflowProgressRun)) WorkflowProgressRun {
	run := WorkflowProgressRun{
		RunID:          "wf-1",
		Name:           "audit-repo",
		Status:         "running",
		StartedAt:      workflowTestNow,
		CurrentPhase:   "Verify",
		AgentsStarted:  30,
		AgentsFinished: 12,
	}
	if overrides != nil {
		overrides(&run)
	}
	return run
}

func TestWorkflowProgressBar(t *testing.T) {
	if got := WorkflowProgressBar(12, 30); got != "████░░░░░░" {
		t.Fatalf("bar = %q", got)
	}
	if got := WorkflowProgressBar(30, 30); got != "██████████" {
		t.Fatalf("bar = %q", got)
	}
	if got := WorkflowProgressBar(1, 3); got != "███░░░░░░░" {
		t.Fatalf("bar = %q", got)
	}
	if got := WorkflowProgressBar(0, 0); got != "░░░░░░░░░░" {
		t.Fatalf("bar = %q", got)
	}
	if got := WorkflowProgressBar(0, 5); got != "░░░░░░░░░░" {
		t.Fatalf("bar = %q", got)
	}
	if got := WorkflowProgressBar(9, 4); got != "██████████" {
		t.Fatalf("bar = %q", got)
	}
	if got := WorkflowRunningAgents(workflowTestRun(func(r *WorkflowProgressRun) {
		r.AgentsStarted = 4
		r.AgentsFinished = 9
	})); got != 0 {
		t.Fatalf("running agents = %d", got)
	}
}

func setWorkflowTestLocale(t *testing.T, locale i18n.Locale) {
	t.Helper()
	prev := i18n.GetLocale()
	i18n.SetLocale(locale)
	t.Cleanup(func() { i18n.SetLocale(prev) })
}

func TestFormatWorkflowProgressLine(t *testing.T) {
	setWorkflowTestLocale(t, i18n.LocaleEn)
	line := FormatWorkflowProgressLine(workflowTestRun(nil), workflowTestNow+65_000)
	if line != "Workflow audit-repo · Verify · ████░░░░░░ 12/30 · 18 running · 1m 5s" {
		t.Fatalf("line = %q", line)
	}

	line = FormatWorkflowProgressLine(workflowTestRun(func(r *WorkflowProgressRun) {
		r.CurrentPhase = ""
		r.AgentsStarted = 0
		r.AgentsFinished = 0
	}), workflowTestNow+500)
	if line != "Workflow audit-repo · ░░░░░░░░░░ 0/0 · 0 running · 0.5s" {
		t.Fatalf("line = %q", line)
	}

	line = FormatWorkflowProgressLine(workflowTestRun(func(r *WorkflowProgressRun) {
		started, finished, tokens := 17, 3, 637500
		r.PhaseAgentsStarted = &started
		r.PhaseAgentsFinished = &finished
		r.Tokens = &tokens
	}), workflowTestNow+88_000)
	if !strings.Contains(line, "Verify 3/17 ·") || !strings.Contains(line, "637.5k tokens") {
		t.Fatalf("line = %q", line)
	}

	failed := 2
	line = FormatWorkflowProgressLine(workflowTestRun(func(r *WorkflowProgressRun) { r.AgentsFailed = &failed }), workflowTestNow+1000)
	if !strings.Contains(line, "12/30 · 18 running · 2 failed") {
		t.Fatalf("line = %q", line)
	}
}

func TestSelectWorkflowProgressRuns(t *testing.T) {
	order := []int{4, 2, 1, 3, 0}
	runs := make([]WorkflowProgressRun, 0, len(order))
	for _, index := range order {
		index := index
		runs = append(runs, workflowTestRun(func(r *WorkflowProgressRun) {
			r.RunID = "wf-" + itoa(index)
			r.StartedAt = workflowTestNow + int64(index)*1000
			r.AgentsStarted = 2
			r.AgentsFinished = 1
		}))
	}
	selection := SelectWorkflowProgressRuns(runs, workflowTestNow+10_000, nil)
	ids := func(items []WorkflowProgressRun) []string {
		out := make([]string, len(items))
		for i, item := range items {
			out[i] = item.RunID
		}
		return out
	}
	if got := strings.Join(ids(selection.Running), ","); got != "wf-0,wf-1,wf-2" {
		t.Fatalf("running = %s", got)
	}
	if got := strings.Join(ids(selection.HiddenRunning), ","); got != "wf-3,wf-4" {
		t.Fatalf("hidden = %s", got)
	}
	if got := FormatWorkflowOverflowLine(selection.HiddenRunning); got != "Workflow · +2 more running · 2 agents" {
		t.Fatalf("overflow = %q", got)
	}

	finished := workflowTestNow + 60_000
	settled := workflowTestRun(func(r *WorkflowProgressRun) {
		r.Status = "completed"
		r.FinishedAt = &finished
	})
	if got := SelectWorkflowProgressRuns([]WorkflowProgressRun{settled}, workflowTestNow+65_000, nil).Summaries; len(got) != 1 {
		t.Fatalf("summaries = %d", len(got))
	}
	if got := SelectWorkflowProgressRuns([]WorkflowProgressRun{settled}, workflowTestNow+95_000, nil).Summaries; len(got) != 0 {
		t.Fatalf("stale summaries = %d", len(got))
	}

	settledRuns := make([]WorkflowProgressRun, 0, 3)
	for index := 0; index < 3; index++ {
		index := index
		finish := workflowTestNow + int64(index)*1000
		settledRuns = append(settledRuns, workflowTestRun(func(r *WorkflowProgressRun) {
			r.RunID = "wf-done-" + itoa(index)
			r.Status = "completed"
			r.FinishedAt = &finish
		}))
	}
	selection = SelectWorkflowProgressRuns(settledRuns, workflowTestNow+5000, nil)
	if got := strings.Join(ids(selection.Summaries), ","); got != "wf-done-2,wf-done-1" {
		t.Fatalf("capped summaries = %s", got)
	}
}

func TestFormatWorkflowSummaryLine(t *testing.T) {
	setWorkflowTestLocale(t, i18n.LocaleEn)
	finished65 := workflowTestNow + 65_000
	tokens := 12300
	line := FormatWorkflowSummaryLine(workflowTestRun(func(r *WorkflowProgressRun) {
		r.Status = "completed"
		r.FinishedAt = &finished65
		r.AgentsStarted = 30
		r.AgentsFinished = 30
		r.Tokens = &tokens
	}))
	if line != "✓ Workflow audit-repo · Done · 1m 5s · 30 agents · 12.3k tokens" {
		t.Fatalf("line = %q", line)
	}

	finished3 := workflowTestNow + 3000
	failed := 1
	line = FormatWorkflowSummaryLine(workflowTestRun(func(r *WorkflowProgressRun) {
		r.Status = "failed"
		r.FinishedAt = &finished3
		r.AgentsStarted = 4
		r.AgentsFinished = 4
		r.AgentsFailed = &failed
	}))
	if line != "✗ Workflow audit-repo · Failed · 3.0s · 4 agents · 1 failed" {
		t.Fatalf("line = %q", line)
	}
	line = FormatWorkflowSummaryLine(workflowTestRun(func(r *WorkflowProgressRun) {
		r.Status = "cancelled"
		r.FinishedAt = &finished3
	}))
	if !strings.Contains(line, "⊘ Workflow audit-repo · Cancelled") {
		t.Fatalf("line = %q", line)
	}
}

func TestRenderWorkflowProgress(t *testing.T) {
	setWorkflowTestLocale(t, i18n.LocaleEn)
	finished := workflowTestNow + 1000
	frame := strings.Join(RenderWorkflowProgress([]WorkflowProgressRun{
		workflowTestRun(nil),
		workflowTestRun(func(r *WorkflowProgressRun) {
			r.RunID = "wf-2"
			r.Name = "migrate"
			r.CurrentPhase = "Rewrite"
			r.StartedAt = workflowTestNow + 1000
			r.AgentsStarted = 4
			r.AgentsFinished = 4
		}),
	}, workflowTestNow+65_000), "\n")
	for _, want := range []string{
		"Workflow audit-repo · Verify · ████░░░░░░ 12/30",
		"Workflow migrate · Rewrite · ██████████ 4/4",
		"0 running",
	} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame = %q, missing %q", frame, want)
		}
	}

	_ = finished
	settledTokens := 900
	settled := workflowTestRun(func(r *WorkflowProgressRun) {
		r.Status = "completed"
		f := workflowTestNow + 60_000
		r.FinishedAt = &f
		r.AgentsFinished = 30
		r.Tokens = &settledTokens
	})
	fresh := strings.Join(RenderWorkflowProgress([]WorkflowProgressRun{settled}, workflowTestNow+65_000), "\n")
	if !strings.Contains(fresh, "✓ Workflow audit-repo · Done") || strings.Contains(fresh, "█") {
		t.Fatalf("fresh = %q", fresh)
	}
	stale := strings.Join(RenderWorkflowProgress([]WorkflowProgressRun{settled}, workflowTestNow+120_000), "\n")
	if strings.Contains(stale, "audit-repo") {
		t.Fatalf("stale = %q", stale)
	}
	if got := RenderWorkflowProgress(nil, workflowTestNow); len(got) != 0 {
		t.Fatalf("empty runs rendered %v", got)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func TestWorkflowProgressIndicatorLiveRegistry(t *testing.T) {
	setWorkflowTestLocale(t, i18n.LocaleEn)
	root := t.TempDir()
	workflow.ClearWorkflowRunsForTest()
	t.Cleanup(workflow.ClearWorkflowRunsForTest)

	releases := make(chan func(), 10)
	dispatch := func(req workflow.WorkflowAgentRequest, signal <-chan struct{}, report workflow.WorkflowProgressReporter) (workflow.WorkflowAgentOutcome, error) {
		done := make(chan struct{})
		releases <- func() { close(done) }
		select {
		case <-done:
		case <-signal:
			return workflow.WorkflowAgentOutcome{}, &workflow.WorkflowDispatchError{Message: "cancelled"}
		}
		return workflow.WorkflowAgentOutcome{
			Text: "done",
			Usage: &workflow.WorkflowAgentUsage{
				PromptTokens:     100,
				CompletionTokens: 50,
			},
		}, nil
	}

	script := strings.Join([]string{
		`export const meta = { name: "audit-repo", phases: ["Scan", "Verify"] };`,
		`phase("Scan");`,
		`await agent("scan");`,
		`phase("Verify");`,
		`const out = await parallel([() => agent("a"), () => agent("b")]);`,
		`return out;`,
	}, "\n")

	record := workflow.StartWorkflowRun(workflow.StartWorkflowRunOptions{
		Script:    script,
		Dispatch:  dispatch,
		RunsDir:   root,
		SkipPrune: true,
	})
	_ = record

	frame := strings.Join(RenderWorkflowProgressIndicator(time.Now().UnixMilli()), "\n")
	if strings.Contains(frame, "Workflow") {
		// 运行可能尚未启动完成，继续等待。
	}

	waitFrame := func(check func(string) bool) string {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			current := strings.Join(RenderWorkflowProgressIndicator(time.Now().UnixMilli()), "\n")
			if check(current) {
				return current
			}
			time.Sleep(10 * time.Millisecond)
		}
		return strings.Join(RenderWorkflowProgressIndicator(time.Now().UnixMilli()), "\n")
	}

	if got := waitFrame(func(s string) bool {
		return strings.Contains(s, "Workflow audit-repo · Scan") && strings.Contains(s, "0/1 · 1 running")
	}); !strings.Contains(got, "Workflow audit-repo · Scan 0/1 ·") || !strings.Contains(got, "0/1 · 1 running") {
		t.Fatalf("scan frame = %q", got)
	}
	(<-releases)()
	if got := waitFrame(func(s string) bool {
		return strings.Contains(s, "Workflow audit-repo · Verify 0/2 ·") && strings.Contains(s, "1/3 · 2 running")
	}); !strings.Contains(got, "Workflow audit-repo · Verify 0/2 ·") ||
		!strings.Contains(got, "1/3 · 2 running") || !strings.Contains(got, "███░░░░░░░") || !strings.Contains(got, "150 tokens") {
		t.Fatalf("verify frame = %q", got)
	}
	(<-releases)()
	(<-releases)()
	if got := waitFrame(func(s string) bool { return strings.Contains(s, "✓ Workflow audit-repo · Done") }); !strings.Contains(got, "✓ Workflow audit-repo · Done") ||
		!strings.Contains(got, "3 agents · 450 tokens") || strings.Contains(got, "running") {
		t.Fatalf("done frame = %q", got)
	}

	if os.Getenv("TNT_TEST") == "" {
		// 运行目录由 TempDir 清理。
	}
}
