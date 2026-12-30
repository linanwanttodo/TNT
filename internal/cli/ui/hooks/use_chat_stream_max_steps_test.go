// 轮次步数预算测试：--max-steps 必须穿过 TUI 到达引擎；未设上限时保持默认（nil）。
//
// 来源：extensions/cli/src/ui/hooks/useChat.stream.maxSteps.test.ts
package hooks

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coreSession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestExecuteStreamingPassesStepBudget(t *testing.T) {
	original := runAgentTurnFn
	t.Cleanup(func() { runAgentTurnFn = original })

	var captured *coreSession.AgentTurnOptions
	runAgentTurnFn = func(options coreSession.AgentTurnOptions) (string, error) {
		copied := options
		captured = &copied
		return "", nil
	}

	maxSteps := 7
	model := &schemas.ModelConfig{Name: "test", Model: "test"}
	err := ExecuteStreaming(ExecuteStreamingOptions{
		ChatHistory:     []core.ChatHistoryItem{},
		Model:           model,
		LlmApi:          stubLLMAPI{},
		Controller:      mustController(t),
		StreamCallbacks: CreateStreamCallbacks(CreateStreamCallbacksOptions{}).StreamCallbacks(),
		MaxSteps:        &maxSteps,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if captured == nil || captured.TurnBudgetLimits == nil || captured.TurnBudgetLimits.MaxSteps == nil {
		t.Fatalf("expected step budget passed, got %+v", captured)
	}
	if *captured.TurnBudgetLimits.MaxSteps != 7 {
		t.Fatalf("expected maxSteps 7, got %d", *captured.TurnBudgetLimits.MaxSteps)
	}
	if captured.Callbacks == nil || captured.Callbacks.OnContent == nil || captured.Callbacks.OnReasoning == nil {
		t.Fatalf("expected callbacks wired")
	}
}

func TestExecuteStreamingLeavesBudgetUnsetWithoutCap(t *testing.T) {
	original := runAgentTurnFn
	t.Cleanup(func() { runAgentTurnFn = original })

	var captured *coreSession.AgentTurnOptions
	runAgentTurnFn = func(options coreSession.AgentTurnOptions) (string, error) {
		copied := options
		captured = &copied
		return "", nil
	}

	model := &schemas.ModelConfig{Name: "test", Model: "test"}
	if err := ExecuteStreaming(ExecuteStreamingOptions{
		ChatHistory:     []core.ChatHistoryItem{},
		Model:           model,
		LlmApi:          stubLLMAPI{},
		Controller:      mustController(t),
		StreamCallbacks: CreateStreamCallbacks(CreateStreamCallbacksOptions{}).StreamCallbacks(),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if captured == nil || captured.TurnBudgetLimits != nil {
		t.Fatalf("expected nil turn budget, got %+v", captured)
	}
}

// stubLLMAPI 满足 apis.BaseLlmApi 的最小空实现（测试不会真正调用它）。
type stubLLMAPI struct{ apis.BaseLlmApi }

func mustController(t *testing.T) *InterruptController {
	t.Helper()
	controller, _ := NewInterruptController()
	return controller
}
