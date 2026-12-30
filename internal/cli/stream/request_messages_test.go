// 请求消息组装测试：历史内更新位置、系统提示词去重与环境快照注入。
//
// 来源：extensions/cli/src/stream/requestMessages.test.ts
package stream_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

func textPartEquals(part any, text string) bool {
	switch p := part.(type) {
	case core.MessagePart:
		return p.Type == "text" && p.Text == text
	case map[string]any:
		return p["type"] == "text" && p["text"] == text
	}
	return false
}

func requestMessagesHistoryOf(t *testing.T, messages ...coreutil.ChatCompletionMessageParam) []core.ChatHistoryItem {
	t.Helper()
	history, err := coreutil.ConvertToUnifiedHistory(messages)
	if err != nil {
		t.Fatalf("convert history: %v", err)
	}
	return history
}

func TestComposeRequestMessagesKeepsUpdatePositionAsHistoryGrows(t *testing.T) {
	firstRoundHistory := requestMessagesHistoryOf(t,
		coreutil.ChatCompletionMessageParam{Role: "user", Content: "do it"},
		coreutil.ChatCompletionMessageParam{Role: "assistant", Content: "working"},
	)
	update := stream.InHistoryUpdate{Text: "rule v2", At: len(firstRoundHistory)}

	roundOne := stream.ComposeRequestMessages(stream.ComposeRequestMessagesOptions{
		ChatHistory:   firstRoundHistory,
		SystemMessage: "SYS",
		Updates:       []stream.InHistoryUpdate{update},
	})
	roundTwo := stream.ComposeRequestMessages(stream.ComposeRequestMessagesOptions{
		ChatHistory: requestMessagesHistoryOf(t,
			coreutil.ChatCompletionMessageParam{Role: "user", Content: "do it"},
			coreutil.ChatCompletionMessageParam{Role: "assistant", Content: "working"},
			coreutil.ChatCompletionMessageParam{Role: "user", Content: "tool result"},
			coreutil.ChatCompletionMessageParam{Role: "assistant", Content: "next answer"},
		),
		SystemMessage: "SYS",
		Updates:       []stream.InHistoryUpdate{update},
	})

	if len(roundTwo) < len(roundOne) {
		t.Fatalf("round two shorter than round one")
	}
	for i := range roundOne {
		if roundTwo[i].Role != roundOne[i].Role || roundTwo[i].Content != roundOne[i].Content {
			t.Fatalf("round two[%d] = %#v, want %#v", i, roundTwo[i], roundOne[i])
		}
	}
	last := roundOne[len(roundOne)-1]
	if last.Role != "user" || last.Content != stream.FormatInHistoryUpdate("rule v2") {
		t.Fatalf("last message = %#v", last)
	}
}

func TestComposeRequestMessagesDoesNotPutSecondSystemMessageInHistory(t *testing.T) {
	messages := stream.ComposeRequestMessages(stream.ComposeRequestMessagesOptions{
		ChatHistory:   requestMessagesHistoryOf(t, coreutil.ChatCompletionMessageParam{Role: "user", Content: "hi"}),
		SystemMessage: "SYS",
		Updates:       []stream.InHistoryUpdate{{Text: "changed rule", At: 1}},
	})

	systems := make([]coreutil.ChatCompletionMessageParam, 0, 1)
	for _, message := range messages {
		if message.Role == "system" {
			systems = append(systems, message)
		}
	}
	if len(systems) != 1 || systems[0].Content != "SYS" {
		t.Fatalf("system messages = %#v", systems)
	}
	last := messages[len(messages)-1]
	if last.Role != "user" || last.Content != stream.FormatInHistoryUpdate("changed rule") {
		t.Fatalf("last message = %#v", last)
	}
}

