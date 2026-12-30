// 流式回调测试：节流覆盖层刷新、推理覆盖层、轮完成清理、工具调用本地回退、
// 分片不写历史。
//
// 来源：extensions/cli/src/ui/hooks/useChat.stream.test.ts
package hooks

import (
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// streamRecorder 记录节流回调的值（nil 用 hasValue 表示）。
type streamRecorder struct {
	mu     sync.Mutex
	values []*string
}

func (r *streamRecorder) sink(text *string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var copied *string
	if text != nil {
		value := *text
		copied = &value
	}
	r.values = append(r.values, copied)
}

func (r *streamRecorder) snapshot() []*string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*string{}, r.values...)
}

func (r *streamRecorder) last() *string {
	values := r.snapshot()
	if len(values) == 0 {
		return nil
	}
	return values[len(values)-1]
}

func (r *streamRecorder) calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.values)
}

// resetStreamTestHistory 让 ChatHistoryService 处于未初始化状态，
// 走本地回退路径（TS 测试里 service.isReady() 返回 false 的情形）。
func resetStreamTestHistory() {
	services.Services.ChatHistory = freshUninitializedHistoryService()
}

func valueOrEmpty(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func TestStreamFlushesAccumulatedDeltasThroughThrottledOverlay(t *testing.T) {
	recorder := &streamRecorder{}
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory:  func(func([]core.ChatHistoryItem) []core.ChatHistoryItem) {},
		OnStreamingText: recorder.sink,
	})
	defer callbacks.Close()

	callbacks.OnContent("Hel")
	if recorder.calls() != 0 {
		t.Fatalf("expected no immediate flush, got %d", recorder.calls())
	}
	time.Sleep(80 * time.Millisecond)
	if recorder.last() == nil || *recorder.last() != "Hel" {
		t.Fatalf("expected Hel flushed, got %v", recorder.last())
	}

	// 增量累积：窗口内的第二块渲染到目前为止的完整答案，仍每间隔最多一次。
	callbacks.OnContent("lo")
	time.Sleep(30 * time.Millisecond)
	if recorder.calls() != 1 {
		t.Fatalf("expected still 1 call, got %d", recorder.calls())
	}
	time.Sleep(50 * time.Millisecond)
	if recorder.last() == nil || *recorder.last() != "Hello" {
		t.Fatalf("expected Hello flushed, got %v", recorder.last())
	}
}

func TestStreamReasoningDeltasUseOwnThrottledOverlay(t *testing.T) {
	recorder := &streamRecorder{}
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory:       func(func([]core.ChatHistoryItem) []core.ChatHistoryItem) {},
		OnStreamingReasoning: recorder.sink,
	})
	defer callbacks.Close()

	callbacks.OnReasoning("Let me ")
	if recorder.calls() != 0 {
		t.Fatalf("expected no immediate flush")
	}
	time.Sleep(80 * time.Millisecond)
	if valueOrEmpty(recorder.last()) != "Let me " {
		t.Fatalf("expected reasoning flushed, got %v", recorder.last())
	}
	callbacks.OnReasoning("check the file.")
	time.Sleep(80 * time.Millisecond)
	if valueOrEmpty(recorder.last()) != "Let me check the file." {
		t.Fatalf("expected accumulated reasoning, got %v", recorder.last())
	}
}

func TestStreamClearsReasoningOverlayOnRoundComplete(t *testing.T) {
	recorder := &streamRecorder{}
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory:       func(func([]core.ChatHistoryItem) []core.ChatHistoryItem) {},
		OnStreamingReasoning: recorder.sink,
	})
	defer callbacks.Close()

	callbacks.OnReasoning("thinking")
	time.Sleep(80 * time.Millisecond)
	if valueOrEmpty(recorder.last()) != "thinking" {
		t.Fatalf("expected thinking flushed")
	}
	callbacks.OnContentComplete("answer")
	if recorder.last() != nil {
		t.Fatalf("expected reasoning overlay cleared, got %v", recorder.last())
	}
}

func TestStreamClearsReasoningOverlayWhenToolOnlyRoundEnds(t *testing.T) {
	recorder := &streamRecorder{}
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory:       func(func([]core.ChatHistoryItem) []core.ChatHistoryItem) {},
		OnStreamingReasoning: recorder.sink,
	})
	defer callbacks.Close()

	callbacks.OnReasoning("planning the tool call")
	time.Sleep(80 * time.Millisecond)
	if valueOrEmpty(recorder.last()) != "planning the tool call" {
		t.Fatalf("expected reasoning flushed")
	}
	callbacks.OnReasoningComplete()
	if recorder.last() != nil {
		t.Fatalf("expected reasoning cleared")
	}
}

