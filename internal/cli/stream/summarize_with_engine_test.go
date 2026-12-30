// 摘要器模型路由测试：优先使用标记 summarize 角色的模型，否则回退到调用者的模型。
//
// 来源：extensions/cli/src/stream/summarizeWithEngine.test.ts
package stream_test

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func summarizeTestCallbacks() compaction.SummaryCallbacks {
	return compaction.SummaryCallbacks{
		OnContent:         func(string) {},
		OnContentComplete: func() {},
	}
}

func summarizeTestRequest(t *testing.T, history []core.ChatHistoryItem, llm apis.BaseLlmApi, model utils.ModelConfig, ctx context.Context) compaction.SummaryRequest {
	t.Helper()
	return compaction.SummaryRequest{
		History:   history,
		Model:     model,
		LlmApi:    llm,
		Context:   ctx,
		Callbacks: summarizeTestCallbacks(),
	}
}

func TestSummarizeWithEngineModelRouting(t *testing.T) {
	history := []core.ChatHistoryItem{{
		Message: core.ChatMessage{Role: "user", Content: "Hello"},
	}}
	mainUtils := utils.ModelConfig{Name: "main-model", Model: "main-model-id", Provider: "openai"}
	newMainAPI := func() *testLlmApi {
		return &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
			return testStreamOf(testChunkWithFinish("summary text", "stop"))
		}}
	}

	t.Run("runs the summary on a configured summarize-role model", func(t *testing.T) {
		prev := corestream.ResolveRoleModelForSummary
		t.Cleanup(func() { corestream.ResolveRoleModelForSummary = prev })
		cheapAPI := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
			return testStreamOf(testChunkWithFinish("summary text", "stop"))
		}}
		cheapModel := schemas.ModelConfig{
			Name: "cheap-model", Model: "cheap-model-id", Provider: "openai", Roles: []string{"summarize"},
		}
		corestream.ResolveRoleModelForSummary = func(role string, _ corestream.SummaryRoleModel, _ func() *engine.ModelState) corestream.SummaryRoleModel {
			if role != "summarize" {
				t.Errorf("role = %q, want summarize", role)
			}
			return corestream.SummaryRoleModel{Model: cheapModel, LlmApi: cheapAPI}
		}
		mainAPI := newMainAPI()
		if _, err := corestream.SummarizeWithEngine(context.Background(), summarizeTestRequest(t, history, mainAPI, mainUtils, context.Background())); err != nil {
			t.Fatalf("summarize failed: %v", err)
		}
		if cheapAPI.requestCount() != 1 {
			t.Fatalf("cheap requests = %d, want 1", cheapAPI.requestCount())
		}
		if cheapAPI.requestAt(0).Model != "cheap-model-id" {
			t.Fatalf("request model = %q, want cheap-model-id", cheapAPI.requestAt(0).Model)
		}
		if mainAPI.requestCount() != 0 {
			t.Fatalf("main requests = %d, want 0", mainAPI.requestCount())
		}
	})

	t.Run("falls back to the caller's model when nothing is marked", func(t *testing.T) {
		prev := corestream.ResolveRoleModelForSummary
		t.Cleanup(func() { corestream.ResolveRoleModelForSummary = prev })
		corestream.ResolveRoleModelForSummary = func(_ string, fallback corestream.SummaryRoleModel, _ func() *engine.ModelState) corestream.SummaryRoleModel {
			return fallback
		}
		mainAPI := newMainAPI()
		if _, err := corestream.SummarizeWithEngine(context.Background(), summarizeTestRequest(t, history, mainAPI, mainUtils, context.Background())); err != nil {
			t.Fatalf("summarize failed: %v", err)
		}
		if mainAPI.requestCount() != 1 {
			t.Fatalf("main requests = %d, want 1", mainAPI.requestCount())
		}
		if mainAPI.requestAt(0).Model != "main-model-id" {
			t.Fatalf("request model = %q, want main-model-id", mainAPI.requestAt(0).Model)
		}
	})

	t.Run("keeps the caller's engine when the marked entry is the caller's model", func(t *testing.T) {
		prev := corestream.ResolveRoleModelForSummary
		t.Cleanup(func() { corestream.ResolveRoleModelForSummary = prev })
		// Go 的路由钩子对同名模型返回 fallback（调用者引擎）。
		corestream.ResolveRoleModelForSummary = func(_ string, fallback corestream.SummaryRoleModel, _ func() *engine.ModelState) corestream.SummaryRoleModel {
			return fallback
		}
		mainAPI := newMainAPI()
		if _, err := corestream.SummarizeWithEngine(context.Background(), summarizeTestRequest(t, history, mainAPI, mainUtils, context.Background())); err != nil {
			t.Fatalf("summarize failed: %v", err)
		}
		if mainAPI.requestCount() != 1 {
			t.Fatalf("main requests = %d, want 1", mainAPI.requestCount())
		}
		if mainAPI.requestAt(0).Model != "main-model-id" {
			t.Fatalf("request model = %q, want main-model-id", mainAPI.requestAt(0).Model)
		}
	})

	t.Run("reads the marked entry from the loaded config through the model service", func(t *testing.T) {
		prev := corestream.ResolveRoleModelForSummary
		t.Cleanup(func() { corestream.ResolveRoleModelForSummary = prev })
		cheapAPI := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
			return testStreamOf(testChunkWithFinish("summary text", "stop"))
		}}
		cheapModel := schemas.ModelConfig{
			Name: "cheap-model", Model: "cheap-model-id", Provider: "openai", Roles: []string{"summarize"},
		}
		stateCalls := 0
		// 模拟宿主按 roles 路由后构造客户端：Go 的 config.CreateLlmApi 尚无适配器，
		// 这里由测试替身提供总结模型与 API。
		corestream.ResolveRoleModelForSummary = func(_ string, fallback corestream.SummaryRoleModel, getModelState func() *engine.ModelState) corestream.SummaryRoleModel {
			state := getModelState()
			if state == nil {
				return fallback
			}
			stateCalls++
			if _, ok := state.Assistant.(string); !ok || state.Assistant != "loaded-assistant" {
				return fallback
			}
			return corestream.SummaryRoleModel{Model: cheapModel, LlmApi: cheapAPI}
		}
		services := &engine.EngineServices{Model: &testModelPort{state: engine.ModelState{Assistant: "loaded-assistant"}}}
		ctx := engine.WithEngineServices(context.Background(), services)
		mainAPI := newMainAPI()
		if _, err := corestream.SummarizeWithEngine(ctx, summarizeTestRequest(t, history, mainAPI, mainUtils, ctx)); err != nil {
			t.Fatalf("summarize failed: %v", err)
		}
		if stateCalls == 0 {
			t.Fatal("model service state was not consulted")
		}
		if cheapAPI.requestCount() != 1 || cheapAPI.requestAt(0).Model != "cheap-model-id" {
			t.Fatalf("cheap requests = %d, model = %q", cheapAPI.requestCount(), cheapAPI.requestAt(0).Model)
		}
		if mainAPI.requestCount() != 0 {
			t.Fatalf("main requests = %d, want 0", mainAPI.requestCount())
		}
	})
}
