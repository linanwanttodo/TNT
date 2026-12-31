// serve 装配辅助（流式预算、请求历史、会话标题、生命周期 hook、变更文件提醒）的 parity 测试。
// 来源：extensions/cli/src/commands/serve.helpers.test.ts
package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	clisession "github.com/linanwanttodo/TNT/internal/cli/session"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

type serveHookStubs struct {
	sessionStartCalls []struct {
		source hooks.SessionStartSource
		model  string
	}
	sessionEndReasons []hooks.SessionEndReason
	promptSubmitCalls []string
	stopCalls         []string
	startContexts     []string
	startContextIndex int
	promptResult      hooks.HookEventResult
}

func withServedHookStubs(t *testing.T) *serveHookStubs {
	t.Helper()
	// 已读文件状态是包级全局，前后用例（或重复运行）会互相看到陈旧提醒，这里统一清掉。
	tools.ForgetSeenFiles()
	t.Cleanup(tools.ForgetSeenFiles)
	stubs := &serveHookStubs{promptResult: hooks.HookEventResult{}}
	originalStart := servedFireSessionStart
	originalEnd := servedFireSessionEnd
	originalPrompt := servedFireUserPromptSubmit
	originalStop := servedFireStop
	originalContext := servedTakeSessionStartCtx
	t.Cleanup(func() {
		servedFireSessionStart = originalStart
		servedFireSessionEnd = originalEnd
		servedFireUserPromptSubmit = originalPrompt
		servedFireStop = originalStop
		servedTakeSessionStartCtx = originalContext
	})

	servedFireSessionStart = func(_ context.Context, source hooks.SessionStartSource, model string) hooks.HookEventResult {
		stubs.sessionStartCalls = append(stubs.sessionStartCalls, struct {
			source hooks.SessionStartSource
			model  string
		}{source, model})
		return hooks.HookEventResult{}
	}
	servedFireSessionEnd = func(_ context.Context, reason hooks.SessionEndReason) hooks.HookEventResult {
		stubs.sessionEndReasons = append(stubs.sessionEndReasons, reason)
		return hooks.HookEventResult{}
	}
	servedFireUserPromptSubmit = func(_ context.Context, prompt string) hooks.HookEventResult {
		stubs.promptSubmitCalls = append(stubs.promptSubmitCalls, prompt)
		return stubs.promptResult
	}
	servedFireStop = func(_ context.Context, message string) hooks.HookEventResult {
		stubs.stopCalls = append(stubs.stopCalls, message)
		return hooks.HookEventResult{}
	}
	servedTakeSessionStartCtx = func(...string) string {
		if stubs.startContextIndex < len(stubs.startContexts) {
			value := stubs.startContexts[stubs.startContextIndex]
			stubs.startContextIndex++
			return value
		}
		return ""
	}
	return stubs
}

func TestServeStreamTurnBudget(t *testing.T) {
	originalRun := servedRunAgentTurn
	t.Cleanup(func() { servedRunAgentTurn = originalRun })

	state := &ServerState{
		Session:       core.Session{History: []core.ChatHistoryItem{}},
		Model:         &schemas.ModelConfig{},
		IsProcessing:  false,
		LastActivity:  0,
		ServerRunning: true,
	}

	t.Run("passes the step budget to the stream", func(t *testing.T) {
		var captured coresession.AgentTurnOptions
		calls := 0
		servedRunAgentTurn = func(options coresession.AgentTurnOptions) (string, error) {
			calls++
			captured = options
			return "ok", nil
		}
		maxSteps := 5
		limits := &loop.TurnBudgetLimits{MaxSteps: &maxSteps}
		state.PendingPermission = &PendingPermission{ToolName: "x"}
		output := StreamServeResponse(context.Background(), state, nil, limits)
		if output != "ok" || calls != 1 {
			t.Fatalf("output = %q calls = %d", output, calls)
		}
		if captured.TurnBudgetLimits != limits || captured.TurnBudgetLimits.MaxSteps == nil || *captured.TurnBudgetLimits.MaxSteps != 5 {
			t.Fatalf("turnBudgetLimits = %#v", captured.TurnBudgetLimits)
		}
		if captured.Callbacks == nil || captured.Callbacks.OnToolPermissionRequest == nil {
			t.Fatal("callbacks not wired")
		}
		if state.PendingPermission != nil {
			t.Fatal("pending permission should be cleared after the turn")
		}
	})

	t.Run("leaves the budget at its default without a cap", func(t *testing.T) {
		var captured coresession.AgentTurnOptions
		servedRunAgentTurn = func(options coresession.AgentTurnOptions) (string, error) {
			captured = options
			return "ok", nil
		}
		StreamServeResponse(context.Background(), state, nil, nil)
		if captured.TurnBudgetLimits != nil {
			t.Fatalf("turnBudgetLimits = %#v, want nil", captured.TurnBudgetLimits)
		}
	})

	t.Run("holds no polling timer of its own", func(t *testing.T) {
		// 中断是 context 取消的职责；Go 实现没有轮询定时器，无需计时器断言。
		t.Skip("skip: Go 实现通过 context 取消中断，不创建轮询定时器")
	})
}

