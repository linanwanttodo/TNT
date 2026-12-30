// 模型型 hook 的模型选择测试：prompt/agent 处理器把声明的 model 交给模型端口。
//
// 来源：extensions/cli/src/hooks/hookRunner.agentModel.test.ts
package hooks

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

type modelSelectionCapture struct {
	mu             sync.Mutex
	agentHandlers  []corehooks.HookHandler
	promptHandlers []corehooks.HookHandler
}

func (c *modelSelectionCapture) RunPromptHook(_ context.Context, handler corehooks.HookHandler, _ string) (string, error) {
	c.mu.Lock()
	c.promptHandlers = append(c.promptHandlers, handler)
	c.mu.Unlock()
	return `{"decision":"allow"}`, nil
}

func (c *modelSelectionCapture) RunAgentHook(_ context.Context, handler corehooks.HookHandler, _ string, _ string) (string, error) {
	c.mu.Lock()
	c.agentHandlers = append(c.agentHandlers, handler)
	c.mu.Unlock()
	return `{"decision":"allow"}`, nil
}

func (c *modelSelectionCapture) lastAgent() corehooks.HookHandler {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.agentHandlers) == 0 {
		return corehooks.HookHandler{}
	}
	return c.agentHandlers[len(c.agentHandlers)-1]
}

func (c *modelSelectionCapture) lastPrompt() corehooks.HookHandler {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.promptHandlers) == 0 {
		return corehooks.HookHandler{}
	}
	return c.promptHandlers[len(c.promptHandlers)-1]
}

func setupModelSelectionCapture(t *testing.T) *modelSelectionCapture {
	t.Helper()
	capture := &modelSelectionCapture{}
	corehooks.SetHookLLMPort(capture)
	t.Cleanup(func() { corehooks.SetHookLLMPort(nil) })
	return capture
}

func agentModelInput(workDir string) corehooks.PreToolUseInput {
	return corehooks.PreToolUseInput{
		HookInputBase: corehooks.HookInputBase{
			SessionID:      "sess-1",
			TranscriptPath: filepath.Join(workDir, "transcript.jsonl"),
			Cwd:            workDir,
		},
		HookEventName: "PreToolUse",
		ToolName:      "Bash",
		ToolInput:     map[string]any{"command": "ls"},
		ToolUseID:     "tool-1",
	}
}

func hookWithModel(handlerType, prompt, model string) corehooks.HooksConfig {
	return corehooks.HooksConfig{
		"PreToolUse": {{Matcher: "*", Hooks: []corehooks.HookHandler{{
			Type:   handlerType,
			Prompt: prompt,
			Model:  model,
		}}}},
	}
}

// 处理器契约里 model 对 prompt/agent 两类都有效；agent 路径最关键：
// 让对抗性检查落到错误的模型上，成本与结果质量都会变。
// 模型解析（ModelService / subagent 执行器）尚未迁入，核心层负责把声明的 model 原样交给端口。
func TestAgentHookModelSelectionRunsOnTheNamedModel(t *testing.T) {
	workDir := t.TempDir()
	capture := setupModelSelectionCapture(t)

	corehooks.RunHooks(
		hookWithModel("agent", "verify $ARGUMENTS", "cheap-model"),
		agentModelInput(workDir), workDir, nil, context.Background(),
	)

	if got := capture.lastAgent().Model; got != "cheap-model" {
		t.Fatalf("agent hook model = %q, want cheap-model", got)
	}
}

// TS 里这条断言模型端口把未配置的名字回退到会话模型并记录 "model not found"；
// 回退逻辑属于 ModelService / subagent 执行器（未迁入），核心层保留原名交给端口解析。
func TestAgentHookModelSelectionForwardsUnknownModelName(t *testing.T) {
	workDir := t.TempDir()
	capture := setupModelSelectionCapture(t)

	corehooks.RunHooks(
		hookWithModel("agent", "verify $ARGUMENTS", "not-configured"),
		agentModelInput(workDir), workDir, nil, context.Background(),
	)

	if got := capture.lastAgent().Model; got != "not-configured" {
		t.Fatalf("agent hook model = %q, want not-configured", got)
	}
}

func TestAgentHookModelSelectionUsesSessionModelWhenHookNamesNone(t *testing.T) {
	workDir := t.TempDir()
	capture := setupModelSelectionCapture(t)

	corehooks.RunHooks(
		hookWithModel("agent", "verify $ARGUMENTS", ""),
		agentModelInput(workDir), workDir, nil, context.Background(),
	)

	if got := capture.lastAgent().Model; got != "" {
		t.Fatalf("agent hook model = %q, want empty (session model)", got)
	}
}

func TestPromptHookModelSelectionKeepsRequestedModelId(t *testing.T) {
	workDir := t.TempDir()
	capture := setupModelSelectionCapture(t)

	corehooks.RunHooks(
		hookWithModel("prompt", "check $ARGUMENTS", "cheap-model"),
		agentModelInput(workDir), workDir, nil, context.Background(),
	)

	if got := capture.lastPrompt().Model; got != "cheap-model" {
		t.Fatalf("prompt hook model = %q, want cheap-model", got)
	}
}
