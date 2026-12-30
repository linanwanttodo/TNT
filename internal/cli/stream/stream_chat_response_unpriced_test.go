// 无价目模型请求的成本记账：不编造价格、计入 unpriced，已上报的 token 仍然计入。
//
// 来源：extensions/cli/src/stream/streamChatResponse.unpriced.test.ts
package stream_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

type unpricedRecorder struct {
	costs []unpricedCostCall
}

type unpricedCostCall struct {
	cost  float64
	model string
}

func setupUnpricedTest(t *testing.T) *unpricedRecorder {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	coresession.ClearSession()
	coresession.GetSessionManager().Clear()
	t.Cleanup(func() {
		coresession.ClearSession()
		coresession.GetSessionManager().Clear()
	})

	recorder := &unpricedRecorder{}
	previousTelemetry := *corestream.StreamTelemetry
	corestream.StreamTelemetry.RecordCost = func(cost float64, model string) {
		recorder.costs = append(recorder.costs, unpricedCostCall{cost: cost, model: model})
	}
	previousHook := corestream.TrackSessionUsageHook
	corestream.TrackSessionUsageHook = func(cost float64, usage core.Usage, requestKind string, unpriced bool, meta *corestream.SessionUsageMeta) {
		var sessionMeta *coresession.SessionUsageMeta
		if meta != nil {
			sessionMeta = &coresession.SessionUsageMeta{SystemPromptRewritten: meta.SystemPromptRewritten}
			if meta.AgentType != nil {
				sessionMeta.AgentType = *meta.AgentType
			}
			if meta.SessionID != nil {
				sessionMeta.SessionID = *meta.SessionID
			}
		}
		coresession.TrackSessionUsage(cost, usage, requestKind, unpriced, sessionMeta)
	}
	t.Cleanup(func() {
		*corestream.StreamTelemetry = previousTelemetry
		corestream.TrackSessionUsageHook = previousHook
	})
	coresession.StartNewSession(nil)
	return recorder
}

func unpricedModel(name string) map[string]any {
	return map[string]any{"provider": "openai", "model": name, "name": name}
}

func unpricedStreamTelemetryOptions(modelName string, fullUsage any) corestream.RecordStreamTelemetryOptions {
	return corestream.RecordStreamTelemetryOptions{
		RequestStartTime: 1000,
		ResponseEndTime:  2000,
		InputTokens:      1000,
		OutputTokens:     100,
		Model:            unpricedModel(modelName),
		FullUsage:        fullUsage,
	}
}

func unpricedFullUsage() map[string]any {
	return map[string]any{
		"prompt_tokens":     1000,
		"completion_tokens": 100,
		"total_tokens":      1100,
	}
}

func TestRequestWhoseModelHasNoPrice(t *testing.T) {
	t.Run("adds nothing invented to the total and counts the request", func(t *testing.T) {
		recorder := setupUnpricedTest(t)
		cost := corestream.RecordStreamTelemetry(unpricedStreamTelemetryOptions("a-model-nobody-priced", unpricedFullUsage()))
		if cost != 0 {
			t.Fatalf("cost = %v, want 0", cost)
		}
		usage := coresession.GetSessionUsage()
		if usage.TotalCost != 0 {
			t.Fatalf("totalCost = %v, want 0", usage.TotalCost)
		}
		if usage.UnpricedRequests != 1 {
			t.Fatalf("unpricedRequests = %d, want 1", usage.UnpricedRequests)
		}
		if len(recorder.costs) != 0 {
			t.Fatalf("recordCost called %d times, want 0", len(recorder.costs))
		}
	})

	t.Run("leaves a priced model exactly as it was", func(t *testing.T) {
		recorder := setupUnpricedTest(t)
		cost := corestream.RecordStreamTelemetry(unpricedStreamTelemetryOptions("gpt-4o", unpricedFullUsage()))
		if cost <= 0 {
			t.Fatalf("cost = %v, want > 0", cost)
		}
		usage := coresession.GetSessionUsage()
		if usage.TotalCost <= 0 {
			t.Fatalf("totalCost = %v, want > 0", usage.TotalCost)
		}
		if usage.UnpricedRequests != 0 {
			t.Fatalf("unpricedRequests = %d, want 0", usage.UnpricedRequests)
		}
		if len(recorder.costs) != 1 || recorder.costs[0].cost != cost || recorder.costs[0].model != "gpt-4o" {
			t.Fatalf("recordCost calls = %+v", recorder.costs)
		}
	})

	t.Run("keeps the estimate for a request whose usage never arrived", func(t *testing.T) {
		setupUnpricedTest(t)
		cost := corestream.RecordStreamTelemetry(unpricedStreamTelemetryOptions("a-model-nobody-priced", nil))
		if cost <= 0 {
			t.Fatalf("cost = %v, want > 0", cost)
		}
		if got := coresession.GetSessionUsage().UnpricedRequests; got != 0 {
			t.Fatalf("unpricedRequests = %d, want 0", got)
		}
	})

	t.Run("counts each unpriced request separately", func(t *testing.T) {
		setupUnpricedTest(t)
		for i := 0; i < 3; i++ {
			corestream.RecordStreamTelemetry(unpricedStreamTelemetryOptions("a-model-nobody-priced", unpricedFullUsage()))
		}
		usage := coresession.GetSessionUsage()
		if usage.UnpricedRequests != 3 {
			t.Fatalf("unpricedRequests = %d, want 3", usage.UnpricedRequests)
		}
		if usage.TotalCost != 0 {
			t.Fatalf("totalCost = %v, want 0", usage.TotalCost)
		}
	})

	t.Run("still counts the tokens it did use", func(t *testing.T) {
		setupUnpricedTest(t)
		corestream.RecordStreamTelemetry(unpricedStreamTelemetryOptions("a-model-nobody-priced", unpricedFullUsage()))
		usage := coresession.GetSessionUsage()
		if usage.PromptTokens != 1000 {
			t.Fatalf("promptTokens = %d, want 1000", usage.PromptTokens)
		}
		if usage.CompletionTokens != 100 {
			t.Fatalf("completionTokens = %d, want 100", usage.CompletionTokens)
		}
	})
}