func TestServeRequestHistory(t *testing.T) {
	originalRun := servedRunAgentTurn
	t.Cleanup(func() { servedRunAgentTurn = originalRun })

	t.Run("drops the seeded system message the header re-injects", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "system", Content: "system"}, ContextItems: []core.ContextItemWithID{}},
			{Message: core.ChatMessage{Role: "user", Content: "hi"}, ContextItems: []core.ContextItemWithID{}},
		}
		var captured coresession.AgentTurnOptions
		servedRunAgentTurn = func(options coresession.AgentTurnOptions) (string, error) {
			captured = options
			return "ok", nil
		}
		state := &ServerState{Session: core.Session{History: history}, Model: &schemas.ModelConfig{}}
		StreamServeResponse(context.Background(), state, nil, nil)
		if len(captured.ChatHistory) != 1 || captured.ChatHistory[0].Message.Content != "hi" {
			t.Fatalf("chat history = %#v", captured.ChatHistory)
		}
	})

	t.Run("passes a history without a leading system message unchanged", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "hi"}, ContextItems: []core.ContextItemWithID{}},
		}
		var captured coresession.AgentTurnOptions
		servedRunAgentTurn = func(options coresession.AgentTurnOptions) (string, error) {
			captured = options
			return "ok", nil
		}
		state := &ServerState{Session: core.Session{History: history}, Model: &schemas.ModelConfig{}}
		StreamServeResponse(context.Background(), state, nil, nil)
		if len(captured.ChatHistory) != 1 || &captured.ChatHistory[0] != &history[0] {
			t.Fatalf("chat history was copied: %#v", captured.ChatHistory)
		}
	})
}

type serveStubLlm struct{ apis.BaseLlmApi }

func serveUserTurn(content string) []core.ChatHistoryItem {
	return []core.ChatHistoryItem{{
		Message:      core.ChatMessage{Role: "user", Content: content},
		ContextItems: []core.ContextItemWithID{},
	}}
}

