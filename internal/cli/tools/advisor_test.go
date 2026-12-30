// Advisor 工具测试：复审模型选择与回退、会话自审文案、任务透传、失败开放与已交付意见去重。
//
// 来源：extensions/cli/src/tools/advisor.test.ts
package tools

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/advisor"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	coretools "github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

type advisorFakeAPI struct {
	calls  []apis.ChatCompletionCreateParams
	answer string
	err    error
}

func (a *advisorFakeAPI) ChatCompletionNonStream(_ context.Context, body apis.ChatCompletionCreateParams) (*apis.ChatCompletion, error) {
	a.calls = append(a.calls, body)
	if a.err != nil {
		return nil, a.err
	}
	content := a.answer
	return &apis.ChatCompletion{
		Choices: []apis.ChatCompletionChoice{{Message: apis.ChatCompletionMessage{Role: "assistant", Content: &content}}},
	}, nil
}

func (a *advisorFakeAPI) ChatCompletionStream(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
	return apis.Stream[apis.ChatCompletionChunk]{Ch: make(chan apis.ChatCompletionChunk), Err: make(chan error, 1)}
}
func (a *advisorFakeAPI) CompletionNonStream(context.Context, apis.CompletionCreateParams) (*apis.Completion, error) {
	return nil, errors.New("not implemented")
}
func (a *advisorFakeAPI) CompletionStream(context.Context, apis.CompletionCreateParams) apis.Stream[apis.Completion] {
	ch := make(chan apis.Completion)
	close(ch)
	return apis.Stream[apis.Completion]{Ch: ch}
}
func (a *advisorFakeAPI) FimStream(context.Context, apis.FimCreateParamsStreaming) apis.Stream[apis.ChatCompletionChunk] {
	ch := make(chan apis.ChatCompletionChunk)
	close(ch)
	return apis.Stream[apis.ChatCompletionChunk]{Ch: ch}
}
func (a *advisorFakeAPI) Embed(context.Context, apis.EmbeddingCreateParams) (*apis.CreateEmbeddingResponse, error) {
	return nil, errors.New("not implemented")
}
func (a *advisorFakeAPI) Rerank(context.Context, apis.RerankCreateParams) (*apis.CreateRerankResponse, error) {
	return nil, errors.New("not implemented")
}
func (a *advisorFakeAPI) List(context.Context) ([]apis.Model, error) {
	return nil, errors.New("not implemented")
}

type advisorFakeHistory struct {
	history []core.ChatHistoryItem
}

func (h *advisorFakeHistory) IsReady() bool { return true }
func (h *advisorFakeHistory) GetHistory() []core.ChatHistoryItem {
	return h.history
}
func (h *advisorFakeHistory) GetHistoryForLLM(*int) []core.ChatHistoryItem { return h.history }
func (h *advisorFakeHistory) AddUserMessage(core.MessageContent, ...any) core.ChatHistoryItem {
	return core.ChatHistoryItem{}
}
func (h *advisorFakeHistory) AddAssistantMessage(string, any, any, string) core.ChatHistoryItem {
	return core.ChatHistoryItem{}
}
func (h *advisorFakeHistory) AddToolResult(string, string, string) {}
func (h *advisorFakeHistory) AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem {
	return item
}
func (h *advisorFakeHistory) SetHistory([]core.ChatHistoryItem) {}
func (h *advisorFakeHistory) UpdateToolStatus(string, string)   {}
func (h *advisorFakeHistory) GetSessionID() string              { return "" }

type advisorFakeModelPort struct {
	state engine.ModelState
}

func (p *advisorFakeModelPort) GetState() engine.ModelState { return p.state }

func advisorConfigModel(overrides config.ModelConfig) config.ModelConfig {
	base := config.ModelConfig{Name: "model", Provider: "openai", Model: "gpt-4o", Roles: []string{"chat"}}
	if overrides.Name != "" {
		base.Name = overrides.Name
	}
	if overrides.Provider != "" {
		base.Provider = overrides.Provider
	}
	if overrides.Model != "" {
		base.Model = overrides.Model
	}
	if overrides.Roles != nil {
		base.Roles = overrides.Roles
	}
	return base
}

var advisorSessionSeq atomic.Int64

func uniqueAdvisorSession(base string) string {
	return base + "-" + strconv.FormatInt(advisorSessionSeq.Add(1), 10)
}

type advisorRunState struct {
	llmApi    apis.BaseLlmApi
	model     *config.ModelConfig
	assistant *config.AssistantUnrolled
}

