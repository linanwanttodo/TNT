// HookService 工作区测试：hook 在事件自带的 cwd（例如子 worktree）里运行。
//
// 来源：extensions/cli/src/hooks/HookService.workspace.test.ts
package hooks

import (
	"context"
	"encoding/json"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

func TestHookServiceRunsHookInEventWorkspace(t *testing.T) {
	fixtures := newHookFixture(t)
	childWorktree := t.TempDir()
	service := corehooks.NewHookService()
	state := service.GetState()
	state.Config["PreToolUse"] = []corehooks.HookMatcherGroup{{
		Matcher: "Bash",
		Hooks: []corehooks.HookHandler{{
			Type:    "command",
			Command: fixtures.echoWithProjectDir(`{"dir":"{{projectDir}}"}`),
		}},
	}}

	input := corehooks.PreToolUseInput{
		HookInputBase: corehooks.HookInputBase{
			SessionID:      "session-1",
			TranscriptPath: "",
			Cwd:            childWorktree,
		},
		HookEventName: "PreToolUse",
		ToolName:      "Bash",
		ToolInput:     map[string]any{"command": "pwd"},
		ToolUseID:     "tool-1",
	}
	result := service.FireEvent(context.Background(), input)
	if len(result.Results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(result.Results))
	}
	var echoed map[string]any
	if err := json.Unmarshal([]byte(result.Results[0].Stdout), &echoed); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}
	if echoed["dir"] != childWorktree {
		t.Errorf("hook ran in %v, want %s", echoed["dir"], childWorktree)
	}
}
