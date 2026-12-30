// Ollama 上下文窗口探测与按真实窗口裁剪/预算提醒的测试。
//
// 来源：extensions/cli/src/stream/ollamaContextWindow.test.ts
package stream

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func intPtr(value int) *int { return &value }

func float64Ptr(value float64) *float64 { return &value }

// ollamaShowServer 模拟 Ollama 的 /api/show 响应并统计请求次数。
func ollamaShowServer(t *testing.T, body string, status int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server, &hits
}

func ollamaModelConfig(provider, apiBase string) config.ModelConfig {
	return config.ModelConfig{
		Name:     "local",
		Model:    "qwen3:8b",
		Provider: provider,
		APIBase:  apiBase,
	}
}

func TestApplyOllamaContextWindow(t *testing.T) {
	t.Run("fills contextLength from the server's num_ctx", func(t *testing.T) {
		server, _ := ollamaShowServer(t, `{"model_info":{"num_ctx":16384}}`, http.StatusOK)
		filled := config.ApplyOllamaContextWindow(context.Background(), ollamaModelConfig("ollama", server.URL))
		if filled.ContextLength == nil || *filled.ContextLength != 16384 {
			t.Fatalf("contextLength = %v, want 16384", filled.ContextLength)
		}
	})

	t.Run("leaves an explicitly configured window alone", func(t *testing.T) {
		server, hits := ollamaShowServer(t, `{"model_info":{"num_ctx":16384}}`, http.StatusOK)
		model := ollamaModelConfig("ollama", server.URL)
		model.ContextLength = intPtr(32768)
		filled := config.ApplyOllamaContextWindow(context.Background(), model)
		if filled.ContextLength == nil || *filled.ContextLength != 32768 {
			t.Fatalf("contextLength = %v, want 32768", filled.ContextLength)
		}
		if hits.Load() != 0 {
			t.Fatalf("probe was called %d times, want 0", hits.Load())
		}
	})

	t.Run("leaves every non-ollama provider untouched", func(t *testing.T) {
		server, hits := ollamaShowServer(t, `{"model_info":{"num_ctx":16384}}`, http.StatusOK)
		filled := config.ApplyOllamaContextWindow(context.Background(), ollamaModelConfig("lmstudio", server.URL))
		if filled.ContextLength != nil {
			t.Fatalf("contextLength = %v, want nil", filled.ContextLength)
		}
		if hits.Load() != 0 {
			t.Fatalf("probe was called %d times, want 0", hits.Load())
		}
	})

	t.Run("returns the model unchanged when the probe fails, for the 8192 floor", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		base := server.URL
		server.Close()
		filled := config.ApplyOllamaContextWindow(context.Background(), ollamaModelConfig("ollama", base))
		if filled.ContextLength != nil {
			t.Fatalf("contextLength = %v, want nil", filled.ContextLength)
		}
	})
}

func schemasOllamaModel(overrides map[string]any) schemas.ModelConfig {
	model := schemas.ModelConfig{
		Name:     "local",
		Model:    "qwen3:8b",
		Provider: "ollama",
		APIBase:  strPtr("http://localhost:11434"),
	}
	for key, value := range overrides {
		switch key {
		case "provider":
			model.Provider = value.(string)
		case "model":
			model.Model = value.(string)
		case "contextLength":
			model.ContextLength = float64Ptr(float64(value.(int)))
		}
	}
	return model
}

// historyOfTokens 构造约 tokens 个 token 的消息历史（每个单词约 1 token）。
func historyOfTokens(tokens int) []core.ChatHistoryItem {
	words := "alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima "
	const perMessage = 2000
	count := (tokens + perMessage - 1) / perMessage
	repeats := (perMessage + 11) / 12
	repeated := strings.Repeat(words, repeats)
	history := make([]core.ChatHistoryItem, 0, count)
	for index := 0; index < count; index++ {
		text := fmt.Sprintf("message %d: %s", index, repeated)
		history = append(history, core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "user", Content: text},
			ContextItems: []core.ContextItemWithID{},
		})
	}
	return history
}

func TestContextBudgetingOnDiscoveredWindow(t *testing.T) {
	t.Run("prunes against the real window, which a large cloud window would not", func(t *testing.T) {
		// 约 20k tokens 的历史：减去输出预留后超过 16384 窗口，却远在 128k 云窗口之内。
		history := historyOfTokens(20_000)
		discovered := schemasOllamaModel(map[string]any{"contextLength": 16384})
		cloud := schemasOllamaModel(map[string]any{"provider": "openai", "model": "gpt-4o"})

		pruned, err := corestream.PruneHistoryToContextLimit(corestream.PruneHistoryToContextLimitOptions{
			ChatHistory:          history,
			Model:                discovered,
			SystemMessage:        "",
			SystemMessageUpdates: []string{},
		})
		if err != nil {
			t.Fatalf("prune discovered: %v", err)
		}
		onCloudDefault, err := corestream.PruneHistoryToContextLimit(corestream.PruneHistoryToContextLimitOptions{
			ChatHistory:          history,
			Model:                cloud,
			SystemMessage:        "",
			SystemMessageUpdates: []string{},
		})
		if err != nil {
			t.Fatalf("prune cloud: %v", err)
		}

		if len(pruned.ChatHistory) >= len(history) {
			t.Fatalf("pruned length = %d, want < %d", len(pruned.ChatHistory), len(history))
		}
		if len(onCloudDefault.ChatHistory) != len(history) {
			t.Fatalf("cloud history length = %d, want %d", len(onCloudDefault.ChatHistory), len(history))
		}
	})

	t.Run("keeps the 8192 floor for an ollama model the probe could not read", func(t *testing.T) {
		history := historyOfTokens(20_000)
		pruned, err := corestream.PruneHistoryToContextLimit(corestream.PruneHistoryToContextLimitOptions{
			ChatHistory:          history,
			Model:                schemasOllamaModel(map[string]any{}),
			SystemMessage:        "",
			SystemMessageUpdates: []string{},
		})
		if err != nil {
			t.Fatalf("prune: %v", err)
		}
		if len(pruned.ChatHistory) >= len(history) {
			t.Fatalf("pruned length = %d, want < %d", len(pruned.ChatHistory), len(history))
		}
	})

	t.Run("raises the budget reminder on the real window and not on 200k", func(t *testing.T) {
		tracker := &loop.ContextBudgetTracker{}
		tracker.RecordRequest(intPtr(15_000))
		if tracker.Reminder(intPtr(16384)) == nil {
			t.Fatalf("reminder on 16384 window = nil, want a reminder")
		}
		if tracker.Reminder(intPtr(200_000)) != nil {
			t.Fatalf("reminder on 200k window non-nil, want nil")
		}
	})
}