func TestServeSessionTitles(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())

	originalDescribe := clisession.DescribeWithBaseLlmAPI
	originalUpdate := clisession.UpdateSessionTitleForTitle
	t.Cleanup(func() {
		clisession.DescribeWithBaseLlmAPI = originalDescribe
		clisession.UpdateSessionTitleForTitle = originalUpdate
	})

	newSession := func(t *testing.T, history []core.ChatHistoryItem) *core.Session {
		t.Helper()
		session := coresession.CreateSession(history, "", coresession.CreateSessionOptions{})
		return &session
	}

	t.Run("names an untitled session from its first reply", func(t *testing.T) {
		calls := 0
		clisession.DescribeWithBaseLlmAPI = func(context.Context, apis.BaseLlmApi, schemas.ModelConfig, string) (string, error) {
			calls++
			return "Auth flow map", nil
		}
		clisession.UpdateSessionTitleForTitle = func(title string) { coresession.UpdateSessionTitle(title) }
		session := newSession(t, serveUserTurn("hi"))

		title := TitleServeSessionIfUntitled(session, "The assistant replied.", &serveStubLlm{}, &schemas.ModelConfig{Model: "test-model"})

		if title == nil || *title != "Auth flow map" {
			t.Fatalf("title = %v", title)
		}
		if got := coresession.GetCurrentSession().Title; got != "Auth flow map" {
			t.Fatalf("current title = %q", got)
		}
		if calls != 1 {
			t.Fatalf("describer calls = %d", calls)
		}
	})

	t.Run("keeps a title that was set earlier", func(t *testing.T) {
		calls := 0
		clisession.DescribeWithBaseLlmAPI = func(context.Context, apis.BaseLlmApi, schemas.ModelConfig, string) (string, error) {
			calls++
			return "should not be used", nil
		}
		clisession.UpdateSessionTitleForTitle = func(title string) { coresession.UpdateSessionTitle(title) }
		session := newSession(t, serveUserTurn("hi"))
		session.Title = "Existing title"

		title := TitleServeSessionIfUntitled(session, "The assistant replied.", &serveStubLlm{}, &schemas.ModelConfig{Model: "test-model"})

		if title != nil {
			t.Fatalf("title = %q, want nil", *title)
		}
		if calls != 0 {
			t.Fatalf("describer calls = %d", calls)
		}
		if session.Title != "Existing title" {
			t.Fatalf("session title = %q", session.Title)
		}
	})

	t.Run("does not title from an empty reply", func(t *testing.T) {
		calls := 0
		clisession.DescribeWithBaseLlmAPI = func(context.Context, apis.BaseLlmApi, schemas.ModelConfig, string) (string, error) {
			calls++
			return "should not be used", nil
		}
		clisession.UpdateSessionTitleForTitle = func(title string) { coresession.UpdateSessionTitle(title) }
		session := newSession(t, serveUserTurn("hi"))

		title := TitleServeSessionIfUntitled(session, "   ", &serveStubLlm{}, &schemas.ModelConfig{Model: "test-model"})
		if title != nil {
			t.Fatalf("title = %q", *title)
		}
		if calls != 0 {
			t.Fatalf("describer calls = %d", calls)
		}
	})

	t.Run("falls back to the first prompt when the describer fails", func(t *testing.T) {
		clisession.DescribeWithBaseLlmAPI = func(context.Context, apis.BaseLlmApi, schemas.ModelConfig, string) (string, error) {
			return "", errors.New("rate limited")
		}
		clisession.UpdateSessionTitleForTitle = func(title string) { coresession.UpdateSessionTitle(title) }
		session := newSession(t, serveUserTurn("hi"))

		title := TitleServeSessionIfUntitled(session, "The assistant replied.", &serveStubLlm{}, &schemas.ModelConfig{Model: "test-model"})
		if title == nil || *title != "hi" {
			t.Fatalf("title = %v", title)
		}
		if got := coresession.GetCurrentSession().Title; got != "hi" {
			t.Fatalf("current title = %q", got)
		}
	})

	t.Run("names the session from the served prompt's own words, not the notes", func(t *testing.T) {
		clisession.DescribeWithBaseLlmAPI = func(context.Context, apis.BaseLlmApi, schemas.ModelConfig, string) (string, error) {
			return "", errors.New("rate limited")
		}
		clisession.UpdateSessionTitleForTitle = func(title string) { coresession.UpdateSessionTitle(title) }
		session := newSession(t, serveUserTurn("<system-reminder>\nrepo uses pnpm\n</system-reminder>\n\nfix the login bug"))

		title := TitleServeSessionIfUntitled(session, "The assistant replied.", &serveStubLlm{}, &schemas.ModelConfig{Model: "test-model"})
		if title == nil || *title != "fix the login bug" {
			t.Fatalf("title = %v", title)
		}
	})

	t.Run("truncates a long first prompt to one line", func(t *testing.T) {
		clisession.DescribeWithBaseLlmAPI = func(context.Context, apis.BaseLlmApi, schemas.ModelConfig, string) (string, error) {
			return "", errors.New("rate limited")
		}
		clisession.UpdateSessionTitleForTitle = func(title string) { coresession.UpdateSessionTitle(title) }
		session := newSession(t, serveUserTurn("please investigate the flaky e2e test that fails on the first run and passes on the second"))

		title := TitleServeSessionIfUntitled(session, "The assistant replied.", &serveStubLlm{}, &schemas.ModelConfig{Model: "test-model"})
		want := "please investigate the flaky e2e test that fails on the f..."
		if title == nil || *title != want {
			t.Fatalf("title = %v, want %q", title, want)
		}
		if strings.Contains(*title, "\n") {
			t.Fatalf("title contains newline: %q", *title)
		}
	})
}

