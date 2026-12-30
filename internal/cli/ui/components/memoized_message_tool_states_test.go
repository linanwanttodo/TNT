// MemoizedMessage 工具状态签名测试：状态、参数与输出到达都会改变签名，
// 输出正文不进入签名，超大结果也不增加开销。
//
// 来源：extensions/cli/src/ui/components/MemoizedMessage.toolStates.test.ts
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func toolStateFixture(status string, args any, output []core.ContextItem) core.ToolCallState {
	if status == "" {
		status = "generated"
	}
	if args == nil {
		args = map[string]any{"command": "ls"}
	}
	return core.ToolCallState{
		ToolCallID: "call-1",
		ToolCall: core.ToolCall{
			ID:   "call-1",
			Type: "function",
			Function: core.ToolCallFunction{
				Name:      "Bash",
				Arguments: `{"command":"ls"}`,
			},
		},
		Status:     status,
		ParsedArgs: args,
		Output:     output,
	}
}

func TestToolStateSignature(t *testing.T) {
	t.Run("says nothing changed for the same state", func(t *testing.T) {
		if ToolStateSignature([]core.ToolCallState{toolStateFixture("", nil, nil)}) !=
			ToolStateSignature([]core.ToolCallState{toolStateFixture("", nil, nil)}) {
			t.Fatal("identical states should have identical signatures")
		}
	})

	t.Run("notices the status a running tool moves through", func(t *testing.T) {
		before := ToolStateSignature([]core.ToolCallState{toolStateFixture("", nil, nil)})
		after := ToolStateSignature([]core.ToolCallState{toolStateFixture("done", nil, nil)})
		if before == after {
			t.Fatal("status change should change the signature")
		}
	})

	t.Run("notices arguments that arrive in pieces", func(t *testing.T) {
		partial := ToolStateSignature([]core.ToolCallState{toolStateFixture("", map[string]any{}, nil)})
		whole := ToolStateSignature([]core.ToolCallState{toolStateFixture("", map[string]any{"command": "ls"}, nil)})
		if partial == whole {
			t.Fatal("argument change should change the signature")
		}
	})

	t.Run("notices a result arriving without reading the result", func(t *testing.T) {
		before := ToolStateSignature([]core.ToolCallState{toolStateFixture("", nil, nil)})
		secret := "the finished message from the tool"
		after := ToolStateSignature([]core.ToolCallState{toolStateFixture("done", nil, []core.ContextItem{{
			Content: secret,
		}})})
		if before == after {
			t.Fatal("result arrival should change the signature")
		}
		if strings.Contains(after, "finished message") {
			t.Fatalf("signature leaked the result body: %q", after)
		}
	})

	t.Run("costs the same for a huge result as for a small one", func(t *testing.T) {
		small := ToolStateSignature([]core.ToolCallState{toolStateFixture("", nil, []core.ContextItem{{Content: "a"}})})
		huge := ToolStateSignature([]core.ToolCallState{toolStateFixture("", nil, []core.ContextItem{{Content: strings.Repeat("x", 2_000_000)}})})
		if len(small) >= 200 {
			t.Fatalf("small signature too long: %d", len(small))
		}
		if strings.Contains(huge, "xxxxxx") {
			t.Fatal("huge signature leaked output text")
		}
	})
}
