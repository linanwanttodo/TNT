// seeded system 历史测试：服务每轮重载的系统提示词不在历史里重复发送。
//
// 来源：extensions/cli/src/stream/streamChatResponse.seededSystem.test.ts
package stream_test

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestStreamChatResponseDoesNotRepeatSeededSystemPrompt(t *testing.T) {
	history := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "system", Content: "SEEDED SYSTEM"}},
		{Message: core.ChatMessage{Role: "user", Content: "hello"}},
	}
	chatHistory := &testChatHistory{history: history, ready: true}
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(testContentChunk("hi"))
	}}
	services := &engine.EngineServices{
		ChatHistory:     chatHistory,
		SystemMessage:   &testSystemMessage{text: "HEADER SYSTEM"},
		ToolPermissions: &testToolPermissions{headless: true, state: engine.ToolPermissionsState{CurrentMode: permissions.PermissionModeDefault}},
	}
	headless := true
	ctx := engine.WithEngineServices(context.Background(), services)
	_, err := stream.StreamChatResponse(
		ctx,
		history[1:],
		testModel("m"),
		llm,
		context.Background(),
		nil,
		false,
		nil,
		&stream.StreamRunOverrides{IsHeadless: &headless},
	)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if llm.requestCount() != 1 {
		t.Fatalf("requests = %d, want 1", llm.requestCount())
	}
	messages := llm.requestAt(0).Messages
	systems := 0
	for _, message := range messages {
		if message.Role == "system" {
			systems++
			if message.Content != "HEADER SYSTEM" {
				t.Fatalf("system content = %#v", message.Content)
			}
		}
	}
	if systems != 1 {
		t.Fatalf("system messages = %d, want 1", systems)
	}
	if len(messages) < 2 || messages[1].Role != "user" || messages[1].Content != "hello" {
		t.Fatalf("messages = %#v", messages)
	}
}
