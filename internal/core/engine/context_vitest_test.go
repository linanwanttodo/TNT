// 对应 core/engine/context.vitest.ts：引擎服务上下文的作用域、默认提供者与并发会话隔离。
package engine

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type fakeHistory struct {
	sessionID string
	history   []core.ChatHistoryItem
}

func (f *fakeHistory) IsReady() bool { return true }
func (f *fakeHistory) GetHistory() []core.ChatHistoryItem {
	return f.history
}
func (f *fakeHistory) GetHistoryForLLM(compactionIndex *int) []core.ChatHistoryItem {
	return f.history
}
func (f *fakeHistory) AddUserMessage(content core.MessageContent, contextItems ...any) core.ChatHistoryItem {
	item := core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: content}}
	f.history = append(f.history, item)
	return item
}
func (f *fakeHistory) AddAssistantMessage(content string, toolCalls any, usage any, reasoning string) core.ChatHistoryItem {
	item := core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: content}}
	f.history = append(f.history, item)
	return item
}
func (f *fakeHistory) AddToolResult(toolCallID string, result string, status string) {}
func (f *fakeHistory) AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem {
	return item
}
func (f *fakeHistory) SetHistory(history []core.ChatHistoryItem)         { f.history = history }
func (f *fakeHistory) UpdateToolStatus(toolCallID string, status string) {}
func (f *fakeHistory) GetSessionID() string                              { return f.sessionID }

type fakeSession struct {
	sessionID string
	history   []core.ChatHistoryItem
}

func (s *fakeSession) SessionID() string      { return s.sessionID }
func (s *fakeSession) ConversationID() string { return "" }
func (s *fakeSession) PromptCacheKey() string { return s.sessionID }
func (s *fakeSession) Current() SessionState  { return SessionState{History: s.history} }
func (s *fakeSession) HistoryGeneration() int { return 0 }
func (s *fakeSession) ReplaceHistoryIfGeneration(generation int, history []core.ChatHistoryItem) bool {
	return false
}
func (s *fakeSession) TrackUsage(cost float64, usage any, requestKind any, unpriced bool, meta any) {}

func TestEngineServiceContextExposesServicesInsideRun(t *testing.T) {
	host := &EngineServices{ChatHistory: &fakeHistory{sessionID: "host"}}
	ctx := context.Background()
	var seen *EngineServices
	RunWithEngineServices(ctx, host, func(runCtx context.Context) {
		seen = GetEngineServices(runCtx)
	})
	if seen != host {
		t.Fatalf("expected host services inside run, got %p", seen)
	}
	if HasEngineServices(ctx) {
		t.Fatal("expected no engine services outside the run")
	}
}

func TestEngineServiceContextThrowsWithoutDefaultProvider(t *testing.T) {
	ResetDefaultEngineServices()
	t.Cleanup(ResetDefaultEngineServices)
	defer func() {
		recovered := recover()
		if recovered == nil {
			t.Fatal("expected EngineServices to panic outside a run")
		}
		message := ""
		if err, ok := recovered.(error); ok {
			message = err.Error()
		} else if text, ok := recovered.(string); ok {
			message = text
		}
		if !strings.Contains(message, "default provider") {
			t.Fatalf("expected message mentioning default provider, got %q", message)
		}
	}()
	GetEngineServices(context.Background())
}

func TestEngineServiceContextUsesRegisteredDefaultProvider(t *testing.T) {
	ResetDefaultEngineServices()
	t.Cleanup(ResetDefaultEngineServices)
	defaults := &EngineServices{ChatHistory: &fakeHistory{sessionID: "default"}}
	RegisterDefaultEngineServices(func() *EngineServices { return defaults })
	if got := GetEngineServices(context.Background()); got != defaults {
		t.Fatalf("expected default provider, got %p", got)
	}
	scoped := &EngineServices{ChatHistory: &fakeHistory{sessionID: "scoped"}}
	got := RunWithEngineServicesResult(context.Background(), scoped, func(runCtx context.Context) *EngineServices {
		return GetEngineServices(runCtx)
	})
	if got != scoped {
		t.Fatalf("expected scoped services inside run, got %p", got)
	}
	if got := GetEngineServices(context.Background()); got != defaults {
		t.Fatalf("expected default provider after run, got %p", got)
	}
}

func TestEngineServiceContextKeepsConcurrentSessionsApart(t *testing.T) {
	aReady := make(chan struct{})
	bReady := make(chan struct{})
	aHistory := &fakeHistory{}
	bHistory := &fakeHistory{}
	a := &EngineServices{
		ChatHistory: &fakeHistory{sessionID: "stale-process-session"},
		Session:     &fakeSession{sessionID: "A", history: aHistory.history},
	}
	b := &EngineServices{
		ChatHistory: &fakeHistory{sessionID: "stale-process-session"},
		Session:     &fakeSession{sessionID: "B", history: bHistory.history},
	}

	var wg sync.WaitGroup
	errs := make(chan string, 8)
	wg.Add(2)
	go func() {
		defer wg.Done()
		RunWithEngineServices(context.Background(), a, func(runCtx context.Context) {
			if id := CurrentEngineSessionID(runCtx); id != "A" {
				errs <- "run A session id: " + id
				return
			}
			close(aReady)
			<-bReady
			if GetEngineServices(runCtx) != a {
				errs <- "run A lost its services"
			}
			if id := CurrentEngineSessionID(runCtx); id != "A" {
				errs <- "run A session id drifted: " + id
			}
			aHistory.history = append(aHistory.history, core.ChatHistoryItem{
				Message: core.ChatMessage{Role: "user", Content: "from A"},
			})
		})
	}()
	go func() {
		defer wg.Done()
		RunWithEngineServices(context.Background(), b, func(runCtx context.Context) {
			if id := CurrentEngineSessionID(runCtx); id != "B" {
				errs <- "run B session id: " + id
				return
			}
			close(bReady)
			<-aReady
			if GetEngineServices(runCtx) != b {
				errs <- "run B lost its services"
			}
			if id := CurrentEngineSessionID(runCtx); id != "B" {
				errs <- "run B session id drifted: " + id
			}
			if len(bHistory.history) != 0 {
				errs <- "run B history not empty"
			}
		})
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if len(aHistory.history) != 1 {
		t.Fatalf("expected one item in A history, got %d", len(aHistory.history))
	}
	if len(bHistory.history) != 0 {
		t.Fatalf("expected empty B history, got %d", len(bHistory.history))
	}
}

func TestEngineServiceContextPrefersSuppliedSessionIDOverHistoryPort(t *testing.T) {
	services := &EngineServices{
		ChatHistory: &fakeHistory{sessionID: "stale-process-session"},
		Session:     &fakeSession{sessionID: "hosted"},
	}
	got := RunWithEngineServicesResult(context.Background(), services, func(runCtx context.Context) string {
		return CurrentEngineSessionID(runCtx)
	})
	if got != "hosted" {
		t.Fatalf("expected hosted session id, got %q", got)
	}
}
