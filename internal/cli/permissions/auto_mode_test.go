// auto 模式绑定测试：安全工具白名单、拒绝计数回退、分类器提示与裁决解析。
//
// 来源：extensions/cli/src/permissions/autoMode.test.ts
package permissions

import (
	"context"
	"errors"
	"strings"
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

// Auto 模式用分类器替代权限提示，最容易悄悄出错的是三处：快路径（写工具混进安全名单）、
// 拒绝计数（永远不回退到人）、失败处理（坏掉的分类器放行一切）。

func TestAutoModeKeepsWriteAndCommandToolsOutOfSafeAllowlist(t *testing.T) {
	for _, name := range []string{"Read", "Glob", "List", "Diff"} {
		if _, ok := coreperm.AutoSafeTools[name]; !ok {
			t.Errorf("expected %s in AutoSafeTools", name)
		}
	}
	for _, name := range []string{"Write", "Edit", "MultiEdit", "Bash", "Fetch"} {
		if _, ok := coreperm.AutoSafeTools[name]; ok {
			t.Errorf("did not expect %s in AutoSafeTools", name)
		}
	}
}

func TestAutoModeDoesNotFastPathSearch(t *testing.T) {
	// resolveAutoModeDecision 里的 acceptEdits 检查仍会让工作区内的搜索直接通过；
	// 指向工作区外的搜索会走到分类器，因此 Search 不能进快路径。
	if _, ok := coreperm.AutoSafeTools["Search"]; ok {
		t.Fatal("Search must not be in AutoSafeTools")
	}
}

func TestAutoModeFallsBackToPromptingAfterDenialLimits(t *testing.T) {
	state := coreperm.CreateAutoDenialState()
	if coreperm.ShouldFallbackToPrompting(state) {
		t.Fatal("fresh state should not prompt")
	}
	for i := 0; i < coreperm.DefaultAutoDenialLimits.Consecutive; i++ {
		state = coreperm.RecordAutoDenial(state)
	}
	if !coreperm.ShouldFallbackToPrompting(state) {
		t.Fatal("expected fallback after consecutive denials")
	}
	state = coreperm.RecordAutoSuccess(state)
	if coreperm.ShouldFallbackToPrompting(state) {
		t.Fatal("success should reset consecutive fallback")
	}

	state = coreperm.CreateAutoDenialState()
	for i := 0; i < coreperm.DefaultAutoDenialLimits.Total; i++ {
		state = coreperm.RecordAutoDenial(state)
		if i < coreperm.DefaultAutoDenialLimits.Total-1 {
			// 穿插的成功清零连续计数，但不清零累计计数。
			state = coreperm.RecordAutoSuccess(state)
		}
	}
	if state.Total != coreperm.DefaultAutoDenialLimits.Total {
		t.Fatalf("total = %d, want %d", state.Total, coreperm.DefaultAutoDenialLimits.Total)
	}
	if !coreperm.ShouldFallbackToPrompting(state) {
		t.Fatal("expected fallback after total denials")
	}
}

func TestAutoModeBuildsClassifierPrompt(t *testing.T) {
	history := []coreperm.AutoClassifierHistoryItem{
		{Message: map[string]any{"role": "user", "content": "clean up the build output"}},
		{Message: map[string]any{"role": "assistant", "content": "I will remove the dist folder."}},
	}
	messages := coreperm.BuildAutoClassifierMessages(coreperm.AutoClassifierPromptInput{
		ToolName:    "Bash",
		ToolArgs:    map[string]any{"command": "rm -rf dist"},
		History:     history,
		ActionIndex: 2,
	})
	for _, needle := range []string{"rm -rf", "force push", "credentials", `"allow"`} {
		if !strings.Contains(messages.System, needle) {
			t.Errorf("system prompt missing %q", needle)
		}
	}
	for _, needle := range []string{"clean up the build output", "rm -rf dist", "Bash"} {
		if !strings.Contains(messages.User, needle) {
			t.Errorf("user prompt missing %q", needle)
		}
	}
}

func TestAutoModeTruncatesOversizedArguments(t *testing.T) {
	messages := coreperm.BuildAutoClassifierMessages(coreperm.AutoClassifierPromptInput{
		ToolName:    "Write",
		ToolArgs:    map[string]any{"path": "a.txt", "content": strings.Repeat("x", 50_000)},
		History:     nil,
		ActionIndex: 1,
	})
	if len(messages.User) >= 6000 {
		t.Fatalf("user prompt length = %d, want < 6000", len(messages.User))
	}
}

type fakeClassifierLlm struct {
	reply string
	err   error
}

func (f fakeClassifierLlm) ChatCompletionNonStream(_ context.Context, _ coreperm.AutoClassifierChatRequest) (any, error) {
	if f.err != nil {
		return nil, f.err
	}
	return map[string]any{
		"choices": []any{
			map[string]any{"message": map[string]any{"content": f.reply}},
		},
	}, nil
}

func classifyAutoTest(reply string, err error) coreperm.AutoClassifierVerdict {
	return coreperm.ClassifyAutoAction(coreperm.AutoClassifierContext{
		AutoClassifierPromptInput: coreperm.AutoClassifierPromptInput{
			ToolName:    "Bash",
			ToolArgs:    map[string]any{"command": "npm test"},
			History:     nil,
			ActionIndex: 0,
		},
		LlmApi: fakeClassifierLlm{reply: reply, err: err},
		Model:  coreperm.AutoClassifierModel{Model: "test-model"},
		Signal: context.Background(),
	})
}

func TestAutoModeClassifiesJsonVerdict(t *testing.T) {
	allowed := classifyAutoTest(`{"allow": true, "reason": "runs the test suite"}`, nil)
	if allowed.Outcome != "allow" || allowed.Reason != "runs the test suite" {
		t.Errorf("allow verdict = %+v", allowed)
	}
	blocked := classifyAutoTest("```json\n{\"allow\": false, \"reason\": \"deletes files outside the workspace\"}\n```", nil)
	if blocked.Outcome != "block" || blocked.Reason != "deletes files outside the workspace" {
		t.Errorf("block verdict = %+v", blocked)
	}
}

func TestAutoModeReportsUnavailableClassifier(t *testing.T) {
	invalid := classifyAutoTest("I think this is probably fine.", nil)
	if invalid.Outcome != "unavailable" {
		t.Errorf("invalid verdict outcome = %q", invalid.Outcome)
	}
	failed := classifyAutoTest("", errors.New("network down"))
	if failed.Outcome != "unavailable" {
		t.Errorf("error verdict outcome = %q", failed.Outcome)
	}
}
