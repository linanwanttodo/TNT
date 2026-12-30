// Code Mode runner 测试（对应 core/codemode/runner.vitest.ts）。
// JS 脚本执行依赖 workflow 沙箱（batch 15.2 尚未落盘），这里通过注入的
// 假执行器驱动宿主桥，覆盖与 TS 用例等价的宿主侧逻辑；纯 JS 看门狗用例跳过。
//
// 来源：core/codemode/runner.vitest.ts
package codemode

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func intPtr(v int) *int { return &v }

func testDispatch(tool string, args map[string]any, _ <-chan struct{}) (string, error) {
	if tool == "Search" {
		return "a.ts\nb.ts\nc.ts", nil
	}
	if tool == "Read" {
		filepath, _ := args["filepath"].(string)
		return strings.Repeat("content of "+filepath+" ", 50), nil
	}
	return "", errors.New("unknown " + tool)
}

func envelope(tool string, args map[string]any) string {
	if args == nil {
		args = map[string]any{}
	}
	data, _ := json.Marshal(map[string]any{
		envelopeMarker: 1,
		"tool":         tool,
		"args":         args,
	})
	return string(data)
}

func withExecutor(t *testing.T, fn func(scriptBody string, bridge WorkflowScriptBridge, options ExecuteWorkflowScriptOptions) (any, error)) {
	t.Helper()
	previous := executeWorkflowScriptFn
	SetWorkflowScriptExecutor(fn)
	t.Cleanup(func() { SetWorkflowScriptExecutor(previous) })
}

func TestRunCodeScriptRejectsEscapeAttempts(t *testing.T) {
	withExecutor(t, func(string, WorkflowScriptBridge, ExecuteWorkflowScriptOptions) (any, error) {
		t.Fatal("executor should not run for rejected scripts")
		return nil, nil
	})
	for _, script := range []string{
		"return process.cwd();",
		"return tools.Read.constructor;",
	} {
		_, err := RunCodeScript(script, RunCodeScriptOptions{Tools: []string{"Search", "Read"}, Dispatch: testDispatch})
		if err == nil || !strings.Contains(err.Error(), "rejected") {
			t.Fatalf("script %q: err = %v, want rejected", script, err)
		}
	}
}

func TestRunCodeScriptComposesToolsAndFilters(t *testing.T) {
	withExecutor(t, func(_ string, bridge WorkflowScriptBridge, _ ExecuteWorkflowScriptOptions) (any, error) {
		reply, err := bridge.Agent(envelope("Search", map[string]any{"pattern": "x"}))
		if err != nil {
			return nil, err
		}
		files := strings.Split(reply.(map[string]any)["text"].(string), "\n")
		hits := []string{}
		for _, file := range files {
			readReply, err := bridge.Agent(envelope("Read", map[string]any{"filepath": file}))
			if err != nil {
				return nil, err
			}
			content := readReply.(map[string]any)["text"].(string)
			if strings.Contains(content, "b.ts") {
				hits = append(hits, file)
			}
		}
		return hits, nil
	})
	result, err := RunCodeScript(`<script/>`, RunCodeScriptOptions{
		Tools:    []string{"Search", "Read"},
		Dispatch: testDispatch,
	})
	if err != nil {
		t.Fatal(err)
	}
	value, _ := result.Value.([]string)
	if len(value) != 1 || value[0] != "b.ts" {
		t.Fatalf("value = %#v, want [b.ts]", result.Value)
	}
	if result.Metrics.Calls != 4 {
		t.Fatalf("calls = %d, want 4", result.Metrics.Calls)
	}
	if result.Metrics.FilterRatio <= 10 {
		t.Fatalf("filterRatio = %v, want > 10", result.Metrics.FilterRatio)
	}
}

func TestRunCodeScriptRefusesDirectAgentAndNonAllowlisted(t *testing.T) {
	withExecutor(t, func(_ string, bridge WorkflowScriptBridge, _ ExecuteWorkflowScriptOptions) (any, error) {
		a := ""
		if _, err := bridge.Agent("do something"); err != nil {
			a = err.Error()
		}
		b := ""
		reply, _ := bridge.Agent(envelope("Bash", map[string]any{"command": "ls"}))
		if object, ok := reply.(map[string]any); ok {
			b, _ = object["__codeError"].(string)
		}
		return []string{a, b}, nil
	})
	result, err := RunCodeScript(`<script/>`, RunCodeScriptOptions{
		Tools:    []string{"Search", "Read"},
		Dispatch: testDispatch,
	})
	if err != nil {
		t.Fatal(err)
	}
	values := result.Value.([]string)
	if !strings.Contains(values[0], "not available") {
		t.Fatalf("direct agent error = %q", values[0])
	}
	if !strings.Contains(values[1], "not in the read-only Code pilot set") {
		t.Fatalf("non-allowlisted error = %q", values[1])
	}
	if result.Metrics.Denied != 2 || result.Metrics.Calls != 2 {
		t.Fatalf("metrics = %+v", result.Metrics)
	}
}

