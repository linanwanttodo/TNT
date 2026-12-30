// 评审模型选择与回退的 parity 测试。
// 来源：extensions/cli/src/commands/review/reviewModel.test.ts
package review

import (
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func TestResolveReviewModelState(t *testing.T) {
	originalFind := FindModelByName
	originalWarn := reviewModelWarn
	t.Cleanup(func() {
		FindModelByName = originalFind
		reviewModelWarn = originalWarn
	})

	warns := make([]string, 0)
	sessionState := ReadyModelState{
		LlmAPI: "session-api",
		Model:  &schemas.ModelConfig{Name: "session-model", Model: "gpt-x"},
	}

	FindModelByName = func(_ ReadyModelState, name string) *ReadyModelState {
		if name == "cheap-model" {
			return &ReadyModelState{
				LlmAPI: "cheap-api",
				Model:  &schemas.ModelConfig{Name: "cheap-model", Model: "haiku"},
			}
		}
		return nil
	}
	reviewModelWarn = func(message string, _ map[string]any) { warns = append(warns, message) }

	t.Run("runs on the session model when nothing was asked for", func(t *testing.T) {
		warns = warns[:0]
		state := ResolveReviewModelState(sessionState, "")
		if !reflect.DeepEqual(state, sessionState) {
			t.Fatalf("state = %#v", state)
		}
		if len(warns) != 0 {
			t.Fatalf("warns = %#v", warns)
		}
	})

	t.Run("runs on the named model when the configuration has it", func(t *testing.T) {
		warns = warns[:0]
		state := ResolveReviewModelState(sessionState, "cheap-model")
		if state.LlmAPI == sessionState.LlmAPI {
			t.Fatal("expected the named model's api")
		}
		if state.Model.Name != "cheap-model" {
			t.Fatalf("model name = %q", state.Model.Name)
		}
		if len(warns) != 0 {
			t.Fatalf("warns = %#v", warns)
		}
	})

	t.Run("falls back to the session model and says which name missed", func(t *testing.T) {
		warns = warns[:0]
		state := ResolveReviewModelState(sessionState, "ghost-model")
		// 名字写错不能终止评审：代价超出预期，日志是唯一说明。
		if !reflect.DeepEqual(state, sessionState) {
			t.Fatalf("state = %#v", state)
		}
		if len(warns) != 1 {
			t.Fatalf("warns = %#v", warns)
		}
		if !strings.Contains(warns[0], "ghost-model") {
			t.Fatalf("warn = %q", warns[0])
		}
	})
}