func TestComposeRequestMessagesDoesNotRepeatSeededLeadingSystemItem(t *testing.T) {
	messages := stream.ComposeRequestMessages(stream.ComposeRequestMessagesOptions{
		ChatHistory: requestMessagesHistoryOf(t,
			coreutil.ChatCompletionMessageParam{Role: "system", Content: "SEEDED SYSTEM"},
			coreutil.ChatCompletionMessageParam{Role: "user", Content: "hi"},
		),
		SystemMessage: "HEADER SYSTEM",
	})

	systems := 0
	for _, message := range messages {
		if message.Role == "system" {
			systems++
			if message.Content != "HEADER SYSTEM" {
				t.Fatalf("unexpected system content %#v", message.Content)
			}
		}
	}
	if systems != 1 {
		t.Fatalf("system count = %d, want 1", systems)
	}
	if len(messages) != 2 || messages[1].Role != "user" || messages[1].Content != "hi" {
		t.Fatalf("messages = %#v", messages)
	}
}

func TestComposeRequestMessagesDeliversEnvironmentInFirstUserMessage(t *testing.T) {
	environment := "ENV-SNAPSHOT"
	messages := stream.ComposeRequestMessages(stream.ComposeRequestMessagesOptions{
		ChatHistory: requestMessagesHistoryOf(t,
			coreutil.ChatCompletionMessageParam{Role: "user", Content: "hi"},
			coreutil.ChatCompletionMessageParam{Role: "assistant", Content: "hello"},
		),
		SystemMessage:      "SYS",
		EnvironmentContext: &environment,
	})

	if len(messages) != 3 {
		t.Fatalf("message count = %d, want 3", len(messages))
	}
	if messages[0].Role != "system" || messages[0].Content != "SYS" {
		t.Fatalf("messages[0] = %#v", messages[0])
	}
	if messages[1].Role != "user" || messages[1].Content != "ENV-SNAPSHOT\n\nhi" {
		t.Fatalf("messages[1] = %#v", messages[1])
	}
	if messages[2].Role != "assistant" || messages[2].Content != "hello" {
		t.Fatalf("messages[2] = %#v", messages[2])
	}
}

func TestComposeRequestMessagesInventsUserMessageForEnvironmentWhenHistoryEmpty(t *testing.T) {
	environment := "ENV-SNAPSHOT"
	messages := stream.ComposeRequestMessages(stream.ComposeRequestMessagesOptions{
		ChatHistory:        nil,
		SystemMessage:      "SYS",
		Updates:            []stream.InHistoryUpdate{{Text: "a rule", At: 0}},
		EnvironmentContext: &environment,
	})

	if len(messages) != 3 {
		t.Fatalf("messages = %#v", messages)
	}
	if messages[0].Role != "system" || messages[0].Content != "SYS" {
		t.Fatalf("messages[0] = %#v", messages[0])
	}
	if messages[1].Role != "user" || messages[1].Content != "ENV-SNAPSHOT" {
		t.Fatalf("messages[1] = %#v", messages[1])
	}
	if messages[2].Role != "user" || messages[2].Content != stream.FormatInHistoryUpdate("a rule") {
		t.Fatalf("messages[2] = %#v", messages[2])
	}
}

func TestComposeRequestMessagesCarriesEnvironmentInsideStructuredContent(t *testing.T) {
	environment := "ENV-SNAPSHOT"
	messages := stream.ComposeRequestMessages(stream.ComposeRequestMessagesOptions{
		ChatHistory: requestMessagesHistoryOf(t, coreutil.ChatCompletionMessageParam{
			Role:    "user",
			Content: []core.MessagePart{{Type: "text", Text: "with an image"}},
		}),
		SystemMessage:      "SYS",
		EnvironmentContext: &environment,
	})

	if len(messages) != 2 {
		t.Fatalf("message count = %d, want 2", len(messages))
	}
	parts, ok := messages[1].Content.([]any)
	if !ok || len(parts) != 2 {
		t.Fatalf("messages[1].Content = %#v", messages[1].Content)
	}
	if !textPartEquals(parts[0], "ENV-SNAPSHOT") {
		t.Fatalf("first part = %#v", parts[0])
	}
	if !textPartEquals(parts[1], "with an image") {
		t.Fatalf("second part = %#v", parts[1])
	}
}