func TestRunCodeScriptPermissionDenialCap(t *testing.T) {
	var attempts int
	denying := func(string, map[string]any, <-chan struct{}) (string, error) {
		attempts++
		return "", &NamedError{Message: "denied by policy", Name: "PermissionDenied"}
	}
	withExecutor(t, func(_ string, bridge WorkflowScriptBridge, _ ExecuteWorkflowScriptOptions) (any, error) {
		last := ""
		for i := 0; i < 50; i++ {
			reply, _ := bridge.Agent(envelope("Read", map[string]any{"filepath": "x"}))
			if object, ok := reply.(map[string]any); ok {
				last, _ = object["__codeError"].(string)
			}
		}
		return last, nil
	})
	result, err := RunCodeScript(`<script/>`, RunCodeScriptOptions{
		Tools:     []string{"Search", "Read"},
		Dispatch:  denying,
		MaxDenied: intPtr(3),
	})
	if err != nil {
		t.Fatal(err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
	if result.Metrics.Denied != 3 || result.Metrics.Calls != 3 {
		t.Fatalf("metrics = %+v", result.Metrics)
	}
	if value, _ := result.Value.(string); !strings.Contains(value, "cut off") {
		t.Fatalf("value = %q, want cut off", result.Value)
	}
}

func TestRunCodeScriptErrorEnvelopeListsCallsAndLogs(t *testing.T) {
	withExecutor(t, func(_ string, bridge WorkflowScriptBridge, _ ExecuteWorkflowScriptOptions) (any, error) {
		bridge.Log("starting")
		_, _ = bridge.Agent(envelope("Search", map[string]any{"pattern": "x"}))
		return nil, errors.New("boom")
	})
	_, err := RunCodeScript(`<script/>`, RunCodeScriptOptions{
		Tools:    []string{"Search", "Read"},
		Dispatch: testDispatch,
	})
	if err == nil {
		t.Fatal("expected error")
	}
	message := err.Error()
	for _, want := range []string{"Completed calls:", "Search ok", "starting"} {
		if !strings.Contains(message, want) {
			t.Fatalf("error %q missing %q", message, want)
		}
	}
	var codeModeErr *CodeModeError
	if !errors.As(err, &codeModeErr) || codeModeErr.CodeMode == nil {
		t.Fatal("expected attached CodeMode accounting")
	}
	if codeModeErr.CodeMode.Metrics.Success {
		t.Fatal("failed run metrics should have success=false")
	}
}

func TestRunCodeScriptCallCapEnforced(t *testing.T) {
	withExecutor(t, func(_ string, bridge WorkflowScriptBridge, _ ExecuteWorkflowScriptOptions) (any, error) {
		last := ""
		for i := 0; i < 20; i++ {
			reply, _ := bridge.Agent(envelope("Read", map[string]any{"filepath": "x"}))
			if object, ok := reply.(map[string]any); ok {
				if msg, ok := object["__codeError"].(string); ok {
					last = msg
				}
			}
		}
		return last, nil
	})
	result, err := RunCodeScript(`<script/>`, RunCodeScriptOptions{
		Tools:    []string{"Search", "Read"},
		Dispatch: testDispatch,
		MaxCalls: intPtr(5),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Metrics.Calls != 5 {
		t.Fatalf("calls = %d, want 5", result.Metrics.Calls)
	}
	if value, _ := result.Value.(string); !strings.Contains(value, "exceeded 5") {
		t.Fatalf("value = %q", result.Value)
	}
}

func TestRunCodeScriptNotAllowlistedCountsAgainstMaxCalls(t *testing.T) {
	withExecutor(t, func(_ string, bridge WorkflowScriptBridge, _ ExecuteWorkflowScriptOptions) (any, error) {
		last := ""
		for i := 0; i < 20; i++ {
			reply, _ := bridge.Agent(envelope("Bash", map[string]any{"command": "ls"}))
			if object, ok := reply.(map[string]any); ok {
				if msg, ok := object["__codeError"].(string); ok {
					last = msg
				}
			}
		}
		return last, nil
	})
	result, err := RunCodeScript(`<script/>`, RunCodeScriptOptions{
		Tools:     []string{"Search", "Read"},
		Dispatch:  testDispatch,
		MaxCalls:  intPtr(2),
		MaxDenied: intPtr(10),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Metrics.Calls != 2 || result.Metrics.Denied != 2 {
		t.Fatalf("metrics = %+v", result.Metrics)
	}
	if value, _ := result.Value.(string); !strings.Contains(value, "exceeded 2") {
		t.Fatalf("value = %q", result.Value)
	}
}

func TestRunCodeScriptNotAllowlistedCutOffByMaxDenied(t *testing.T) {
	withExecutor(t, func(_ string, bridge WorkflowScriptBridge, _ ExecuteWorkflowScriptOptions) (any, error) {
		last := ""
		for i := 0; i < 20; i++ {
			reply, _ := bridge.Agent(envelope("Bash", map[string]any{"command": "ls"}))
			if object, ok := reply.(map[string]any); ok {
				if msg, ok := object["__codeError"].(string); ok {
					last = msg
				}
			}
		}
		return last, nil
	})
	result, err := RunCodeScript(`<script/>`, RunCodeScriptOptions{
		Tools:     []string{"Search", "Read"},
		Dispatch:  testDispatch,
		MaxDenied: intPtr(2),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Metrics.Calls != 2 || result.Metrics.Denied != 2 || result.Metrics.Errors != 0 {
		t.Fatalf("metrics = %+v", result.Metrics)
	}
	if value, _ := result.Value.(string); !strings.Contains(value, "cut off after 2") {
		t.Fatalf("value = %q", result.Value)
	}
}

func TestRunCodeScriptDirectAgentCallsHitCaps(t *testing.T) {
	// 分开两个子用例以匹配 TS 的 callLimited / denyLimited。
	runScript := func(maxCalls, maxDenied int) (int, int, string) {
		last := ""
		withExecutor(t, func(_ string, bridge WorkflowScriptBridge, _ ExecuteWorkflowScriptOptions) (any, error) {
			for i := 0; i < 20; i++ {
				if _, err := bridge.Agent("do something"); err != nil {
					last = err.Error()
				}
			}
			return last, nil
		})
		result, err := RunCodeScript(`<script/>`, RunCodeScriptOptions{
			Tools:     []string{"Search", "Read"},
			Dispatch:  testDispatch,
			MaxCalls:  intPtr(maxCalls),
			MaxDenied: intPtr(maxDenied),
		})
		if err != nil {
			t.Fatal(err)
		}
		value, _ := result.Value.(string)
		return result.Metrics.Calls, result.Metrics.Denied, value
	}

	calls, denied, value := runScript(2, 10)
	if calls != 2 || denied != 2 || !strings.Contains(value, "exceeded 2") {
		t.Fatalf("callLimited: calls=%d denied=%d value=%q", calls, denied, value)
	}
	// maxCalls 默认 100 时只受 maxDenied 限制。
	calls, denied, value = runScript(100, 2)
	if calls != 2 || denied != 2 || !strings.Contains(value, "cut off after 2") {
		t.Fatalf("denyLimited: calls=%d denied=%d value=%q", calls, denied, value)
	}
}

func TestRunCodeScriptParallelCallsCannotOvershootMaxCalls(t *testing.T) {
	var dispatched int32
	slowDispatch := func(_ string, args map[string]any, _ <-chan struct{}) (string, error) {
		atomic.AddInt32(&dispatched, 1)
		time.Sleep(20 * time.Millisecond)
		filepath, _ := args["filepath"].(string)
		return "content of " + filepath, nil
	}
	withExecutor(t, func(_ string, bridge WorkflowScriptBridge, _ ExecuteWorkflowScriptOptions) (any, error) {
		var wg sync.WaitGroup
		var successes int32
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func(index int) {
				defer wg.Done()
				reply, _ := bridge.Agent(envelope("Read", map[string]any{"filepath": "f"}))
				if object, ok := reply.(map[string]any); ok {
					if _, hasText := object["text"]; hasText {
						atomic.AddInt32(&successes, 1)
					}
				}
			}(i)
		}
		wg.Wait()
		return int(successes), nil
	})
	result, err := RunCodeScript(`<script/>`, RunCodeScriptOptions{
		Tools:         []string{"Search", "Read"},
		Dispatch:      slowDispatch,
		MaxCalls:      intPtr(5),
		MaxDenied:     intPtr(10),
		WallTimeoutMs: intPtr(10000),
	})
	if err != nil {
		t.Fatal(err)
	}
	if dispatched != 5 {
		t.Fatalf("dispatched = %d, want 5", dispatched)
	}
	if result.Metrics.Calls != 5 {
		t.Fatalf("calls = %d, want 5", result.Metrics.Calls)
	}
	if value, _ := result.Value.(int); value != 5 {
		t.Fatalf("value = %v, want 5 successes", result.Value)
	}
}

func TestRunCodeScriptDeadLoopWatchdog(t *testing.T) {
	t.Skip("needs core/workflow/sandbox.ts worker watchdog (batch 15.2); JS execution path not ported yet")
}
