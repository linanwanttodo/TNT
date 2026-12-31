// 文件用途：`/workflow` 与 `/workflows` 命令测试（1:1 翻译自
// commandHandler.test.ts）：计划两步确认、一次性/过期 token、停止运行、
// 自由文本引导、JSON 参数解析，以及 /workflows 的阶段/agent 明细。
//
// 来源：extensions/cli/src/workflow/commandHandler.test.ts
package workflow

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	coreworkflow "github.com/linanwanttodo/TNT/internal/core/workflow"
)

var commandTestScript = strings.Join([]string{
	`export const meta = { name: "audit", description: "Audit things", phases: ["scan", "report"] };`,
	`phase("scan");`,
	`const out = await agent("scan it", { label: "scanner" });`,
	`return out;`,
}, "\n")

func workflowCommandTestSetup(t *testing.T) (root string, dirs coreworkflow.SavedWorkflowDirs, runsDir string, cleanup func(*testing.T)) {
	t.Helper()
	root = t.TempDir()
	dirs = coreworkflow.SavedWorkflowDirs{
		ProjectDir:    filepath.Join(root, "project"),
		GlobalDirPath: filepath.Join(root, "global"),
	}
	runsDir = filepath.Join(root, "runs")
	if err := os.MkdirAll(dirs.ProjectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.ProjectDir, "audit.ts"), []byte(commandTestScript), 0o644); err != nil {
		t.Fatal(err)
	}
	coreworkflow.ClearWorkflowRunsForTest()
	ClearPendingConfirmationsForTest()
	return root, dirs, runsDir, func(t *testing.T) {
		coreworkflow.ClearWorkflowRunsForTest()
		ClearPendingConfirmationsForTest()
	}
}

func okWorkflowDispatch(calls *int) coreworkflow.WorkflowDispatch {
	return func(req coreworkflow.WorkflowAgentRequest, signal <-chan struct{}, report coreworkflow.WorkflowProgressReporter) (coreworkflow.WorkflowAgentOutcome, error) {
		if calls != nil {
			*calls++
		}
		return coreworkflow.WorkflowAgentOutcome{Text: "found it"}, nil
	}
}

func waitRunDone(t *testing.T, runID string) *coreworkflow.WorkflowRunRecord {
	t.Helper()
	record := coreworkflow.GetWorkflowRun(runID)
	if record == nil {
		t.Fatalf("run %s missing", runID)
	}
	select {
	case <-record.Done:
	case <-time.After(5 * time.Second):
		t.Fatalf("run %s did not finish", runID)
	}
	return coreworkflow.GetWorkflowRun(runID)
}

var confirmTokenPattern = regexp.MustCompile(`/workflow confirm (\S+)`)

func TestWorkflowsCommandListsSavedAndHistory(t *testing.T) {
	_, dirs, runsDir, cleanup := workflowCommandTestSetup(t)
	defer cleanup(t)
	output := HandleWorkflowsCommand(WorkflowCommandDeps{
		Dirs:      &dirs,
		RunsDir:   runsDir,
		Dispatch:  okWorkflowDispatch(nil),
		SkipPrune: true,
	})
	if !strings.Contains(output, "Running: none") {
		t.Fatalf("output = %s", output)
	}
	if !strings.Contains(output, "audit (project) — Audit things [scan → report]") {
		t.Fatalf("output = %s", output)
	}
}

func TestWorkflowCommandShowsPlanThenRunsAfterConfirm(t *testing.T) {
	_, dirs, runsDir, cleanup := workflowCommandTestSetup(t)
	defer cleanup(t)
	calls := 0
	deps := func() WorkflowCommandDeps {
		return WorkflowCommandDeps{
			Dirs:      &dirs,
			RunsDir:   runsDir,
			Dispatch:  okWorkflowDispatch(&calls),
			SkipPrune: true,
		}
	}

	plan := HandleWorkflowCommand([]string{"audit", `{"depth":2}`}, deps())
	if !strings.Contains(plan, "Workflow: audit") || !strings.Contains(plan, "Phases: scan → report") || !strings.Contains(plan, "Concurrency: 8") {
		t.Fatalf("plan = %s", plan)
	}
	if calls != 0 {
		t.Fatalf("dispatch called before confirm: %d", calls)
	}
	match := confirmTokenPattern.FindStringSubmatch(plan)
	if len(match) < 2 || match[1] == "" {
		t.Fatalf("plan has no confirm token: %s", plan)
	}
	token := match[1]

	started := HandleWorkflowCommand([]string{"confirm", token}, deps())
	if !strings.Contains(started, "started in the background") {
		t.Fatalf("started = %s", started)
	}
	records := coreworkflow.ListWorkflowRuns()
	if len(records) == 0 {
		t.Fatal("no workflow run recorded")
	}
	record := records[0]
	result := waitRunDone(t, record.RunID)
	if result.Status != "completed" {
		t.Fatalf("status = %s", result.Status)
	}
	if result.Result == nil || result.Result.Result != "found it" {
		t.Fatalf("result = %#v", result.Result)
	}
	if calls != 1 {
		t.Fatalf("dispatch calls = %d", calls)
	}
	if _, err := os.Stat(filepath.Join(runsDir, record.RunID+".jsonl")); err != nil {
		t.Fatalf("ledger missing: %v", err)
	}
	if output := HandleWorkflowsCommand(deps()); !strings.Contains(output, "History:") {
		t.Fatalf("output = %s", output)
	}
	again := HandleWorkflowCommand([]string{"confirm", token}, deps())
	if !strings.Contains(again, "unknown or expired") {
		t.Fatalf("again = %s", again)
	}
}