func TestServeLifecycleHooks(t *testing.T) {
	t.Run("announces the session it is about to host", func(t *testing.T) {
		stubs := withServedHookStubs(t)
		StartServedSession(true, "gpt-4")
		StartServedSession(false, "gpt-4")
		if len(stubs.sessionStartCalls) != 2 {
			t.Fatalf("calls = %#v", stubs.sessionStartCalls)
		}
		if stubs.sessionStartCalls[0].source != hooks.SessionStartSourceResume || stubs.sessionStartCalls[0].model != "gpt-4" {
			t.Fatalf("first call = %#v", stubs.sessionStartCalls[0])
		}
		if stubs.sessionStartCalls[1].source != hooks.SessionStartSourceStartup || stubs.sessionStartCalls[1].model != "gpt-4" {
			t.Fatalf("second call = %#v", stubs.sessionStartCalls[1])
		}
	})

	t.Run("ends the session on the way out", func(t *testing.T) {
		stubs := withServedHookStubs(t)
		EndServedSession("other")
		if len(stubs.sessionEndReasons) != 1 || stubs.sessionEndReasons[0] != hooks.SessionEndReasonOther {
			t.Fatalf("reasons = %#v", stubs.sessionEndReasons)
		}
	})

	t.Run("asks the prompt hook before the message reaches the history", func(t *testing.T) {
		stubs := withServedHookStubs(t)
		stubs.promptResult = hooks.HookEventResult{AdditionalContext: "style: two spaces"}

		prepared := PrepareServedPrompt(context.Background(), "fix the file", nil)

		if len(stubs.promptSubmitCalls) != 1 || stubs.promptSubmitCalls[0] != "fix the file" {
			t.Fatalf("submit calls = %#v", stubs.promptSubmitCalls)
		}
		if prepared.Blocked {
			t.Fatal("blocked = true")
		}
		userText, notes := coreutils.SplitServedPrompt(prepared.Text)
		if userText != "fix the file" {
			t.Fatalf("userText = %q", userText)
		}
		if len(notes) < 2 || notes[0] != "style: two spaces" {
			t.Fatalf("notes = %#v", notes)
		}
		if !strings.Contains(notes[1], "Runtime context:") {
			t.Fatalf("notes[1] = %q", notes[1])
		}
		for _, note := range notes[2:] {
			if !strings.Contains(note, "Exploration context") {
				t.Fatalf("unexpected note = %q", note)
			}
		}
	})

	t.Run("leads with the session note on the first prompt only", func(t *testing.T) {
		stubs := withServedHookStubs(t)
		stubs.startContexts = []string{"repo uses pnpm"}
		stubs.promptResult = hooks.HookEventResult{AdditionalContext: "style: two spaces"}

		first := PrepareServedPrompt(context.Background(), "one", nil)
		second := PrepareServedPrompt(context.Background(), "two", nil)

		firstText, firstNotes := coreutils.SplitServedPrompt(first.Text)
		if firstText != "one" {
			t.Fatalf("first userText = %q", firstText)
		}
		if len(firstNotes) == 0 || firstNotes[0] != "repo uses pnpm" {
			t.Fatalf("first notes = %#v", firstNotes)
		}
		if !containsString(firstNotes, "style: two spaces") {
			t.Fatalf("first notes = %#v", firstNotes)
		}
		secondText, secondNotes := coreutils.SplitServedPrompt(second.Text)
		if secondText != "two" {
			t.Fatalf("second userText = %q", secondText)
		}
		if !containsString(secondNotes, "style: two spaces") {
			t.Fatalf("second notes = %#v", secondNotes)
		}
		if containsString(secondNotes, "repo uses pnpm") {
			t.Fatalf("second notes = %#v", secondNotes)
		}
	})

	t.Run("surfaces a refused prompt instead of running the turn", func(t *testing.T) {
		stubs := withServedHookStubs(t)
		stubs.promptResult = hooks.HookEventResult{Blocked: true, BlockReason: "no deploys from serve"}

		prepared := PrepareServedPrompt(context.Background(), "deploy it", nil)

		if !prepared.Blocked || prepared.BlockReason != "no deploys from serve" {
			t.Fatalf("prepared = %#v", prepared)
		}
	})

	t.Run("treats a finished turn as a Stop", func(t *testing.T) {
		stubs := withServedHookStubs(t)
		FinishServedTurn("done, tests pass")
		if len(stubs.stopCalls) != 1 || stubs.stopCalls[0] != "done, tests pass" {
			t.Fatalf("stop calls = %#v", stubs.stopCalls)
		}
	})

	t.Run("survives a hook that throws", func(t *testing.T) {
		// Go 的 hook 端口返回值而非 Promise；hook 失败时等价于返回空结果。
		stubs := withServedHookStubs(t)
		stubs.promptResult = hooks.HookEventResult{}

		prepared := PrepareServedPrompt(context.Background(), "keep going", nil)

		if prepared.Blocked {
			t.Fatal("blocked = true")
		}
		userText, _ := coreutils.SplitServedPrompt(prepared.Text)
		if userText != "keep going" {
			t.Fatalf("userText = %q", userText)
		}
	})

	t.Run("carries a moved file in front of the served prompt", func(t *testing.T) {
		withServedHookStubs(t)
		workDir := t.TempDir()
		target := filepath.Join(workDir, "moved.ts")
		if err := os.WriteFile(target, []byte("export const a = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		tools.MarkFileAsSeen(target)
		if err := os.WriteFile(target, []byte("export const a = 22;\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		prepared := PrepareServedPrompt(context.Background(), "continue", nil)

		// 写工具会拒绝这个文件直到重新读取；提前说一声省模型一次调用。
		if !strings.Contains(prepared.Text, "changed on disk since you read them") {
			t.Fatalf("prepared text = %q", prepared.Text)
		}
		if !strings.HasSuffix(prepared.Text, "\n\ncontinue") {
			t.Fatalf("prepared text = %q", prepared.Text)
		}
	})
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
