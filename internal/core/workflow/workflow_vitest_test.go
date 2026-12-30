// workflow 运行、沙箱与 schema 测试（对应 core/workflow/workflow.vitest.ts）。
//
// 脚本在 node 子进程里执行（sandbox.go）；本机没有 node 时这些用例以明确
// 原因 skip，而不是伪装通过。
//
// 来源：core/workflow/workflow.vitest.ts
package workflow

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func floatPtr(v float64) *float64 { return &v }
func intPtr(v int) *int           { return &v }

func requireNode(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is required for the workflow script sandbox")
	}
}

type requestLog struct {
	mu    sync.Mutex
	items []WorkflowAgentRequest
}

func (l *requestLog) push(r WorkflowAgentRequest) {
	l.mu.Lock()
	l.items = append(l.items, r)
	l.mu.Unlock()
}

func (l *requestLog) snapshot() []WorkflowAgentRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]WorkflowAgentRequest, len(l.items))
	copy(out, l.items)
	return out
}

func (l *requestLog) prompts() []string {
	out := []string{}
	for _, r := range l.snapshot() {
		out = append(out, r.Prompt)
	}
	return out
}

func (l *requestLog) attempts() []int {
	out := []int{}
	for _, r := range l.snapshot() {
		out = append(out, r.Attempt)
	}
	return out
}

type eventLog struct {
	mu    sync.Mutex
	items []WorkflowEvent
}

func (l *eventLog) push(e WorkflowEvent) {
	l.mu.Lock()
	l.items = append(l.items, e)
	l.mu.Unlock()
}

func (l *eventLog) snapshot() []WorkflowEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]WorkflowEvent, len(l.items))
	copy(out, l.items)
	return out
}

func (l *eventLog) types() []string {
	out := []string{}
	for _, e := range l.snapshot() {
		out = append(out, e.Type)
	}
	return out
}

func (l *eventLog) find(kind string) *WorkflowEvent {
	for _, e := range l.snapshot() {
		if e.Type == kind {
			copied := e
			return &copied
		}
	}
	return nil
}

func (l *eventLog) filter(kind string) []WorkflowEvent {
	out := []WorkflowEvent{}
	for _, e := range l.snapshot() {
		if e.Type == kind {
			out = append(out, e)
		}
	}
	return out
}

type dispatchFunc func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error)