func TestWorkflowCommandExpiresConfirmations(t *testing.T) {
	_, dirs, runsDir, cleanup := workflowCommandTestSetup(t)
	defer cleanup(t)
	now := int64(1_000_000)
	deps := func() WorkflowCommandDeps {
		return WorkflowCommandDeps{
			Dirs:      &dirs,
			RunsDir:   runsDir,
			Dispatch:  okWorkflowDispatch(nil),
			Now:       func() int64 { return now },
			SkipPrune: true,
		}
	}
	plan := HandleWorkflowCommand([]string{"audit"}, deps())
	match := confirmTokenPattern.FindStringSubmatch(plan)
	if len(match) < 2 {
		t.Fatalf("plan has no confirm token: %s", plan)
	}
	now += 6 * 60 * 1000
	output := HandleWorkflowCommand([]string{"confirm", match[1]}, deps())
	if !strings.Contains(output, "unknown or expired") {
		t.Fatalf("output = %s", output)
	}
}

func TestWorkflowCommandStopsRunningWorkflow(t *testing.T) {
	_, dirs, runsDir, cleanup := workflowCommandTestSetup(t)
	defer cleanup(t)
	dispatch := func(req coreworkflow.WorkflowAgentRequest, signal <-chan struct{}, report coreworkflow.WorkflowProgressReporter) (coreworkflow.WorkflowAgentOutcome, error) {
		<-signal
		return coreworkflow.WorkflowAgentOutcome{}, errors.New("aborted")
	}
	deps := func() WorkflowCommandDeps {
		return WorkflowCommandDeps{
			Dirs:      &dirs,
			RunsDir:   runsDir,
			Dispatch:  dispatch,
			SkipPrune: true,
		}
	}
	plan := HandleWorkflowCommand([]string{"audit"}, deps())
	match := confirmTokenPattern.FindStringSubmatch(plan)
	if len(match) < 2 {
		t.Fatalf("plan has no confirm token: %s", plan)
	}
	HandleWorkflowCommand([]string{"confirm", match[1]}, deps())
	record := coreworkflow.ListWorkflowRuns()[0]
	if record.Status != "running" {
		t.Fatalf("status = %s", record.Status)
	}
	if out := HandleWorkflowCommand([]string{"stop", record.RunID}, deps()); !strings.Contains(out, "Stopping") {
		t.Fatalf("stop output = %s", out)
	}
	result := waitRunDone(t, record.RunID)
	if result.Status != "cancelled" {
		t.Fatalf("status = %s", result.Status)
	}
	if out := HandleWorkflowCommand([]string{"stop", record.RunID}, deps()); !strings.Contains(out, "No running workflow") {
		t.Fatalf("stop output = %s", out)
	}
}

func TestWorkflowCommandNeverExecutesFreeText(t *testing.T) {
	_, dirs, runsDir, cleanup := workflowCommandTestSetup(t)
	defer cleanup(t)
	calls := 0
	output := HandleWorkflowCommand(
		[]string{"audit", "the", "whole", "repo", "for", "bugs"},
		WorkflowCommandDeps{
			Dirs:      &dirs,
			RunsDir:   runsDir,
			Dispatch:  okWorkflowDispatch(&calls),
			SkipPrune: true,
		},
	)
	if !strings.Contains(output, "Not running") || !strings.Contains(output, "Use the Workflow tool to:") {
		t.Fatalf("output = %s", output)
	}
	if calls != 0 {
		t.Fatalf("dispatch called: %d", calls)
	}
	if runs := coreworkflow.ListWorkflowRuns(); len(runs) != 0 {
		t.Fatalf("runs = %d", len(runs))
	}
}