func TestStreamDoesNotCarryToolOnlyRoundReasoningIntoNextRound(t *testing.T) {
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory: func(func([]core.ChatHistoryItem) []core.ChatHistoryItem) {},
	})
	defer callbacks.Close()

	callbacks.OnReasoning("planning the tool call")
	callbacks.OnReasoningComplete()

	accumulated := callbacks.GetAccumulated()
	if accumulated.Text != "" || accumulated.Reasoning != "" {
		t.Fatalf("unexpected accumulated: %+v", accumulated)
	}
}

func TestStreamClearsOverlayOnContentCompleteAndKeepsChunksOutOfHistory(t *testing.T) {
	setCalls := 0
	setter := func(func([]core.ChatHistoryItem) []core.ChatHistoryItem) { setCalls++ }
	recorder := &streamRecorder{}
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory:  setter,
		OnStreamingText: recorder.sink,
	})
	defer callbacks.Close()

	callbacks.OnContent("partial")
	time.Sleep(80 * time.Millisecond)
	if valueOrEmpty(recorder.last()) != "partial" {
		t.Fatalf("expected partial flushed")
	}
	if setCalls != 0 {
		t.Fatalf("expected history untouched by chunks, got %d", setCalls)
	}
	callbacks.OnContentComplete("final")
	if recorder.last() != nil {
		t.Fatalf("expected overlay cleared, got %v", recorder.last())
	}
}

func TestStreamKeepsRoundReasoningBesideCompletedAnswer(t *testing.T) {
	resetStreamTestHistory()
	chatHistory := []core.ChatHistoryItem{}
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory: func(updater func([]core.ChatHistoryItem) []core.ChatHistoryItem) {
			chatHistory = updater(chatHistory)
		},
	})
	defer callbacks.Close()

	callbacks.OnReasoning("checking the parser")
	callbacks.OnContentComplete("the answer")

	if len(chatHistory) != 1 {
		t.Fatalf("expected 1 item, got %d", len(chatHistory))
	}
	if chatHistory[0].Message.Content != "the answer" {
		t.Fatalf("unexpected content: %v", chatHistory[0].Message.Content)
	}
	if chatHistory[0].Reasoning == nil || chatHistory[0].Reasoning.Text != "checking the parser" || chatHistory[0].Reasoning.Active {
		t.Fatalf("unexpected reasoning: %+v", chatHistory[0].Reasoning)
	}
}

func TestStreamKeepsReasoningOnBothTurns(t *testing.T) {
	resetStreamTestHistory()
	chatHistory := []core.ChatHistoryItem{}
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory: func(updater func([]core.ChatHistoryItem) []core.ChatHistoryItem) {
			chatHistory = updater(chatHistory)
		},
	})
	defer callbacks.Close()

	callbacks.OnReasoning("greeting thought")
	callbacks.OnContentComplete("hi there")
	chatHistory = append(chatHistory, core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: "user", Content: "what model"},
		ContextItems: []core.ContextItemWithID{},
	})
	callbacks.OnReasoning("model thought")
	callbacks.OnContentComplete("unknown")

	assistants := []core.ChatHistoryItem{}
	for _, item := range chatHistory {
		if item.Message.Role == "assistant" {
			assistants = append(assistants, item)
		}
	}
	if len(assistants) != 2 {
		t.Fatalf("expected 2 assistants, got %d", len(assistants))
	}
	if assistants[0].Reasoning == nil || assistants[0].Reasoning.Text != "greeting thought" {
		t.Fatalf("unexpected first reasoning: %+v", assistants[0].Reasoning)
	}
	if assistants[1].Reasoning == nil || assistants[1].Reasoning.Text != "model thought" {
		t.Fatalf("unexpected second reasoning: %+v", assistants[1].Reasoning)
	}
}

func TestStreamShowsNoAssistantContentForChunks(t *testing.T) {
	resetStreamTestHistory()
	chatHistory := []core.ChatHistoryItem{}
	setCalls := 0
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory: func(updater func([]core.ChatHistoryItem) []core.ChatHistoryItem) {
			setCalls++
			chatHistory = updater(chatHistory)
		},
	})
	defer callbacks.Close()

	callbacks.OnContent("Hello")
	if setCalls != 0 || len(chatHistory) != 0 {
		t.Fatalf("expected no history writes during chunks")
	}
	callbacks.OnContent(" world")
	callbacks.OnContent("!")
	if setCalls != 0 || len(chatHistory) != 0 {
		t.Fatalf("expected no history writes during chunks")
	}

	callbacks.OnContentComplete("Hello world!")
	if setCalls != 1 || len(chatHistory) != 1 || chatHistory[0].Message.Content != "Hello world!" {
		t.Fatalf("unexpected history after complete: %d %+v", setCalls, chatHistory)
	}
}