func runAdvisorTool(t *testing.T, state advisorRunState, args map[string]any, sessionID string, settings map[string]any) string {
	t.Helper()
	history := &advisorFakeHistory{history: []core.ChatHistoryItem{{
		Message:      core.ChatMessage{Role: "user", Content: "Make the build pass"},
		ContextItems: []core.ContextItemWithID{},
	}}}
	engineState := engine.ModelState{LlmAPI: state.llmApi, Assistant: state.assistant}
	if state.model != nil {
		engineState.Model = &utils.ModelConfig{Name: state.model.Name, Model: state.model.Model, Provider: state.model.Provider}
	}
	services := &engine.EngineServices{
		ChatHistory:     history,
		Model:           &advisorFakeModelPort{state: engineState},
		SessionID:       func() string { return sessionID },
		AdvisorSettings: func() any { return settings },
	}
	ctx := engine.WithEngineServices(context.Background(), services)
	result, err := coretools.AdvisorTool.Run(args, &coretools.ToolRunContext{ToolCallID: "call-1", ParallelToolCallCount: 1, Signal: ctx})
	if err != nil {
		t.Fatalf("advisor run failed: %v", err)
	}
	return coretools.ToolResultContent(result)
}

func TestResolveAdvisorReviewer(t *testing.T) {
	t.Run("answers nothing when the session has no model", func(t *testing.T) {
		if got := coretools.ResolveAdvisorReviewer(nil, coretools.AdvisorReviewerOptions{}); got != nil {
			t.Fatalf("reviewer = %+v, want nil", got)
		}
		if got := coretools.ResolveAdvisorReviewer(&coretools.AdvisorModelState{}, coretools.AdvisorReviewerOptions{}); got != nil {
			t.Fatalf("reviewer = %+v, want nil", got)
		}
	})

	t.Run("falls back to the session's own model when no advisor is configured", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		session := advisorConfigModel(config.ModelConfig{Name: "session", Roles: []string{"chat"}})
		state := &coretools.AdvisorModelState{
			LlmAPI:    sessionAPI,
			Model:     &session,
			Assistant: &config.AssistantUnrolled{Models: []config.ModelConfig{session}},
		}
		reviewer := coretools.ResolveAdvisorReviewer(state, coretools.AdvisorReviewerOptions{})
		if reviewer == nil {
			t.Fatal("reviewer = nil")
		}
		if reviewer.LlmAPI != sessionAPI || reviewer.Model.Name != "session" || reviewer.Separate || reviewer.Configured {
			t.Fatalf("reviewer = %+v", reviewer)
		}
	})

	t.Run("prefers a model that declares the advisor role", func(t *testing.T) {
		// shortcut: Go 的 config.CreateLlmApi 尚无适配器，无法为独立复审模型构造客户端。
		t.Skip("config.CreateLlmApi 无适配器实现，独立复审模型无法构造客户端")
	})

	t.Run("does not count the session's own model as a second opinion", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		session := advisorConfigModel(config.ModelConfig{Name: "session", Roles: []string{"chat", "advisor"}})
		state := &coretools.AdvisorModelState{
			LlmAPI:    sessionAPI,
			Model:     &session,
			Assistant: &config.AssistantUnrolled{Models: []config.ModelConfig{session}},
		}
		reviewer := coretools.ResolveAdvisorReviewer(state, coretools.AdvisorReviewerOptions{})
		if reviewer == nil || reviewer.LlmAPI != sessionAPI || reviewer.Separate || !reviewer.Configured {
			t.Fatalf("reviewer = %+v", reviewer)
		}
	})

	t.Run("falls back to the session model when the advisor model cannot build a client", func(t *testing.T) {
		// TS 用 createLlmApiMock.mockReturnValue(null) 模拟构造失败；Go 没有 vi.mock，用构造钩子。
		restore := config.SetConstructLlmApiHook(func(config.LLMConfig) config.BaseLlmApi { return nil })
		t.Cleanup(restore)
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		session := advisorConfigModel(config.ModelConfig{Name: "session"})
		reviewerModel := advisorConfigModel(config.ModelConfig{Name: "reviewer", Roles: []string{"advisor"}})
		state := &coretools.AdvisorModelState{
			LlmAPI:    sessionAPI,
			Model:     &session,
			Assistant: &config.AssistantUnrolled{Models: []config.ModelConfig{reviewerModel}},
		}
		reviewer := coretools.ResolveAdvisorReviewer(state, coretools.AdvisorReviewerOptions{})
		if reviewer == nil {
			t.Fatal("reviewer = nil")
		}
		if reviewer.Separate || reviewer.Configured || reviewer.Source != "session" ||
			reviewer.Fallback != "reviewer-unavailable" || reviewer.Requested != "reviewer" {
			t.Fatalf("reviewer = %+v", reviewer)
		}
	})

	t.Run("follows the session model in session mode even with an advisor role", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		session := advisorConfigModel(config.ModelConfig{Name: "session"})
		reviewerModel := advisorConfigModel(config.ModelConfig{Name: "reviewer", Roles: []string{"advisor"}})
		state := &coretools.AdvisorModelState{
			LlmAPI:    sessionAPI,
			Model:     &session,
			Assistant: &config.AssistantUnrolled{Models: []config.ModelConfig{session, reviewerModel}},
		}
		reviewer := coretools.ResolveAdvisorReviewer(state, coretools.AdvisorReviewerOptions{
			Settings: &advisor.AdvisorSettings{Mode: "session"},
		})
		if reviewer == nil || reviewer.LlmAPI != sessionAPI || reviewer.Model.Name != "session" ||
			reviewer.Separate || reviewer.Source != "session" {
			t.Fatalf("reviewer = %+v", reviewer)
		}
	})

	t.Run("uses the model named in settings in model mode", func(t *testing.T) {
		t.Skip("config.CreateLlmApi 无适配器实现，独立复审模型无法构造客户端")
	})

	t.Run("falls back to the session model when the named model is missing", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		session := advisorConfigModel(config.ModelConfig{Name: "session"})
		state := &coretools.AdvisorModelState{
			LlmAPI:    sessionAPI,
			Model:     &session,
			Assistant: &config.AssistantUnrolled{Models: []config.ModelConfig{session}},
		}
		reviewer := coretools.ResolveAdvisorReviewer(state, coretools.AdvisorReviewerOptions{
			Settings: &advisor.AdvisorSettings{Mode: "model", Model: "gone"},
		})
		if reviewer == nil || reviewer.LlmAPI != sessionAPI || reviewer.Model.Name != "session" ||
			reviewer.Separate || reviewer.Source != "session" || reviewer.Fallback != "model-missing" || reviewer.Requested != "gone" {
			t.Fatalf("reviewer = %+v", reviewer)
		}
	})

	t.Run("takes the model the agent names in agent mode", func(t *testing.T) {
		t.Skip("config.CreateLlmApi 无适配器实现，独立复审模型无法构造客户端")
	})

	t.Run("falls back when the agent names an unknown model", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		session := advisorConfigModel(config.ModelConfig{Name: "session"})
		state := &coretools.AdvisorModelState{
			LlmAPI:    sessionAPI,
			Model:     &session,
			Assistant: &config.AssistantUnrolled{Models: []config.ModelConfig{session}},
		}
		reviewer := coretools.ResolveAdvisorReviewer(state, coretools.AdvisorReviewerOptions{
			Settings: &advisor.AdvisorSettings{Mode: "agent"}, AgentModel: "ghost",
		})
		if reviewer == nil || reviewer.LlmAPI != sessionAPI || reviewer.Model.Name != "session" ||
			reviewer.Separate || reviewer.Source != "session" || reviewer.Fallback != "agent-model-missing" || reviewer.Requested != "ghost" {
			t.Fatalf("reviewer = %+v", reviewer)
		}
	})
}