func echoDispatch(impl dispatchFunc) (WorkflowDispatch, *requestLog) {
	requests := &requestLog{}
	dispatch := func(req WorkflowAgentRequest, signal <-chan struct{}, report WorkflowProgressReporter) (WorkflowAgentOutcome, error) {
		requests.push(req)
		if impl != nil {
			return impl(req, signal)
		}
		return WorkflowAgentOutcome{
			Text:  "done:" + req.Prompt,
			Usage: &UsageTotals{PromptTokens: 10, CompletionTokens: 5, CostUsd: 0.01},
		}, nil
	}
	return dispatch, requests
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRunWorkflowBasics(t *testing.T) {
	requireNode(t)

	t.Run("runs agent() + return, with args, phase, log, events and usage", func(t *testing.T) {
		dispatch, requests := echoDispatch(nil)
		events := &eventLog{}
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				phase("Explore");
				log("starting " + args.topic);
				const a = await agent("look at " + args.topic, { label: "scout", agentType: "explore" });
				phase("Synthesize");
				const b = await agent("summarize: " + a);
				return { a, b, spent: budget.spentUsd(), remaining: budget.remainingUsd() };
			`,
			Args:     map[string]any{"topic": "auth"},
			Limits:   &WorkflowLimits{BudgetUsd: floatPtr(1)},
			Dispatch: dispatch,
			OnEvent:  events.push,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("status = %v error = %v", result.Status, result.Error)
		}
		want := map[string]any{
			"a":         "done:look at auth",
			"b":         "done:summarize: done:look at auth",
			"spent":     0.02,
			"remaining": 0.98,
		}
		if !reflect.DeepEqual(result.Result, want) {
			t.Fatalf("result = %#v, want %#v", result.Result, want)
		}
		if result.AgentsStarted != 2 {
			t.Fatalf("agentsStarted = %d", result.AgentsStarted)
		}
		if result.Usage != (UsageTotals{PromptTokens: 20, CompletionTokens: 10, CostUsd: 0.02}) {
			t.Fatalf("usage = %+v", result.Usage)
		}
		if !reflect.DeepEqual(result.Phases, []string{"Explore", "Synthesize"}) {
			t.Fatalf("phases = %v", result.Phases)
		}
		if !reflect.DeepEqual(result.Logs, []string{"starting auth"}) {
			t.Fatalf("logs = %v", result.Logs)
		}
		sent := requests.snapshot()
		if sent[0].Prompt != "look at auth" || sent[0].Label != "scout" || sent[0].AgentType != "explore" || sent[0].Phase != "Explore" || sent[0].Attempt != 1 {
			t.Fatalf("request[0] = %+v", sent[0])
		}
		if sent[1].Phase != "Synthesize" {
			t.Fatalf("request[1].phase = %q", sent[1].Phase)
		}
		wantTypes := []string{"run_started", "phase", "log", "agent_started", "agent_finished", "phase", "agent_started", "agent_finished", "run_finished"}
		if !reflect.DeepEqual(events.types(), wantTypes) {
			t.Fatalf("events = %v", events.types())
		}
		started := events.find("agent_started")
		if started == nil || started.Label != "scout" || started.Phase != "Explore" {
			t.Fatalf("agent_started = %+v", started)
		}
	})

	t.Run("fails when the script throws, keeping partial usage", func(t *testing.T) {
		dispatch, _ := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `await agent("x"); throw new Error("boom");`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusFailed || !strings.Contains(result.Error, "boom") {
			t.Fatalf("result = %+v", result)
		}
		if result.AgentsStarted != 1 {
			t.Fatalf("agentsStarted = %d", result.AgentsStarted)
		}
		if diff := result.Usage.CostUsd - 0.01; diff > 1e-6 || diff < -1e-6 {
			t.Fatalf("costUsd = %v", result.Usage.CostUsd)
		}
	})

	t.Run("rejects a non-serializable return value", func(t *testing.T) {
		dispatch, _ := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return { fn: () => 1 };`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusFailed || !strings.Contains(result.Error, "not serializable") {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("exposes no host globals in the sandbox", func(t *testing.T) {
		dispatch, _ := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return [typeof console, typeof fetch, typeof setTimeout].join(",");`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		// setTimeout 由静态扫描拦下；这里只看 console/fetch。
		if result.Status != RunStatusFailed {
			t.Fatalf("status = %v", result.Status)
		}
		ok, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return [typeof console, typeof fetch].join(",");`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if ok.Status != RunStatusCompleted || ok.Result != "undefined,undefined" {
			t.Fatalf("ok = %+v", ok)
		}
	})
}

func TestParallelAndPipeline(t *testing.T) {
	requireNode(t)

	t.Run("parallel respects the concurrency cap", func(t *testing.T) {
		var inFlight int32
		var maxInFlight int32
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			current := atomic.AddInt32(&inFlight, 1)
			for {
				seen := atomic.LoadInt32(&maxInFlight)
				if current <= seen || atomic.CompareAndSwapInt32(&maxInFlight, seen, current) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			atomic.AddInt32(&inFlight, -1)
			return WorkflowAgentOutcome{Text: req.Prompt}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				const thunks = [];
				for (let i = 0; i < 10; i++) thunks.push(() => agent("job-" + i));
				return await parallel(thunks);
			`,
			Limits:   &WorkflowLimits{Concurrency: 3},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		want := []any{}
		for i := 0; i < 10; i++ {
			want = append(want, "job-"+itoaTest(i))
		}
		if !reflect.DeepEqual(result.Result, want) {
			t.Fatalf("result = %#v", result.Result)
		}
		if maxInFlight != 3 {
			t.Fatalf("maxInFlight = %d", maxInFlight)
		}
		if result.AgentsStarted != 10 {
			t.Fatalf("agentsStarted = %d", result.AgentsStarted)
		}
	})

	t.Run("parallel turns item failures into null and logs them", func(t *testing.T) {
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			if req.Prompt == "bad" {
				return WorkflowAgentOutcome{}, &WorkflowDispatchError{Message: "nope"}
			}
			return WorkflowAgentOutcome{Text: req.Prompt}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await parallel([() => agent("ok"), () => agent("bad"), () => agent("ok2")]);`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		if !reflect.DeepEqual(result.Result, []any{"ok", nil, "ok2"}) {
			t.Fatalf("result = %#v", result.Result)
		}
		found := false
		for _, line := range result.Logs {
			if strings.Contains(line, "parallel item 1") {
				found = true
			}
		}
		if !found {
			t.Fatalf("logs = %v", result.Logs)
		}
	})

	t.Run("parallel rejects non-function items before dispatching", func(t *testing.T) {
		dispatch, requests := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await parallel([() => agent("x"), "nope"]);`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusFailed || !strings.Contains(result.Error, "must be a function") {
			t.Fatalf("result = %+v", result)
		}
		if len(requests.snapshot()) != 0 {
			t.Fatalf("requests = %v", requests.prompts())
		}
	})

	t.Run("pipeline has no barrier between stages", func(t *testing.T) {
		order := &sync.Map{}
		var orderMu sync.Mutex
		ordered := []string{}
		record := func(value string) {
			orderMu.Lock()
			ordered = append(ordered, value)
			orderMu.Unlock()
		}
		_ = order
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			record("start:" + req.Prompt)
			if req.Prompt == "s1-slow" {
				time.Sleep(60 * time.Millisecond)
			} else {
				time.Sleep(5 * time.Millisecond)
			}
			record("end:" + req.Prompt)
			return WorkflowAgentOutcome{Text: req.Prompt}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				return await pipeline(
					["slow", "fast"],
					(prev, item) => agent("s1-" + item),
					(prev, item, index) => agent("s2-" + item + "-" + index),
				);
			`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		if !reflect.DeepEqual(result.Result, []any{"s2-slow-0", "s2-fast-1"}) {
			t.Fatalf("result = %#v", result.Result)
		}
		orderMu.Lock()
		startFast := -1
		endSlow := -1
		for index, entry := range ordered {
			if entry == "start:s2-fast-1" {
				startFast = index
			}
			if entry == "end:s1-slow" {
				endSlow = index
			}
		}
		orderMu.Unlock()
		if startFast == -1 || endSlow == -1 || startFast >= endSlow {
			t.Fatalf("order = %v", ordered)
		}
	})

	t.Run("pipeline failure yields null for that item and skips later stages", func(t *testing.T) {
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			if req.Prompt == "s1-bad" {
				return WorkflowAgentOutcome{}, &WorkflowDispatchError{Message: "stage failed"}
			}
			return WorkflowAgentOutcome{Text: req.Prompt}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				return await pipeline(
					["good", "bad"],
					(prev, item) => agent("s1-" + item),
					(prev, item) => agent("s2-" + item),
				);
			`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		if !reflect.DeepEqual(result.Result, []any{"s2-good", nil}) {
			t.Fatalf("result = %#v", result.Result)
		}
		for _, prompt := range requests.prompts() {
			if prompt == "s2-bad" {
				t.Fatalf("requests = %v", requests.prompts())
			}
		}
	})
}

func TestLimitsAndBudget(t *testing.T) {
	requireNode(t)

	t.Run("maxAgents throws into the script and can be caught", func(t *testing.T) {
		dispatch, requests := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				await agent("a");
				await agent("b");
				try {
					await agent("c");
					return "not-thrown";
				} catch (e) {
					return "caught:" + e.name;
				}
			`,
			Limits:   &WorkflowLimits{MaxAgents: 2},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted || result.Result != "caught:WorkflowLimitError" {
			t.Fatalf("result = %+v", result)
		}
		if len(requests.snapshot()) != 2 || result.AgentsStarted != 2 {
			t.Fatalf("requests = %d started = %d", len(requests.snapshot()), result.AgentsStarted)
		}
	})

	t.Run("uncaught maxAgents overflow fails the run, keeping started count", func(t *testing.T) {
		dispatch, _ := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `await parallel([() => agent("a"), () => agent("b"), () => agent("c")]); return "done";`,
			Limits:   &WorkflowLimits{MaxAgents: 2},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		if result.AgentsStarted != 2 {
			t.Fatalf("agentsStarted = %d", result.AgentsStarted)
		}
		serial, err := RunWorkflow(RunWorkflowOptions{
			Script:   `await agent("a"); await agent("b"); await agent("c"); return "done";`,
			Limits:   &WorkflowLimits{MaxAgents: 2},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if serial.Status != RunStatusFailed || !strings.Contains(serial.Error, "maxAgents=2") {
			t.Fatalf("serial = %+v", serial)
		}
		if serial.AgentsStarted != 2 {
			t.Fatalf("serial agentsStarted = %d", serial.AgentsStarted)
		}
	})

	t.Run("budget cap aborts in-flight agents and blocks later agent() calls", func(t *testing.T) {
		var slowSignalSession atomic.Bool
		var slowSignal atomic.Bool
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			if req.Prompt == "slow" {
				slowSignalSession.Store(true)
				<-signal
				slowSignal.Store(true)
				return WorkflowAgentOutcome{}, &WorkflowDispatchError{Message: "aborted by signal"}
			}
			return WorkflowAgentOutcome{Text: req.Prompt, Usage: &UsageTotals{CostUsd: 1.2}}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				const batch = await parallel([() => agent("pricey"), () => agent("slow")]);
				let later;
				try {
					await agent("later");
					later = "dispatched";
				} catch (e) {
					later = "blocked:" + e.name;
				}
				return { batch, later, spent: budget.spentUsd() };
			`,
			Limits:   &WorkflowLimits{BudgetUsd: floatPtr(1), Concurrency: 2},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		want := map[string]any{
			"batch": []any{"pricey", nil},
			"later": "blocked:WorkflowBudgetError",
			"spent": 1.2,
		}
		if !reflect.DeepEqual(result.Result, want) {
			t.Fatalf("result = %#v, want %#v", result.Result, want)
		}
		if slowSignalSession.Load() {
			t.Fatalf("slow must never be dispatched")
		}
		if !reflect.DeepEqual(requests.prompts(), []string{"pricey"}) {
			t.Fatalf("requests = %v", requests.prompts())
		}
	})

	t.Run("does not serialize agents when the provider reports zero cost", func(t *testing.T) {
		var active int32
		var peak int32
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			current := atomic.AddInt32(&active, 1)
			for {
				seen := atomic.LoadInt32(&peak)
				if current <= seen || atomic.CompareAndSwapInt32(&peak, seen, current) {
					break
				}
			}
			time.Sleep(40 * time.Millisecond)
			atomic.AddInt32(&active, -1)
			return WorkflowAgentOutcome{
				Text:  req.Prompt,
				Usage: &UsageTotals{PromptTokens: 0, CompletionTokens: 0, CostUsd: 0},
			}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				const out = await parallel([() => agent("a"), () => agent("b"), () => agent("c")]);
				return out.join(",");
			`,
			Limits:   &WorkflowLimits{BudgetUsd: floatPtr(1), Concurrency: 3},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		if peak <= 1 {
			t.Fatalf("peak = %d, want > 1", peak)
		}
	})

	t.Run("token budget caps later agents", func(t *testing.T) {
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			return WorkflowAgentOutcome{Text: "x", Usage: &UsageTotals{PromptTokens: 60, CompletionTokens: 50}}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				await agent("a");
				try { await agent("b"); return "not-blocked"; }
				catch (e) { return "blocked:" + budget.spentTokens() + "/" + budget.totalTokens; }
			`,
			Limits:   &WorkflowLimits{BudgetTokens: intPtr(100)},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted || result.Result != "blocked:110/100" {
			t.Fatalf("result = %+v", result)
		}
		if len(requests.snapshot()) != 1 {
			t.Fatalf("requests = %v", requests.prompts())
		}
	})
}

func TestCancellationAndConfirmation(t *testing.T) {
	requireNode(t)

	t.Run("cancel aborts in-flight dispatch, queued agents never start", func(t *testing.T) {
		controller := make(chan struct{})
		var controllerOnce sync.Once
		cancel := func() { controllerOnce.Do(func() { close(controller) }) }
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			if req.Prompt == "first" {
				cancel()
				<-signal
				return WorkflowAgentOutcome{}, &WorkflowDispatchError{Message: "aborted"}
			}
			return WorkflowAgentOutcome{Text: req.Prompt, Usage: &UsageTotals{CostUsd: 0.5}}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await parallel([() => agent("first"), () => agent("second")]);`,
			Limits:   &WorkflowLimits{Concurrency: 1},
			Signal:   controller,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCancelled || result.Result != nil || !strings.Contains(result.Error, "cancelled") {
			t.Fatalf("result = %+v", result)
		}
		if !reflect.DeepEqual(requests.prompts(), []string{"first"}) {
			t.Fatalf("requests = %v", requests.prompts())
		}
		if result.AgentsStarted != 1 {
			t.Fatalf("agentsStarted = %d", result.AgentsStarted)
		}
	})

	t.Run("cancelled status wins even if the script catches and returns", func(t *testing.T) {
		controller := make(chan struct{})
		var controllerOnce sync.Once
		cancel := func() { controllerOnce.Do(func() { close(controller) }) }
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			cancel()
			if isClosedChannel(signal) {
				return WorkflowAgentOutcome{}, &WorkflowDispatchError{Message: "aborted", Usage: &UsageTotals{CostUsd: 0.75}}
			}
			<-signal
			return WorkflowAgentOutcome{}, &WorkflowDispatchError{Message: "aborted"}
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				try { await agent("x"); } catch (e) { /* swallow */ }
				return "recovered";
			`,
			Signal:   controller,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCancelled || result.Result != nil {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("confirm rejection means zero dispatches and status rejected", func(t *testing.T) {
		dispatch, requests := echoDispatch(nil)
		var planSeen *WorkflowPlan
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `export const meta = { name: "demo", phases: ["A"] };\nreturn await agent("x");`,
			Limits:   &WorkflowLimits{Concurrency: 4, BudgetUsd: floatPtr(2)},
			Dispatch: dispatch,
			Confirm: func(plan WorkflowPlan) (bool, error) {
				planSeen = &plan
				return false, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusRejected || len(requests.snapshot()) != 0 || result.AgentsStarted != 0 {
			t.Fatalf("result = %+v", result)
		}
		if planSeen == nil || planSeen.Meta == nil || planSeen.Meta.Name != "demo" || !reflect.DeepEqual(planSeen.Meta.Phases, []string{"A"}) {
			t.Fatalf("plan = %+v", planSeen)
		}
		if planSeen.Concurrency != 4 || planSeen.MaxAgents != 200 || planSeen.BudgetUsd == nil || *planSeen.BudgetUsd != 2 {
			t.Fatalf("limits = %+v", planSeen)
		}
		if !strings.Contains(planSeen.ScriptPreview, "agent") {
			t.Fatalf("preview = %q", planSeen.ScriptPreview)
		}
	})

	t.Run("confirm approval runs the script; preview is truncated", func(t *testing.T) {
		dispatch, _ := echoDispatch(nil)
		preview := ""
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   "// " + strings.Repeat("x", 3000) + "\nreturn await agent(\"hi\");",
			Dispatch: dispatch,
			Confirm: func(plan WorkflowPlan) (bool, error) {
				preview = plan.ScriptPreview
				return true, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted || result.Result != "done:hi" {
			t.Fatalf("result = %+v", result)
		}
		if len([]rune(preview)) >= 2100 || !strings.Contains(preview, "[truncated]") {
			t.Fatalf("preview = %q", preview)
		}
	})
}

func TestSandboxEscapes(t *testing.T) {
	requireNode(t)
	escapes := [][2]string{
		{"require", `const fs = require("fs"); return 1;`},
		{"process", `return process.cwd();`},
		{"dynamic import", `const m = await import("fs"); return 1;`},
		{"eval", `return eval("1+1");`},
		{"Function", `return Function("return 1")();`},
		{"globalThis", `return globalThis;`},
		{"constructor chain", `return agent.constructor("return 1")();`},
		{"bracket constructor", `return agent["constructor"]("return 1")();`},
		{"setTimeout", `setTimeout(() => {}, 1); return 1;`},
	}
	for _, escape := range escapes {
		t.Run("rejects "+escape[0]+" before any dispatch", func(t *testing.T) {
			dispatch, requests := echoDispatch(nil)
			result, err := RunWorkflow(RunWorkflowOptions{Script: escape[1], Dispatch: dispatch})
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != RunStatusFailed || !strings.Contains(result.Error, "rejected") {
				t.Fatalf("result = %+v", result)
			}
			if len(requests.snapshot()) != 0 {
				t.Fatalf("requests = %v", requests.prompts())
			}
		})
	}

	t.Run("proto-chain escape via string concatenation cannot compile code", func(t *testing.T) {
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			return WorkflowAgentOutcome{Text: "{}", Structured: map[string]any{"a": 1}}, nil
		})
		viaAgent, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				const F = Object.getPrototypeOf(agent)["con" + "structor"];
				return F("return 1")();
			`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if viaAgent.Status != RunStatusFailed {
			t.Fatalf("viaAgent = %+v", viaAgent)
		}
		viaResult, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				const r = await agent("x", { schema: { type: "object" } });
				const F = Object.getPrototypeOf(r)["con" + "structor"]["con" + "structor"];
				return F("return this.process")();
			`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if viaResult.Status != RunStatusFailed {
			t.Fatalf("viaResult = %+v", viaResult)
		}
	})

	t.Run("does not false-positive on prose in strings and comments", func(t *testing.T) {
		dispatch, _ := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				// process the require() calls carefully
				const note = "eval Function globalThis process.";
				return await agent("explain " + note);
			`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
	})
}

var testWorkflowSchema = map[string]any{
	"type":     "object",
	"required": []any{"verdict", "score"},
	"properties": map[string]any{
		"verdict": map[string]any{"type": "string", "enum": []any{"pass", "fail"}},
		"score":   map[string]any{"type": "number"},
		"tags":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	},
	"additionalProperties": false,
}

func TestSchemaAndRetries(t *testing.T) {
	requireNode(t)
	schemaJSON := mustJSON(t, testWorkflowSchema)

	t.Run("parses JSON from text and returns the structured object", func(t *testing.T) {
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			return WorkflowAgentOutcome{Text: "Here you go:\n```json\n{\"verdict\":\"pass\",\"score\":9,\"tags\":[\"a\"]}\n```"}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await agent("judge", { schema: ` + schemaJSON + ` });`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		want := map[string]any{"verdict": "pass", "score": float64(9), "tags": []any{"a"}}
		if !reflect.DeepEqual(result.Result, want) {
			t.Fatalf("result = %#v", result.Result)
		}
	})

	t.Run("prefers outcome.structured over text", func(t *testing.T) {
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			return WorkflowAgentOutcome{Text: "not json at all", Structured: map[string]any{"verdict": "fail", "score": 1}}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await agent("judge", { schema: ` + schemaJSON + ` });`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		want := map[string]any{"verdict": "fail", "score": float64(1)}
		if !reflect.DeepEqual(result.Result, want) {
			t.Fatalf("result = %#v", result.Result)
		}
	})

	t.Run("schema failure is retryable; attempt increments", func(t *testing.T) {
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			if req.Attempt == 1 {
				return WorkflowAgentOutcome{Text: `{"verdict":"maybe","score":3}`}, nil
			}
			return WorkflowAgentOutcome{Text: `{"verdict":"pass","score":3}`}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await agent("judge", { schema: ` + schemaJSON + `, retries: 2 });`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		if !reflect.DeepEqual(result.Result, map[string]any{"verdict": "pass", "score": float64(3)}) {
			t.Fatalf("result = %#v", result.Result)
		}
		if !reflect.DeepEqual(requests.attempts(), []int{1, 2}) {
			t.Fatalf("attempts = %v", requests.attempts())
		}
	})

	t.Run("schema failure after retries throws to the script", func(t *testing.T) {
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			return WorkflowAgentOutcome{Text: `{"verdict":"pass"}`}, nil
		})
		events := &eventLog{}
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				try {
					await agent("judge", { schema: ` + schemaJSON + `, retries: 1 });
					return "not-thrown";
				} catch (e) {
					return "caught";
				}
			`,
			Dispatch: dispatch,
			OnEvent:  events.push,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted || result.Result != "caught" {
			t.Fatalf("result = %+v", result)
		}
		failed := events.find("agent_failed")
		if failed == nil || !strings.Contains(failed.Error, "missing required property") {
			t.Fatalf("agent_failed = %+v", failed)
		}
	})

	t.Run("retries dispatch failures and clamps retries to 3", func(t *testing.T) {
		var calls atomic.Int32
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			current := calls.Add(1)
			if current < 3 {
				return WorkflowAgentOutcome{}, &WorkflowDispatchError{Message: "flaky " + itoaTest(int(current))}
			}
			return WorkflowAgentOutcome{Text: "finally"}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await agent("x", { retries: 99 });`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted || result.Result != "finally" {
			t.Fatalf("result = %+v", result)
		}
		if !reflect.DeepEqual(requests.attempts(), []int{1, 2, 3}) {
			t.Fatalf("attempts = %v", requests.attempts())
		}
		if result.AgentsStarted != 1 {
			t.Fatalf("agentsStarted = %d", result.AgentsStarted)
		}
	})

	t.Run("gives up after retries are exhausted", func(t *testing.T) {
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			return WorkflowAgentOutcome{}, &WorkflowDispatchError{Message: "always down"}
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await agent("x", { retries: 2 });`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusFailed || !strings.Contains(result.Error, "always down") {
			t.Fatalf("result = %+v", result)
		}
		if len(requests.snapshot()) != 3 {
			t.Fatalf("requests = %d", len(requests.snapshot()))
		}
	})
}

func TestMetaParsing(t *testing.T) {
	t.Run("parses multiline meta with single quotes and trailing commas", func(t *testing.T) {
		meta := ParseWorkflowMeta(`
			export const meta = {
				name: 'audit',
				description: "check things",
				phases: ['Scan', 'Report',],
			};
			return 1;
		`)
		if meta == nil {
			t.Fatal("meta = nil")
		}
		if meta.Name != "audit" || meta.Description != "check things" || !reflect.DeepEqual(meta.Phases, []string{"Scan", "Report"}) {
			t.Fatalf("meta = %+v", meta)
		}
	})

	t.Run("returns undefined for absent or non-literal meta", func(t *testing.T) {
		for _, script := range []string{
			`return 1;`,
			`export const meta = { name: someVar };`,
			`export const meta = { description: "no name" };`,
			"export const meta = { name: `x-${1}` };",
		} {
			if meta := ParseWorkflowMeta(script); meta != nil {
				t.Fatalf("script %q: meta = %+v", script, meta)
			}
		}
	})

	t.Run("strips meta before execution and reports it on run_started", func(t *testing.T) {
		requireNode(t)
		dispatch, _ := echoDispatch(nil)
		events := &eventLog{}
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				export const meta = { name: "demo", phases: ["A", "B"] };
				phase("A");
				return await agent("x");
			`,
			Dispatch: dispatch,
			OnEvent:  events.push,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		started := events.find("run_started")
		if started == nil || started.Meta == nil || started.Meta.Name != "demo" || !reflect.DeepEqual(started.Meta.Phases, []string{"A", "B"}) {
			t.Fatalf("run_started = %+v", started)
		}
	})

	t.Run("opts.meta overrides script meta", func(t *testing.T) {
		requireNode(t)
		dispatch, _ := echoDispatch(nil)
		events := &eventLog{}
		_, err := RunWorkflow(RunWorkflowOptions{
			Script:   `export const meta = { name: "script" }; return 1;`,
			Meta:     &WorkflowMeta{Name: "host"},
			Dispatch: dispatch,
			OnEvent:  events.push,
		})
		if err != nil {
			t.Fatal(err)
		}
		started := events.find("run_started")
		if started == nil || started.Meta == nil || started.Meta.Name != "host" {
			t.Fatalf("run_started = %+v", started)
		}
	})
}

type failingLedger struct{}

func (failingLedger) Append(WorkflowEvent) { panic("disk full") }

func TestWorkflowLedger(t *testing.T) {
	requireNode(t)

	t.Run("JSONL round-trip tolerates corrupt lines", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "nested", "run.jsonl")
		dispatch, _ := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `phase("A"); log("hi"); return await agent("x");`,
			Dispatch: dispatch,
			Ledger:   CreateJSONLLedger(file),
			RunID:    "run-123",
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		fileHandle, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fileHandle.WriteString("not json{\n\n")
		_ = fileHandle.Close()
		events := ReadWorkflowLedger(file)
		types := []string{}
		for _, event := range events {
			types = append(types, event.Type)
			if event.RunID != "run-123" {
				t.Fatalf("runId = %q", event.RunID)
			}
		}
		want := []string{"run_started", "phase", "log", "agent_started", "agent_finished", "run_finished"}
		if !reflect.DeepEqual(types, want) {
			t.Fatalf("types = %v", types)
		}
		if missing := ReadWorkflowLedger(filepath.Join(dir, "missing.jsonl")); len(missing) != 0 {
			t.Fatalf("missing = %v", missing)
		}
	})

	t.Run("ledger and onEvent failures do not affect the run", func(t *testing.T) {
		dispatch, _ := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await agent("x");`,
			Dispatch: dispatch,
			Ledger:   failingLedger{},
			OnEvent:  func(WorkflowEvent) { panic("ui exploded") },
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted || result.Result != "done:x" {
			t.Fatalf("result = %+v", result)
		}
	})
}

func TestWorkerIsolation(t *testing.T) {
	requireNode(t)

	t.Run("terminates a synchronous infinite loop after await agent()", func(t *testing.T) {
		dispatch, _ := echoDispatch(nil)
		var hostTimerFired atomic.Bool
		timer := time.AfterFunc(50*time.Millisecond, func() { hostTimerFired.Store(true) })
		defer timer.Stop()
		started := time.Now()
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:        `await agent("x"); while (true) {}`,
			Dispatch:      dispatch,
			SyncTimeoutMs: 500,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusFailed || !strings.Contains(result.Error, "terminated") {
			t.Fatalf("result = %+v", result)
		}
		if result.AgentsStarted != 1 {
			t.Fatalf("agentsStarted = %d", result.AgentsStarted)
		}
		if !hostTimerFired.Load() {
			t.Fatal("host timer did not fire")
		}
		if time.Since(started) > 5*time.Second {
			t.Fatalf("took too long: %v", time.Since(started))
		}
	})

	t.Run("cancellation terminates a dead-looping script", func(t *testing.T) {
		controller := make(chan struct{})
		var controllerOnce sync.Once
		cancel := func() { controllerOnce.Do(func() { close(controller) }) }
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			time.AfterFunc(50*time.Millisecond, cancel)
			return WorkflowAgentOutcome{Text: req.Prompt}, nil
		})
		var hostTimerFired atomic.Bool
		timer := time.AfterFunc(20*time.Millisecond, func() { hostTimerFired.Store(true) })
		defer timer.Stop()
		started := time.Now()
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:        `await agent("x"); while (true) {}`,
			Dispatch:      dispatch,
			Signal:        controller,
			SyncTimeoutMs: 60_000,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCancelled {
			t.Fatalf("result = %+v", result)
		}
		if !hostTimerFired.Load() {
			t.Fatal("host timer did not fire")
		}
		if time.Since(started) > 5*time.Second {
			t.Fatalf("took too long: %v", time.Since(started))
		}
	})

	t.Run("a getter trap in the return value hangs only the worker", func(t *testing.T) {
		dispatch, _ := echoDispatch(nil)
		var hostTimerFired atomic.Bool
		timer := time.AfterFunc(50*time.Millisecond, func() { hostTimerFired.Store(true) })
		defer timer.Stop()
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				const evil = {};
				Object.defineProperty(evil, "x", { enumerable: true, get() { while (true) {} } });
				return evil;
			`,
			Dispatch:      dispatch,
			SyncTimeoutMs: 500,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusFailed || !strings.Contains(result.Error, "terminated") {
			t.Fatalf("result = %+v", result)
		}
		if !hostTimerFired.Load() {
			t.Fatal("host timer did not fire")
		}
	})

	t.Run("a getter trap in agent opts hangs only the worker", func(t *testing.T) {
		dispatch, requests := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				const opts = {};
				Object.defineProperty(opts, "label", { enumerable: true, get() { while (true) {} } });
				return await agent("x", opts);
			`,
			Dispatch:      dispatch,
			SyncTimeoutMs: 500,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusFailed || !strings.Contains(result.Error, "terminated") {
			t.Fatalf("result = %+v", result)
		}
		if len(requests.snapshot()) != 0 {
			t.Fatalf("requests = %v", requests.prompts())
		}
	})

	t.Run("wall-clock timeout terminates the script and aborts dispatch", func(t *testing.T) {
		var dispatchSignal atomic.Bool
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			select {
			case <-signal:
				dispatchSignal.Store(true)
			case <-time.After(5 * time.Second):
			}
			return WorkflowAgentOutcome{Text: "too late"}, nil
		})
		started := time.Now()
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:        `return await agent("slow");`,
			Dispatch:      dispatch,
			WallTimeoutMs: 150,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusFailed || !strings.Contains(result.Error, "wall-clock") {
			t.Fatalf("result = %+v", result)
		}
		if !dispatchSignal.Load() {
			t.Fatal("dispatch signal was not aborted")
		}
		if time.Since(started) > 5*time.Second {
			t.Fatalf("took too long: %v", time.Since(started))
		}
	})

	t.Run("caps retained logs", func(t *testing.T) {
		dispatch, _ := echoDispatch(nil)
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `for (let i = 0; i < 1500; i++) log("line " + i); return "done";`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		if len(result.Logs) > 1001 {
			t.Fatalf("logs = %d", len(result.Logs))
		}
		found := false
		for _, line := range result.Logs {
			if strings.Contains(line, "truncated") {
				found = true
			}
		}
		if !found {
			t.Fatal("expected truncated marker")
		}
	})
}

func TestBudgetAccountingForFailedAgents(t *testing.T) {
	requireNode(t)
	failingWithUsage := func(costUsd float64) error {
		return &WorkflowDispatchError{
			Message: "agent exploded",
			Usage:   &UsageTotals{PromptTokens: 40, CompletionTokens: 10, CostUsd: costUsd},
		}
	}

	t.Run("books failure usage and blocks later agent() calls past the cap", func(t *testing.T) {
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			return WorkflowAgentOutcome{}, failingWithUsage(1.2)
		})
		events := &eventLog{}
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				try { await agent("a"); } catch (e) { /* original error */ }
				try { await agent("b"); return "dispatched"; }
				catch (e) { return "blocked:" + e.name + ":" + budget.spentUsd(); }
			`,
			Limits:   &WorkflowLimits{BudgetUsd: floatPtr(1)},
			Dispatch: dispatch,
			OnEvent:  events.push,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted || result.Result != "blocked:WorkflowBudgetError:1.2" {
			t.Fatalf("result = %+v", result)
		}
		if result.Usage.CostUsd-1.2 > 1e-6 || result.Usage.CostUsd-1.2 < -1e-6 {
			t.Fatalf("costUsd = %v", result.Usage.CostUsd)
		}
		if result.Usage.PromptTokens != 40 {
			t.Fatalf("promptTokens = %d", result.Usage.PromptTokens)
		}
		if len(requests.snapshot()) != 1 {
			t.Fatalf("requests = %v", requests.prompts())
		}
		failed := events.find("agent_failed")
		if failed == nil || failed.Usage == nil || failed.Usage.CostUsd != 1.2 {
			t.Fatalf("agent_failed = %+v", failed)
		}
	})

	t.Run("does not dispatch a retry after failure usage crosses the cap", func(t *testing.T) {
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			return WorkflowAgentOutcome{}, failingWithUsage(1.2)
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script: `
				try { await agent("a", { retries: 2 }); return "not-thrown"; }
				catch (e) { return "caught:" + e.name; }
			`,
			Limits:   &WorkflowLimits{BudgetUsd: floatPtr(1)},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Result != "caught:WorkflowBudgetError" {
			t.Fatalf("result = %+v", result)
		}
		if len(requests.snapshot()) != 1 {
			t.Fatalf("requests = %v", requests.prompts())
		}
	})

	t.Run("queued agents never dispatch after a failure crosses the cap", func(t *testing.T) {
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			if req.Prompt == "pricey-fail" {
				return WorkflowAgentOutcome{}, failingWithUsage(1.2)
			}
			return WorkflowAgentOutcome{Text: req.Prompt}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await parallel([() => agent("pricey-fail"), () => agent("queued")]);`,
			Limits:   &WorkflowLimits{BudgetUsd: floatPtr(1), Concurrency: 1},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		if !reflect.DeepEqual(result.Result, []any{nil, nil}) {
			t.Fatalf("result = %#v", result.Result)
		}
		if !reflect.DeepEqual(requests.prompts(), []string{"pricey-fail"}) {
			t.Fatalf("requests = %v", requests.prompts())
		}
		if result.Usage.CostUsd-1.2 > 1e-6 || result.Usage.CostUsd-1.2 < -1e-6 {
			t.Fatalf("costUsd = %v", result.Usage.CostUsd)
		}
	})

	t.Run("an in-flight agent ignoring the budget abort does not return its result", func(t *testing.T) {
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			if req.Prompt == "stubborn" {
				time.Sleep(40 * time.Millisecond)
				return WorkflowAgentOutcome{Text: "stubborn done", Usage: &UsageTotals{CostUsd: 0.5}}, nil
			}
			return WorkflowAgentOutcome{Text: req.Prompt, Usage: &UsageTotals{CostUsd: 1.2}}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await parallel([() => agent("pricey"), () => agent("stubborn")]);`,
			Limits:   &WorkflowLimits{BudgetUsd: floatPtr(1), Concurrency: 2},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		if !reflect.DeepEqual(result.Result, []any{"pricey", nil}) {
			t.Fatalf("result = %#v", result.Result)
		}
		if result.Usage.CostUsd-1.2 > 1e-6 || result.Usage.CostUsd-1.2 < -1e-6 {
			t.Fatalf("costUsd = %v", result.Usage.CostUsd)
		}
	})
}

func TestBudgetReservationAndScriptSettle(t *testing.T) {
	requireNode(t)

	t.Run("concurrent agents cannot multiply overspend past the cap", func(t *testing.T) {
		dispatch, requests := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			time.Sleep(10 * time.Millisecond)
			return WorkflowAgentOutcome{Text: req.Prompt, Usage: &UsageTotals{CostUsd: 1}}, nil
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await parallel([0,1,2,3,4,5,6,7].map((i) => () => agent("a" + i)));`,
			Limits:   &WorkflowLimits{BudgetUsd: floatPtr(0.1), Concurrency: 8},
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		if len(requests.snapshot()) != 1 {
			t.Fatalf("requests = %v", requests.prompts())
		}
		if result.Usage.CostUsd-1 > 1e-6 || result.Usage.CostUsd-1 < -1e-6 {
			t.Fatalf("costUsd = %v", result.Usage.CostUsd)
		}
		want := []any{"a0", nil, nil, nil, nil, nil, nil, nil}
		if !reflect.DeepEqual(result.Result, want) {
			t.Fatalf("result = %#v", result.Result)
		}
	})

	t.Run("aborts and books usage of a dispatch the script never awaited", func(t *testing.T) {
		var seenSignal atomic.Bool
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			<-signal
			seenSignal.Store(true)
			return WorkflowAgentOutcome{}, &WorkflowDispatchError{
				Message: "aborted",
				Usage:   &UsageTotals{PromptTokens: 10, CompletionTokens: 5, CostUsd: 0.5},
			}
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `agent("background"); return "done";`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted || result.Result != "done" {
			t.Fatalf("result = %+v", result)
		}
		if !seenSignal.Load() {
			t.Fatal("dispatch signal was not aborted")
		}
		if result.Usage.CostUsd-0.5 > 1e-6 || result.Usage.CostUsd-0.5 < -1e-6 {
			t.Fatalf("costUsd = %v", result.Usage.CostUsd)
		}
		if result.Usage.PromptTokens != 10 {
			t.Fatalf("promptTokens = %d", result.Usage.PromptTokens)
		}
	})

	t.Run("aborts unawaited dispatches when the script throws", func(t *testing.T) {
		var seenSignal atomic.Bool
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			<-signal
			seenSignal.Store(true)
			return WorkflowAgentOutcome{}, &WorkflowDispatchError{
				Message: "aborted",
				Usage:   &UsageTotals{CostUsd: 0.25},
			}
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `agent("background"); throw new Error("script boom");`,
			Dispatch: dispatch,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusFailed || !strings.Contains(result.Error, "script boom") {
			t.Fatalf("result = %+v", result)
		}
		if !seenSignal.Load() {
			t.Fatal("dispatch signal was not aborted")
		}
		if result.Usage.CostUsd-0.25 > 1e-6 || result.Usage.CostUsd-0.25 < -1e-6 {
			t.Fatalf("costUsd = %v", result.Usage.CostUsd)
		}
	})

	t.Run("books in-flight usage before finalizing a cancellation", func(t *testing.T) {
		controller := make(chan struct{})
		var controllerOnce sync.Once
		cancel := func() { controllerOnce.Do(func() { close(controller) }) }
		dispatch, _ := echoDispatch(func(req WorkflowAgentRequest, signal <-chan struct{}) (WorkflowAgentOutcome, error) {
			cancel()
			if isClosedChannel(signal) {
				return WorkflowAgentOutcome{}, &WorkflowDispatchError{
					Message: "aborted",
					Usage:   &UsageTotals{CostUsd: 0.75},
				}
			}
			<-signal
			return WorkflowAgentOutcome{}, &WorkflowDispatchError{
				Message: "aborted",
				Usage:   &UsageTotals{CostUsd: 0.75},
			}
		})
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await agent("a");`,
			Dispatch: dispatch,
			Signal:   controller,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCancelled {
			t.Fatalf("result = %+v", result)
		}
		if result.Usage.CostUsd-0.75 > 1e-6 || result.Usage.CostUsd-0.75 < -1e-6 {
			t.Fatalf("costUsd = %v", result.Usage.CostUsd)
		}
	})
}

func TestSchemaValidationPrototypeSafety(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"constructor": map[string]any{"type": "string"},
			"toString":    map[string]any{"type": "string"},
		},
		"required":             []any{"constructor", "toString"},
		"additionalProperties": false,
	}
	errors := ValidateAgainstSchema(map[string]any{}, schema)
	contains := func(list []string, want string) bool {
		for _, item := range list {
			if item == want {
				return true
			}
		}
		return false
	}
	if !contains(errors, `$: missing required property "constructor"`) ||
		!contains(errors, `$: missing required property "toString"`) {
		t.Fatalf("errors = %v", errors)
	}
	extra := ValidateAgainstSchema(map[string]any{"constructor": "x", "toString": "y", "hasOwnProperty": 1}, schema)
	if !contains(extra, `$: additional property "hasOwnProperty" not allowed`) {
		t.Fatalf("extra = %v", extra)
	}
	ok := ValidateAgainstSchema(map[string]any{"constructor": "x", "toString": "y"}, schema)
	if len(ok) != 0 {
		t.Fatalf("ok = %v", ok)
	}
}

func TestAgentProgressReporting(t *testing.T) {
	requireNode(t)

	t.Run("emits structural progress immediately, coalesces output, and carries detail on the final event", func(t *testing.T) {
		events := &eventLog{}
		ledger := &eventLog{}
		dispatch := func(req WorkflowAgentRequest, signal <-chan struct{}, report WorkflowProgressReporter) (WorkflowAgentOutcome, error) {
			report(WorkflowAgentProgress{Model: "resolved-model", SessionID: "child-1", SessionOpenable: true})
			report(WorkflowAgentProgress{ToolCall: &WorkflowToolCallInfo{ID: "t1", Name: "Read", Status: "running"}})
			report(WorkflowAgentProgress{OutputDelta: "hel"})
			report(WorkflowAgentProgress{OutputDelta: "lo"})
			report(WorkflowAgentProgress{ToolCall: &WorkflowToolCallInfo{ID: "t1", Name: "Read", Status: "completed"}})
			return WorkflowAgentOutcome{
				Text:            "hello",
				SessionID:       "child-1",
				SessionOpenable: true,
				Model:           "resolved-model",
				Usage:           &UsageTotals{PromptTokens: 10, CompletionTokens: 5},
			}, nil
		}
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await agent("go", { label: "scout" });`,
			Dispatch: dispatch,
			OnEvent:  events.push,
			Ledger:   ledgerAppender{ledger},
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusCompleted {
			t.Fatalf("result = %+v", result)
		}
		progress := events.filter("agent_progress")
		if len(progress) != 4 {
			t.Fatalf("progress = %d: %+v", len(progress), progress)
		}
		if progress[0].Model != "resolved-model" || progress[0].SessionID != "child-1" || !progress[0].SessionOpenable {
			t.Fatalf("progress[0] = %+v", progress[0])
		}
		if progress[3].OutputDelta != "hello" {
			t.Fatalf("progress[3] = %+v", progress[3])
		}
		finished := events.find("agent_finished")
		if finished == nil || finished.SessionID != "child-1" || !finished.SessionOpenable || finished.Model != "resolved-model" {
			t.Fatalf("finished = %+v", finished)
		}
		if len(finished.ToolCalls) != 1 || finished.ToolCalls[0] != (WorkflowToolCallInfo{ID: "t1", Name: "Read", Status: "completed"}) {
			t.Fatalf("toolCalls = %+v", finished.ToolCalls)
		}
		ledgerProgress := ledger.filter("agent_progress")
		if len(ledgerProgress) != 3 {
			t.Fatalf("ledger progress = %d", len(ledgerProgress))
		}
		for _, event := range ledgerProgress {
			if event.OutputDelta != "" {
				t.Fatalf("ledger kept output delta: %+v", event)
			}
		}
	})

	t.Run("carries detail attached to a rejection onto agent_failed", func(t *testing.T) {
		events := &eventLog{}
		dispatch := func(req WorkflowAgentRequest, signal <-chan struct{}, report WorkflowProgressReporter) (WorkflowAgentOutcome, error) {
			report(WorkflowAgentProgress{ToolCall: &WorkflowToolCallInfo{ID: "t9", Name: "Bash", Status: "running"}})
			return WorkflowAgentOutcome{}, &WorkflowDispatchError{
				Message:   "boom",
				Usage:     &UsageTotals{PromptTokens: 3, CompletionTokens: 1},
				SessionID: "child-2",
				Model:     "m2",
				ToolCalls: []WorkflowToolCallInfo{{ID: "t9", Name: "Bash", Status: "failed"}},
			}
		}
		result, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await agent("go");`,
			Dispatch: dispatch,
			OnEvent:  events.push,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != RunStatusFailed {
			t.Fatalf("result = %+v", result)
		}
		failed := events.find("agent_failed")
		if failed == nil || failed.SessionID != "child-2" || failed.Model != "m2" {
			t.Fatalf("agent_failed = %+v", failed)
		}
		if len(failed.ToolCalls) != 1 || failed.ToolCalls[0].Status != "failed" {
			t.Fatalf("toolCalls = %+v", failed.ToolCalls)
		}
		if failed.Usage == nil || failed.Usage.PromptTokens != 3 || failed.Usage.CompletionTokens != 1 || failed.Usage.CostUsd != 0 {
			t.Fatalf("usage = %+v", failed.Usage)
		}
	})

	t.Run("drops reports after the agent settles and sanitizes junk", func(t *testing.T) {
		events := &eventLog{}
		var lateReport func(WorkflowAgentProgress)
		dispatch := func(req WorkflowAgentRequest, signal <-chan struct{}, report WorkflowProgressReporter) (WorkflowAgentOutcome, error) {
			report(WorkflowAgentProgress{Model: "  "})
			report(WorkflowAgentProgress{ToolCall: &WorkflowToolCallInfo{ID: "", Name: "Read", Status: "running"}})
			lateReport = report
			return WorkflowAgentOutcome{Text: "done"}, nil
		}
		_, err := RunWorkflow(RunWorkflowOptions{
			Script:   `return await agent("go");`,
			Dispatch: dispatch,
			OnEvent:  events.push,
		})
		if err != nil {
			t.Fatal(err)
		}
		if lateReport != nil {
			lateReport(WorkflowAgentProgress{Model: "too-late"})
		}
		if progress := events.filter("agent_progress"); len(progress) != 0 {
			t.Fatalf("progress = %+v", progress)
		}
		finished := events.find("agent_finished")
		if finished != nil && finished.Model != "" {
			t.Fatalf("finished model = %q", finished.Model)
		}
	})
}

type ledgerAppender struct{ log *eventLog }

func (a ledgerAppender) Append(event WorkflowEvent) { a.log.push(event) }

func itoaTest(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}
