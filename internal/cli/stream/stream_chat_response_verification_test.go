// 流式主循环的验证阶段测试：改过代码后要求项目检查通过，失败/超时结果回传，重试耗尽判定失败。
//
// 来源：extensions/cli/src/stream/streamChatResponse.verification.test.ts
package stream_test

import (
	"context"
	"encoding/json"
	"github.com/linanwanttodo/TNT/internal/core"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func verificationWorkspaceWithScripts(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if scripts != nil {
		data, err := json.Marshal(map[string]any{"scripts": scripts})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "package.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func verificationFakeTool(name string, run func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error)) tools.Tool {
	return tools.Tool{
		Name: name,
		Parameters: tools.ToolParametersSchema{
			Type: "object",
			Properties: map[string]tools.ParameterSchema{
				"file_path": {Type: "string"},
				"command":   {Type: "string"},
			},
		},
		Run: run,
	}
}

func verificationEditTool() tools.Tool {
	return verificationFakeTool("Edit", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
		return "Successfully edited", nil
	})
}

func verificationBashTool(outputs []string, outcomes []*tools.ToolRunOutcome) tools.Tool {
	var mu sync.Mutex
	index := 0
	return verificationFakeTool("Bash", func(args map[string]any, runCtx *tools.ToolRunContext) (tools.ToolRunResult, error) {
		mu.Lock()
		i := index
		if i >= len(outputs) {
			i = len(outputs) - 1
		}
		index++
		mu.Unlock()
		if i < len(outcomes) && outcomes[i] != nil && runCtx != nil && runCtx.ReportOutcome != nil {
			runCtx.ReportOutcome(*outcomes[i])
		}
		return outputs[i], nil
	})
}

func verificationToolChunk(id, name, args string) apis.ChatCompletionChunk {
	return testToolCallChunk(id, testStr(name), testStr(args))
}

func verificationAnswerChunk(text string) apis.ChatCompletionChunk {
	return testChunkWithFinish(text, "stop")
}

func verificationEditChunk(id, filePath string) []apis.ChatCompletionChunk {
	args, _ := json.Marshal(map[string]any{"file_path": filePath})
	return []apis.ChatCompletionChunk{verificationToolChunk(id, "Edit", string(args))}
}

func verificationBashChunk(id, command string) []apis.ChatCompletionChunk {
	args, _ := json.Marshal(map[string]any{"command": command})
	return []apis.ChatCompletionChunk{verificationToolChunk(id, "Bash", string(args))}
}

func runVerificationStream(t *testing.T, dir string, rounds [][]apis.ChatCompletionChunk) (*testLlmApi, []loop.TerminationReason, []string) {
	t.Helper()
	agent.ResetUserBriefOverride()
	agent.SetUserBriefEnabled(false)
	t.Cleanup(agent.ResetUserBriefOverride)

	history, err := util.ConvertToUnifiedHistory([]util.ChatCompletionMessageParam{
		{Role: "user", Content: "Edit the project"},
	})
	if err != nil {
		t.Fatalf("convert history: %v", err)
	}
	prevPre := corestream.FirePreToolUseHook
	t.Cleanup(func() { corestream.FirePreToolUseHook = prevPre })
	// Go 的 PreToolUseHookResult.UpdatedInput 是 map 类型：零值 nil map 作为 any 传给
	// applyUpdatedArguments 不是接口 nil，会把工具参数清空；这里显式透传原参数（等价 TS 无 hook）。
	corestream.FirePreToolUseHook = func(_ context.Context, _ string, args any, _ string, _ context.Context) corestream.PreToolUseHookResult {
		updated, _ := args.(map[string]any)
		return corestream.PreToolUseHookResult{UpdatedInput: updated}
	}
	llm := testScriptedLLM(rounds...)
	reasons := []loop.TerminationReason{}
	notices := []string{}
	services := &engine.EngineServices{
		ToolPermissions: &testToolPermissions{headless: true, state: engine.ToolPermissionsState{
			CurrentMode: permissions.PermissionModeDefault,
			Permissions: allowAllPermissions(),
		}},
	}
	util.RunInWorkspaceScope(engine.WithEngineServices(context.Background(), services), dir, func(ctx context.Context) struct{} {
		_, err := corestream.StreamChatResponse(ctx, history, testModel("gpt-4"), llm, context.Background(), &corestream.StreamCallbacks{
			OnToolStart: func(toolName string, toolArgs any, toolCallID string) {
				t.Logf("tool start %s %s: %#v", toolName, toolCallID, toolArgs)
			},
			OnToolError: func(errText string, toolName string) { t.Logf("tool error %s: %s", toolName, errText) },
			OnToolResult: func(result, toolName string, status core.ToolStatus, toolCallID string, toolArgs any) {
				t.Logf("tool result %s %s: %s", toolName, status, result)
			},
			OnTurnTerminated: func(reason loop.TerminationReason, detail *corestream.TurnTerminatedDetail) {
				reasons = append(reasons, reason)
				if detail != nil && detail.Notice != nil {
					notices = append(notices, *detail.Notice)
				} else {
					notices = append(notices, "")
				}
			},
		}, false, nil, nil)
		if err != nil {
			t.Fatalf("stream failed: %v", err)
		}
		return struct{}{}
	})
	return llm, reasons, notices
}

func TestStreamChatResponseVerificationPhase(t *testing.T) {
	t.Run("sends an edited turn back for its pending checks and accepts a pass", func(t *testing.T) {
		dir := verificationWorkspaceWithScripts(t, map[string]string{"test": "node check.mjs"})
		setupTestToolSelection(t, verificationEditTool(), verificationBashTool([]string{"PASS"}, nil))
		llm, reasons, _ := runVerificationStream(t, dir, [][]apis.ChatCompletionChunk{
			verificationEditChunk("call_1", "src/a.ts"),
			{verificationAnswerChunk("Done.")},
			verificationBashChunk("call_2", "npm test"),
			{verificationAnswerChunk("Verified.")},
		})
		for i := 0; i < llm.requestCount(); i++ {
			t.Logf("REQ %d: %s", i, testMessagesText(llm.requestAt(i).Messages))
		}
		if len(reasons) != 1 || reasons[0] != loop.TerminationNoToolCalls {
			t.Fatalf("reasons = %#v", reasons)
		}
		if llm.requestCount() != 4 {
			t.Fatalf("requests = %d, want 4", llm.requestCount())
		}
		if strings.Contains(testMessagesText(llm.requestAt(1).Messages), "have not verified them") {
			t.Fatal("request 2 already carries the verification prompt")
		}
		request2 := testMessagesText(llm.requestAt(2).Messages)
		for _, want := range []string{"have not verified them", "npm run test"} {
			if !strings.Contains(request2, want) {
				t.Fatalf("request 3 = %q, want %q", request2, want)
			}
		}
	})

	t.Run("feeds a failing check's output back and requires a passing rerun", func(t *testing.T) {
		dir := verificationWorkspaceWithScripts(t, map[string]string{"test": "node check.mjs"})
		setupTestToolSelection(t, verificationEditTool(), verificationBashTool([]string{
			"Exit code 1\nFAIL: expected 2", "PASS",
		}, nil))
		llm, reasons, _ := runVerificationStream(t, dir, [][]apis.ChatCompletionChunk{
			verificationEditChunk("call_1", "src/a.ts"),
			verificationBashChunk("call_2", "npm test"),
			{verificationAnswerChunk("It should pass.")},
			verificationBashChunk("call_3", "npm test"),
			{verificationAnswerChunk("It passes now.")},
		})
		if len(reasons) != 1 || reasons[0] != loop.TerminationNoToolCalls {
			t.Fatalf("reasons = %#v", reasons)
		}
		if llm.requestCount() != 5 {
			t.Fatalf("requests = %d, want 5", llm.requestCount())
		}
		failureRequest := testMessagesText(llm.requestAt(3).Messages)
		for _, want := range []string{"do not pass", "FAIL: expected 2"} {
			if !strings.Contains(failureRequest, want) {
				t.Fatalf("request 4 = %q, want %q", failureRequest, want)
			}
		}
	})

	t.Run("fails a check whose command timed out", func(t *testing.T) {
		dir := verificationWorkspaceWithScripts(t, map[string]string{"test": "node check.mjs"})
		timeout := &tools.ToolRunOutcome{
			Status: "timeout",
			Reason: "the command timed out before it reported a result",
		}
		setupTestToolSelection(t, verificationEditTool(), verificationBashTool([]string{
			"running\n\n[Command timed out after 180 seconds of no output.]", "PASS",
		}, []*tools.ToolRunOutcome{timeout, nil}))
		llm, reasons, _ := runVerificationStream(t, dir, [][]apis.ChatCompletionChunk{
			verificationEditChunk("call_1", "src/a.ts"),
			verificationBashChunk("call_2", "npm test"),
			{verificationAnswerChunk("It should pass.")},
			verificationBashChunk("call_3", "npm test"),
			{verificationAnswerChunk("It passes now.")},
		})
		if len(reasons) != 1 || reasons[0] != loop.TerminationNoToolCalls {
			t.Fatalf("reasons = %#v", reasons)
		}
		if llm.requestCount() != 5 {
			t.Fatalf("requests = %d, want 5", llm.requestCount())
		}
		failureRequest := testMessagesText(llm.requestAt(3).Messages)
		for _, want := range []string{"do not pass", "the command timed out before it reported a result"} {
			if !strings.Contains(failureRequest, want) {
				t.Fatalf("request 4 = %q, want %q", failureRequest, want)
			}
		}
	})

	t.Run("ends as verification_failed after the retry budget is spent", func(t *testing.T) {
		dir := verificationWorkspaceWithScripts(t, map[string]string{"test": "node check.mjs"})
		setupTestToolSelection(t, verificationEditTool(), verificationBashTool([]string{"PASS"}, nil))
		llm, reasons, notices := runVerificationStream(t, dir, [][]apis.ChatCompletionChunk{
			verificationEditChunk("call_1", "src/a.ts"),
			{verificationAnswerChunk("Done.")},
			{verificationAnswerChunk("Still done.")},
			{verificationAnswerChunk("Done again.")},
		})
		if len(reasons) != 1 || reasons[0] != loop.TerminationVerificationFailed {
			t.Fatalf("reasons = %#v", reasons)
		}
		if llm.requestCount() != 4 {
			t.Fatalf("requests = %d, want 4", llm.requestCount())
		}
		if len(notices) == 0 || !strings.Contains(notices[0], "checks did not pass") {
			t.Fatalf("notices = %#v", notices)
		}
	})

	t.Run("does nothing for a turn with edits in a project that declares no checks", func(t *testing.T) {
		dir := verificationWorkspaceWithScripts(t, nil)
		setupTestToolSelection(t, verificationEditTool(), verificationBashTool([]string{"PASS"}, nil))
		llm, reasons, _ := runVerificationStream(t, dir, [][]apis.ChatCompletionChunk{
			verificationEditChunk("call_1", "src/a.ts"),
			{verificationAnswerChunk("Done.")},
		})
		if len(reasons) != 1 || reasons[0] != loop.TerminationNoToolCalls {
			t.Fatalf("reasons = %#v", reasons)
		}
		if llm.requestCount() != 2 {
			t.Fatalf("requests = %d, want 2", llm.requestCount())
		}
	})

	t.Run("requires checks again after a passing check followed by another edit", func(t *testing.T) {
		dir := verificationWorkspaceWithScripts(t, map[string]string{"test": "node check.mjs"})
		setupTestToolSelection(t, verificationEditTool(), verificationBashTool([]string{"PASS", "PASS"}, nil))
		llm, reasons, _ := runVerificationStream(t, dir, [][]apis.ChatCompletionChunk{
			verificationEditChunk("call_1", "src/a.ts"),
			verificationBashChunk("call_2", "npm test"),
			verificationEditChunk("call_3", "src/b.ts"),
			{verificationAnswerChunk("Done after the second edit.")},
			verificationBashChunk("call_4", "npm test"),
			{verificationAnswerChunk("Verified.")},
		})
		if len(reasons) != 1 || reasons[0] != loop.TerminationNoToolCalls {
			t.Fatalf("reasons = %#v", reasons)
		}
		if llm.requestCount() != 6 {
			t.Fatalf("requests = %d, want 6", llm.requestCount())
		}
		if !strings.Contains(testMessagesText(llm.requestAt(4).Messages), "have not verified them") {
			t.Fatal("request 5 does not carry the verification prompt")
		}
	})
}