func TestWorkflowCommandRejectsUnparsableJSONArgs(t *testing.T) {
	_, dirs, runsDir, cleanup := workflowCommandTestSetup(t)
	defer cleanup(t)
	output := HandleWorkflowCommand([]string{"audit", "{nope"}, WorkflowCommandDeps{
		Dirs:      &dirs,
		RunsDir:   runsDir,
		Dispatch:  okWorkflowDispatch(nil),
		SkipPrune: true,
	})
	if !strings.Contains(output, "Could not parse JSON args") {
		t.Fatalf("output = %s", output)
	}
}

func TestWorkflowsCommandShowsAgentDetailFromRealEvents(t *testing.T) {
	_, dirs, runsDir, cleanup := workflowCommandTestSetup(t)
	defer cleanup(t)
	var releaseMu sync.Mutex
	var release func()
	dispatch := func(req coreworkflow.WorkflowAgentRequest, signal <-chan struct{}, report coreworkflow.WorkflowProgressReporter) (coreworkflow.WorkflowAgentOutcome, error) {
		if req.Prompt == "first" {
			if report != nil {
				report(coreworkflow.WorkflowAgentProgress{Model: "model-a"})
				call := coreworkflow.WorkflowToolCallInfo{ID: "t1", Name: "Read", Status: "completed"}
				report(coreworkflow.WorkflowAgentProgress{ToolCall: &call})
			}
			return coreworkflow.WorkflowAgentOutcome{
				Text:  "done",
				Model: "model-a",
				ToolCalls: []coreworkflow.WorkflowToolCallInfo{
					{ID: "t1", Name: "Read", Status: "completed"},
				},
				Usage: &coreworkflow.UsageTotals{PromptTokens: 50_000, CompletionTokens: 6_900},
			}, nil
		}
		if report != nil {
			report(coreworkflow.WorkflowAgentProgress{Model: "model-b"})
		}
		done := make(chan struct{})
		releaseMu.Lock()
		release = func() { close(done) }
		releaseMu.Unlock()
		<-done
		return coreworkflow.WorkflowAgentOutcome{Text: "late"}, nil
	}
	record := coreworkflow.StartWorkflowRun(coreworkflow.StartWorkflowRunOptions{
		Script: strings.Join([]string{
			`export const meta = { name: "audit", phases: ["Review", "Verify"] };`,
			`phase("Review");`,
			`await agent("first", { label: "review:pr10" });`,
			`await agent("second", { label: "review:pr11" });`,
			`return 1;`,
		}, "\n"),
		Dispatch:  dispatch,
		RunsDir:   runsDir,
		SkipPrune: true,
	})
	waitForCondition(t, func() bool {
		current := coreworkflow.GetWorkflowRun(record.RunID)
		if current == nil || current.AgentsFinished != 1 || len(current.Agents) != 2 {
			return false
		}
		return current.Agents[1].Model == "model-b"
	})
	output := HandleWorkflowsCommand(WorkflowCommandDeps{
		Dirs:    &dirs,
		RunsDir: runsDir,
		Now:     func() int64 { return record.StartedAt + 90_000 },
	})
	if !strings.Contains(output, "agents 1/2") {
		t.Fatalf("output = %s", output)
	}
	if !strings.Contains(output, "56.9k tokens") {
		t.Fatalf("output = %s", output)
	}
	if !strings.Contains(output, "Review 1/2") {
		t.Fatalf("output = %s", output)
	}
	if !strings.Contains(output, "review:pr10 · model-a · 56.9k tokens · 1 tool") {
		t.Fatalf("output = %s", output)
	}
	if !strings.Contains(output, "review:pr11 · model-b · idle") {
		t.Fatalf("output = %s", output)
	}
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "review:pr11") && strings.Contains(line, "tokens") {
			t.Fatalf("running agent must not carry tokens: %s", line)
		}
	}
	releaseMu.Lock()
	releaseFn := release
	releaseMu.Unlock()
	if releaseFn != nil {
		releaseFn()
	}
	waitRunDone(t, record.RunID)
	history := HandleWorkflowsCommand(WorkflowCommandDeps{
		Dirs:    &dirs,
		RunsDir: runsDir,
	})
	if !strings.Contains(history, "agents 2/2") {
		t.Fatalf("history = %s", history)
	}
}

func waitForCondition(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}
