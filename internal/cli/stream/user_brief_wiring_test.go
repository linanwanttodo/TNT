// 用户简报在回合路径上的接线测试：开启时紧跟用户消息前发送，关闭时历史原样发送。
//
// 来源：extensions/cli/src/stream/userBriefWiring.test.ts
package stream_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

const wiringUserText = "Fix the loader crash in src/parser.ts. It must fall back to defaults and `npm test` must pass."

func wiringHistory(t *testing.T) []core.ChatHistoryItem {
	t.Helper()
	history, err := util.ConvertToUnifiedHistory([]util.ChatCompletionMessageParam{
		{Role: "user", Content: "Earlier request about the docs."},
		{Role: "assistant", Content: "Done."},
		{Role: "user", Content: wiringUserText},
	})
	if err != nil {
		t.Fatalf("convert history: %v", err)
	}
	return history
}

func runUserBriefWiringTurn(t *testing.T) apis.ChatCompletionCreateParams {
	t.Helper()
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(testChunkWithFinish("done", "stop"))
	}}
	services := &engine.EngineServices{
		SystemMessage:   &testSystemMessage{text: "SYSTEM"},
		ToolPermissions: &testToolPermissions{headless: true, state: engine.ToolPermissionsState{CurrentMode: permissions.PermissionModeDefault}},
		ChatHistory:     &testChatHistory{ready: false},
	}
	ctx := engine.WithEngineServices(context.Background(), services)
	_, err := corestream.StreamChatResponse(
		ctx,
		wiringHistory(t),
		testModel("test-model"),
		llm,
		context.Background(),
		nil,
		false,
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if llm.requestCount() != 1 {
		t.Fatalf("requests = %d, want 1", llm.requestCount())
	}
	return llm.requestAt(0)
}

func TestUserBriefInTurnPath(t *testing.T) {
	t.Run("sends the brief immediately before the user message", func(t *testing.T) {
		agent.ResetUserBriefOverride()
		agent.SetUserBriefEnabled(true)
		t.Cleanup(agent.ResetUserBriefOverride)

		request := runUserBriefWiringTurn(t)
		if len(request.Messages) < 2 {
			t.Fatalf("messages = %d, want at least 2", len(request.Messages))
		}
		var lastText, beforeText string
		lastIndex := -1
		for i, message := range request.Messages {
			text, _ := message.Content.(string)
			if message.Role == "user" && text == wiringUserText {
				lastIndex = i
			}
		}
		if lastIndex < 1 {
			t.Fatalf("user message not found at a usable index: %d", lastIndex)
		}
		lastText, _ = request.Messages[lastIndex].Content.(string)
		beforeText, _ = request.Messages[lastIndex-1].Content.(string)
		if lastText != wiringUserText {
			t.Fatalf("last user text = %q", lastText)
		}
		if !strings.Contains(beforeText, "<user-brief>") || !agent.IsUserBriefContent(beforeText) {
			t.Fatalf("message before user = %q, want user brief", beforeText)
		}
		system, _ := request.Messages[0].Content.(string)
		if request.Messages[0].Role != "system" || system != "SYSTEM" {
			t.Fatalf("messages[0] = %+v", request.Messages[0])
		}
	})

	t.Run("sends the history unchanged when the toggle is off", func(t *testing.T) {
		agent.ResetUserBriefOverride()
		agent.SetUserBriefEnabled(false)
		t.Cleanup(agent.ResetUserBriefOverride)

		request := runUserBriefWiringTurn(t)
		visible := 0
		for _, message := range request.Messages {
			text, _ := message.Content.(string)
			if agent.IsUserBriefContent(text) {
				t.Fatalf("request carries a user brief while disabled: %q", text)
			}
			if message.Role != "system" && !strings.Contains(text, "<system-reminder>") {
				visible++
			}
		}
		if visible != 3 {
			t.Fatalf("visible messages = %d, want 3", visible)
		}
		lastText := ""
		for _, message := range request.Messages {
			text, _ := message.Content.(string)
			if message.Role == "user" && !strings.Contains(text, "<system-reminder>") {
				lastText = text
			}
		}
		if lastText != wiringUserText {
			t.Fatalf("last visible user message = %q, want %q", lastText, wiringUserText)
		}
	})
}