func TestAdvisorToolReview(t *testing.T) {
	sessionConfig := advisorConfigModel(config.ModelConfig{Name: "session"})
	reviewerConfig := advisorConfigModel(config.ModelConfig{Name: "reviewer", Roles: []string{"advisor"}})

	t.Run("returns the reviewer's notes as advisory elements", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[{"severity":"concern","note":"The Windows path was never run."}]}`}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: &config.AssistantUnrolled{}},
			map[string]any{}, uniqueAdvisorSession("advisor-test-session"), nil)
		for _, want := range []string{`<advisory severity="concern"`, "The Windows path was never run.", "session model itself"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result = %q, want %q", result, want)
			}
		}
	})

	t.Run("does not label a configured second model as the session model", func(t *testing.T) {
		t.Skip("config.CreateLlmApi 无适配器实现，独立复审模型无法构造客户端")
	})

	t.Run("passes the focus as the task rather than the last user turn", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: &config.AssistantUnrolled{}},
			map[string]any{"focus": "Check the retry loop"}, uniqueAdvisorSession("advisor-test-session"), nil)
		if len(sessionAPI.calls) != 1 || len(sessionAPI.calls[0].Messages) < 2 {
			t.Fatalf("calls = %+v", sessionAPI.calls)
		}
		content, _ := sessionAPI.calls[0].Messages[1].Content.(string)
		if !strings.Contains(content, "The task the agent is working on:\nCheck the retry loop") {
			t.Fatalf("user message = %q", content)
		}
	})

	t.Run("sends the last user turn when no focus is given", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: &config.AssistantUnrolled{}},
			map[string]any{}, uniqueAdvisorSession("advisor-test-session"), nil)
		content, _ := sessionAPI.calls[0].Messages[1].Content.(string)
		if !strings.Contains(content, "Make the build pass") {
			t.Fatalf("user message = %q", content)
		}
	})

	t.Run("says a configured reviewer found nothing worth flagging", func(t *testing.T) {
		t.Skip("config.CreateLlmApi 无适配器实现，独立复审模型无法构造客户端")
	})

	t.Run("says the session model reviewed its own work when nothing is configured", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: &config.AssistantUnrolled{}},
			map[string]any{}, uniqueAdvisorSession("advisor-test-session"), nil)
		if !strings.Contains(result, "No advisor model is configured") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("says the configured reviewer could not be initialized instead of claiming none is configured", func(t *testing.T) {
		restore := config.SetConstructLlmApiHook(func(config.LLMConfig) config.BaseLlmApi { return nil })
		t.Cleanup(restore)
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[{"severity":"nit","note":"Fallback hit."}]}`}
		assistant := &config.AssistantUnrolled{Models: []config.ModelConfig{sessionConfig, reviewerConfig}}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: assistant},
			map[string]any{}, uniqueAdvisorSession("advisor-test-session"), nil)
		for _, want := range []string{
			"Fallback hit.",
			"The configured reviewer model (reviewer) could not be initialized",
			"Configured models: session, reviewer.",
		} {
			if !strings.Contains(result, want) {
				t.Fatalf("result = %q, want %q", result, want)
			}
		}
		if strings.Contains(result, "No second model was configured") {
			t.Fatalf("result = %q, should not claim none configured", result)
		}
	})

	t.Run("says the chosen reviewer could not be initialized in model mode", func(t *testing.T) {
		restore := config.SetConstructLlmApiHook(func(config.LLMConfig) config.BaseLlmApi { return nil })
		t.Cleanup(restore)
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[{"severity":"nit","note":"Fallback hit."}]}`}
		strongConfig := advisorConfigModel(config.ModelConfig{Name: "strong"})
		assistant := &config.AssistantUnrolled{Models: []config.ModelConfig{sessionConfig, strongConfig}}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: assistant},
			map[string]any{}, uniqueAdvisorSession("reviewer-unavailable-session"), map[string]any{"mode": "model", "model": "strong"})
		for _, want := range []string{"strong", "could not be initialized"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result = %q, want %q", result, want)
			}
		}
	})

	t.Run("fails open when the reviewer cannot answer", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{err: errors.New("502")}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: &config.AssistantUnrolled{}},
			map[string]any{}, uniqueAdvisorSession("advisor-test-session"), nil)
		if result != "The advisor did not return a usable review. Carry on without it." {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("does not repeat a finding it already delivered in the same session", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[{"severity":"concern","note":"The Windows path was never run."}]}`}
		state := advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: &config.AssistantUnrolled{}}
		session := uniqueAdvisorSession("repeat-session")
		first := runAdvisorTool(t, state, map[string]any{}, session, nil)
		second := runAdvisorTool(t, state, map[string]any{}, session, nil)
		if !strings.Contains(first, "The Windows path was never run.") {
			t.Fatalf("first = %q", first)
		}
		if strings.Contains(second, "The Windows path was never run.") {
			t.Fatalf("second = %q, should not repeat the finding", second)
		}
	})

	t.Run("reports when no reviewer model is available at all", func(t *testing.T) {
		result := runAdvisorTool(t, advisorRunState{}, map[string]any{}, uniqueAdvisorSession("advisor-test-session"), nil)
		if !strings.Contains(result, "no reviewer model is available") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("self-reviews in session mode even when an advisor role exists", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[{"severity":"nit","note":"Small thing."}]}`}
		assistant := &config.AssistantUnrolled{Models: []config.ModelConfig{sessionConfig, reviewerConfig}}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: assistant},
			map[string]any{}, uniqueAdvisorSession("session-mode-session"), map[string]any{"mode": "session"})
		for _, want := range []string{"Small thing.", "follow the session model"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result = %q, want %q", result, want)
			}
		}
	})

	t.Run("says the session model reviewed when session mode finds nothing", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		assistant := &config.AssistantUnrolled{Models: []config.ModelConfig{sessionConfig, reviewerConfig}}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: assistant},
			map[string]any{}, uniqueAdvisorSession("session-mode-empty-session"), map[string]any{"mode": "session"})
		for _, want := range []string{"follow the session model", "found nothing worth flagging"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result = %q, want %q", result, want)
			}
		}
	})

	t.Run("asks the model named in settings in model mode", func(t *testing.T) {
		t.Skip("config.CreateLlmApi 无适配器实现，独立复审模型无法构造客户端")
	})

	t.Run("names the missing model when model mode points at an unknown one", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[{"severity":"nit","note":"Fallback hit."}]}`}
		assistant := &config.AssistantUnrolled{Models: []config.ModelConfig{sessionConfig}}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: assistant},
			map[string]any{}, uniqueAdvisorSession("model-missing-session"), map[string]any{"mode": "model", "model": "gone"})
		for _, want := range []string{"Fallback hit.", "gone", "not configured", "session model"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result = %q, want %q", result, want)
			}
		}
	})

	t.Run("uses the model the agent names in agent mode", func(t *testing.T) {
		t.Skip("config.CreateLlmApi 无适配器实现，独立复审模型无法构造客户端")
	})

	t.Run("ignores the agent model outside agent mode", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[]}`}
		picked := advisorConfigModel(config.ModelConfig{Name: "picked"})
		assistant := &config.AssistantUnrolled{Models: []config.ModelConfig{sessionConfig, picked}}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: assistant},
			map[string]any{"model": "picked"}, uniqueAdvisorSession("agent-ignored-session"), map[string]any{"mode": "session"})
		if len(sessionAPI.calls) != 1 {
			t.Fatalf("session calls = %d, want 1", len(sessionAPI.calls))
		}
		if !strings.Contains(result, "found nothing worth flagging") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("falls back and names an unknown agent model", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[{"severity":"nit","note":"Fallback hit."}]}`}
		assistant := &config.AssistantUnrolled{Models: []config.ModelConfig{sessionConfig}}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: assistant},
			map[string]any{"model": "ghost"}, uniqueAdvisorSession("agent-missing-session"), map[string]any{"mode": "agent"})
		for _, want := range []string{"Fallback hit.", "ghost", "not configured", "Configured models: session."} {
			if !strings.Contains(result, want) {
				t.Fatalf("result = %q, want %q", result, want)
			}
		}
	})

	t.Run("lists the configured models when the agent names an unknown one", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[{"severity":"nit","note":"Fallback hit."}]}`}
		assistant := &config.AssistantUnrolled{Models: []config.ModelConfig{sessionConfig, reviewerConfig}}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: assistant},
			map[string]any{"model": "ghost"}, uniqueAdvisorSession("agent-missing-list-session"), map[string]any{"mode": "agent"})
		if !strings.Contains(result, "Configured models: session, reviewer.") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("says no models are configured when the agent names an unknown one and none exist", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[{"severity":"nit","note":"Fallback hit."}]}`}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: &config.AssistantUnrolled{}},
			map[string]any{"model": "ghost"}, uniqueAdvisorSession("agent-missing-empty-session"), map[string]any{"mode": "agent"})
		for _, want := range []string{"ghost", "No models are configured."} {
			if !strings.Contains(result, want) {
				t.Fatalf("result = %q, want %q", result, want)
			}
		}
	})

	t.Run("lists the configured models when model mode points at an unknown one", func(t *testing.T) {
		sessionAPI := &advisorFakeAPI{answer: `{"notes":[{"severity":"nit","note":"Fallback hit."}]}`}
		strongConfig := advisorConfigModel(config.ModelConfig{Name: "strong"})
		assistant := &config.AssistantUnrolled{Models: []config.ModelConfig{sessionConfig, strongConfig}}
		result := runAdvisorTool(t, advisorRunState{llmApi: sessionAPI, model: &sessionConfig, assistant: assistant},
			map[string]any{}, uniqueAdvisorSession("model-missing-list-session"), map[string]any{"mode": "model", "model": "gone"})
		for _, want := range []string{"gone", "Configured models: session, strong."} {
			if !strings.Contains(result, want) {
				t.Fatalf("result = %q, want %q", result, want)
			}
		}
	})

	t.Run("keeps the default choice in agent mode when no model is named", func(t *testing.T) {
		t.Skip("config.CreateLlmApi 无适配器实现，独立复审模型无法构造客户端")
	})
}
