// 默认补全参数的推理字段透传：模型配置默认、会话覆盖与持久化恢复。
//
// 来源：extensions/cli/src/stream/streamChatResponse.types.reasoning.test.ts
package stream_test

import (
	"os"
	"os/exec"
	"reflect"
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func reasoningStrPtr(value string) *string { return &value }

func TestGetDefaultCompletionOptionsReasoningPassthrough(t *testing.T) {
	t.Cleanup(func() { corestream.SetReasoningOverride(nil) })

	t.Run("carries the model's configured reasoning fields", func(t *testing.T) {
		reasoning := true
		effort := "high"
		budget := 4096.0
		options := corestream.GetDefaultCompletionOptions(&schemas.CompletionOptions{
			Reasoning:             &reasoning,
			ReasoningEffort:       &effort,
			ReasoningBudgetTokens: &budget,
		})
		if options.Reasoning == nil || !*options.Reasoning {
			t.Fatalf("reasoning = %v", options.Reasoning)
		}
		if options.ReasoningEffort == nil || *options.ReasoningEffort != "high" {
			t.Fatalf("reasoning_effort = %v", options.ReasoningEffort)
		}
		if options.ReasoningBudgetTokens == nil || *options.ReasoningBudgetTokens != 4096 {
			t.Fatalf("reasoning_budget_tokens = %v", options.ReasoningBudgetTokens)
		}
	})

	t.Run("omits reasoning fields the model config does not set", func(t *testing.T) {
		options := corestream.GetDefaultCompletionOptions(&schemas.CompletionOptions{})
		if options.Reasoning != nil || options.ReasoningEffort != nil || options.ReasoningBudgetTokens != nil {
			t.Fatalf("options = %+v", options)
		}
	})

	t.Run("a session override wins over the model config", func(t *testing.T) {
		corestream.SetReasoningOverride(reasoningStrPtr("low"))
		effort := "high"
		options := corestream.GetDefaultCompletionOptions(&schemas.CompletionOptions{ReasoningEffort: &effort})
		if options.ReasoningEffort == nil || *options.ReasoningEffort != "low" {
			t.Fatalf("reasoning_effort = %v", options.ReasoningEffort)
		}
		if options.Reasoning == nil || !*options.Reasoning {
			t.Fatalf("reasoning = %v", options.Reasoning)
		}
	})

	t.Run("off disables reasoning and drops the effort", func(t *testing.T) {
		corestream.SetReasoningOverride(reasoningStrPtr("off"))
		reasoning := true
		effort := "high"
		options := corestream.GetDefaultCompletionOptions(&schemas.CompletionOptions{
			Reasoning:       &reasoning,
			ReasoningEffort: &effort,
		})
		if options.Reasoning == nil || *options.Reasoning {
			t.Fatalf("reasoning = %v", options.Reasoning)
		}
		if options.ReasoningEffort != nil {
			t.Fatalf("reasoning_effort = %v, want nil", *options.ReasoningEffort)
		}
	})

	t.Run("default falls back to the model config", func(t *testing.T) {
		corestream.SetReasoningOverride(reasoningStrPtr("default"))
		reasoning := true
		effort := "medium"
		options := corestream.GetDefaultCompletionOptions(&schemas.CompletionOptions{
			Reasoning:       &reasoning,
			ReasoningEffort: &effort,
		})
		if options.Reasoning == nil || !*options.Reasoning {
			t.Fatalf("reasoning = %v", options.Reasoning)
		}
		if options.ReasoningEffort == nil || *options.ReasoningEffort != "medium" {
			t.Fatalf("reasoning_effort = %v", options.ReasoningEffort)
		}
	})

	t.Run("restores the persisted choice on the first request", func(t *testing.T) {
		// 懒恢复在每个进程只执行一次；TS 用 vi.resetModules() 得到新模块图。
		// Go 用当前测试二进制起一个干净子进程，等价于全新的进程状态。
		command := exec.Command(os.Args[0], "-test.run=^TestReasoningRestorePersistedHelperProcess$")
		command.Env = append(os.Environ(), "TNT_REASONING_RESTORE_HELPER=1")
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("helper process failed: %v\n%s", err, output)
		}
	})

	t.Run("the override store round-trips through the parser", func(t *testing.T) {
		depths := []string{"off", "low", "medium", "high", "xhigh", "max", "default"}
		for _, depth := range depths {
			corestream.SetReasoningOverride(&depth)
			got := corestream.GetReasoningOverride()
			if got == nil || *got != depth {
				t.Fatalf("override = %v, want %q", got, depth)
			}
		}
		corestream.SetReasoningOverride(nil)
		if !reflect.DeepEqual(corestream.GetReasoningOverride(), (*string)(nil)) {
			t.Fatalf("override after clear = %v, want nil", corestream.GetReasoningOverride())
		}
	})
}

func TestReasoningRestorePersistedHelperProcess(t *testing.T) {
	if os.Getenv("TNT_REASONING_RESTORE_HELPER") != "1" {
		t.Skip("helper process only")
	}
	previous := corestream.ReadSettingsStringHook
	corestream.ReadSettingsStringHook = func(key string) string {
		if key == "reasoningEffort" {
			return "high"
		}
		return ""
	}
	defer func() { corestream.ReadSettingsStringHook = previous }()
	options := corestream.GetDefaultCompletionOptions(&schemas.CompletionOptions{})
	if options.ReasoningEffort == nil || *options.ReasoningEffort != "high" {
		t.Fatalf("reasoning_effort = %v, want high", options.ReasoningEffort)
	}
	corestream.SetReasoningOverride(nil)
}