func TestStreamHandlesToolCallsDuringStreaming(t *testing.T) {
	resetStreamTestHistory()
	chatHistory := []core.ChatHistoryItem{}
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory: func(updater func([]core.ChatHistoryItem) []core.ChatHistoryItem) {
			chatHistory = updater(chatHistory)
		},
	})
	defer callbacks.Close()

	callbacks.OnContent("Let me help you with that.")
	if len(chatHistory) != 0 {
		t.Fatalf("expected no history writes")
	}
	callbacks.OnContentComplete("Let me help you with that.")
	if len(chatHistory) != 1 || chatHistory[0].Message.Content != "Let me help you with that." {
		t.Fatalf("unexpected history: %+v", chatHistory)
	}

	callbacks.OnToolStart("Read", map[string]any{"file_path": "/test.txt"})
	if len(chatHistory) != 2 || len(chatHistory[1].ToolCallStates) != 1 || chatHistory[1].ToolCallStates[0].Status != "calling" {
		t.Fatalf("expected calling tool state, got %+v", chatHistory)
	}

	callbacks.OnToolResult("File contents", "Read", "done")
	if chatHistory[1].ToolCallStates[0].Status != "done" {
		t.Fatalf("expected done tool state")
	}

	callbacks.OnContent("Based on the file")
	if len(chatHistory) != 2 {
		t.Fatalf("expected no history writes from content chunk")
	}
	callbacks.OnContentComplete("Based on the file")
	if len(chatHistory) != 3 || chatHistory[2].Message.Role != "assistant" || chatHistory[2].Message.Content != "Based on the file" {
		t.Fatalf("unexpected history after second complete: %+v", chatHistory)
	}
}

func TestStreamCreatesNewMessageIfLastIsNotAssistant(t *testing.T) {
	resetStreamTestHistory()
	chatHistory := []core.ChatHistoryItem{
		{
			Message:      core.ChatMessage{Role: "user", Content: "Hello"},
			ContextItems: []core.ContextItemWithID{},
		},
	}
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory: func(updater func([]core.ChatHistoryItem) []core.ChatHistoryItem) {
			chatHistory = updater(chatHistory)
		},
	})
	defer callbacks.Close()

	callbacks.OnContent("Hi there")
	if len(chatHistory) != 1 {
		t.Fatalf("expected no history write")
	}
	callbacks.OnContentComplete("Hi there")
	if len(chatHistory) != 2 || chatHistory[1].Message.Role != "assistant" || chatHistory[1].Message.Content != "Hi there" {
		t.Fatalf("unexpected history: %+v", chatHistory)
	}
}

func TestStreamCreatesSeparateMessagesForEachToolCall(t *testing.T) {
	resetStreamTestHistory()
	chatHistory := []core.ChatHistoryItem{}
	callbacks := CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory: func(updater func([]core.ChatHistoryItem) []core.ChatHistoryItem) {
			chatHistory = updater(chatHistory)
		},
	})
	defer callbacks.Close()

	callbacks.OnContentComplete("Let me check multiple things")
	if len(chatHistory) != 1 {
		t.Fatalf("expected 1 message")
	}

	callbacks.OnToolStart("Read", map[string]any{"file_path": "/first.txt"})
	if len(chatHistory) != 2 || chatHistory[1].ToolCallStates[0].ToolCall.Function.Name != "Read" {
		t.Fatalf("unexpected tool message: %+v", chatHistory)
	}
	callbacks.OnToolResult("First file contents", "Read", "done")
	if chatHistory[1].ToolCallStates[0].Status != "done" {
		t.Fatalf("expected done")
	}

	callbacks.OnToolStart("Write", map[string]any{"file_path": "/second.txt", "content": "test"})
	if len(chatHistory) != 3 || chatHistory[2].ToolCallStates[0].ToolCall.Function.Name != "Write" {
		t.Fatalf("unexpected second tool message")
	}
	callbacks.OnToolResult("Write successful", "Write", "done")
	if chatHistory[2].ToolCallStates[0].Status != "done" {
		t.Fatalf("expected done")
	}

	callbacks.OnToolStart("Read", map[string]any{"file_path": "/third.txt"})
	if len(chatHistory) != 4 || chatHistory[3].ToolCallStates[0].ToolCall.Function.Name != "Read" {
		t.Fatalf("unexpected third tool message")
	}
	callbacks.OnContentComplete("All operations completed")
	if len(chatHistory) != 5 || chatHistory[4].Message.Content != "All operations completed" {
		t.Fatalf("unexpected final history: %+v", chatHistory)
	}
}

// freshUninitializedHistoryService 返回未初始化的新历史服务（对应 TS 测试里 isReady() 为 false）。
func freshUninitializedHistoryService() *coreservices.ChatHistoryService {
	return coreservices.NewChatHistoryService()
}
