// 消息格式转换测试：contextItems 展开、非用户消息不展开、附件 inlineImages 透传。
// 来源：core/util/messageConversion.vitest.ts
package util

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func contextItem(id, name, content string) core.ContextItemWithID {
	return core.ContextItemWithID{
		ID: core.ContextItemID{ProviderTitle: "file", ItemID: id},
		ContextItem: core.ContextItem{
			Content:     content,
			Name:        name,
			Description: "File: " + name,
			URI:         &core.ContextItemUri{Type: "file", Value: "file:///Users/user/" + name},
		},
	}
}

func TestConvertFromUnifiedHistory(t *testing.T) {
	t.Run("expands contextItems into user message content", func(t *testing.T) {
		history := []core.ChatHistoryItem{{
			Message: core.ChatMessage{Role: "user", Content: "Please review @test-file.txt"},
			ContextItems: []core.ContextItemWithID{
				contextItem("550e8400-e29b-41d4-a716-446655440000", "test-file.txt", "console.log('Hello, world!');"),
			},
		}}
		result, err := ConvertFromUnifiedHistory(history)
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 1 {
			t.Fatalf("len = %d, want 1", len(result))
		}
		want := "<context name=\"test-file.txt\">\nconsole.log('Hello, world!');\n</context>\n\nPlease review @test-file.txt"
		if result[0].Role != "user" || result[0].Content != want {
			t.Errorf("got %#v, want user %q", result[0], want)
		}
	})

	t.Run("handles user messages without contextItems", func(t *testing.T) {
		history := []core.ChatHistoryItem{{
			Message:      core.ChatMessage{Role: "user", Content: "Hello"},
			ContextItems: []core.ContextItemWithID{},
		}}
		result, err := ConvertFromUnifiedHistory(history)
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 1 || result[0].Role != "user" || result[0].Content != "Hello" {
			t.Errorf("result = %#v", result)
		}
	})

	t.Run("handles multiple contextItems", func(t *testing.T) {
		history := []core.ChatHistoryItem{{
			Message: core.ChatMessage{Role: "user", Content: "Compare @file1.js and @file2.js"},
			ContextItems: []core.ContextItemWithID{
				contextItem("550e8400-e29b-41d4-a716-446655440000", "file1.js", "const a = 1;"),
				contextItem("550e8400-e29b-41d4-a716-446655440001", "file2.js", "const b = 2;"),
			},
		}}
		result, err := ConvertFromUnifiedHistory(history)
		if err != nil {
			t.Fatal(err)
		}
		want := "<context name=\"file1.js\">\nconst a = 1;\n</context>\n\n<context name=\"file2.js\">\nconst b = 2;\n</context>\n\nCompare @file1.js and @file2.js"
		if len(result) != 1 || result[0].Content != want {
			t.Errorf("got %#v, want %q", result, want)
		}
	})

	t.Run("does not expand contextItems for non-user messages", func(t *testing.T) {
		history := []core.ChatHistoryItem{{
			Message: core.ChatMessage{Role: "assistant", Content: "Here's the analysis"},
			ContextItems: []core.ContextItemWithID{
				contextItem("550e8400-e29b-41d4-a716-446655440000", "file.txt", "some content"),
			},
		}}
		result, err := ConvertFromUnifiedHistory(history)
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 1 || result[0].Role != "assistant" || result[0].Content != "Here's the analysis" {
			t.Errorf("result = %#v", result)
		}
	})

	t.Run("passes inlineImages through to attachment materialization", func(t *testing.T) {
		backend := testAttachmentBackend{}
		setMessageConversionAttachmentBackend(backend)
		defer setMessageConversionAttachmentBackend(nil)

		message := core.ChatMessage{
			Role: "user",
			Content: []core.MessagePart{{
				Type: "attachment",
				Attachment: &core.AttachmentRef{
					Kind: "image",
					Path: "/tmp/shot.png",
					Mime: "image/png",
					Size: 10,
				},
			}},
		}
		byPath, err := ConvertFromUnifiedMessage(message, nil)
		if err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(byPath)
		if !strings.Contains(string(encoded), "[Image: /tmp/shot.png]") {
			t.Errorf("byPath = %s", encoded)
		}

		inlined, err := ConvertFromUnifiedMessage(message, &ConvertOptions{InlineImages: true})
		if err != nil {
			t.Fatal(err)
		}
		want := []any{map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": "data:image/png;base64,AAAA"},
		}}
		if !reflect.DeepEqual(inlined.Content, want) {
			t.Errorf("inlined content = %#v, want %#v", inlined.Content, want)
		}
	})
}

type testAttachmentBackend struct{}

func (testAttachmentBackend) FilePathIfExists(core.AttachmentRef) *string {
	path := "/tmp/shot.png"
	return &path
}

func (testAttachmentBackend) ReadAsDataURL(core.AttachmentRef) *string {
	dataURL := "data:image/png;base64,AAAA"
	return &dataURL
}

func (testAttachmentBackend) PutDataURL(string) *core.AttachmentRef { return nil }

func TestConvertToolHistoryRoundTrip(t *testing.T) {
	messages := []ChatCompletionMessageParam{
		{
			Role: "assistant",
			ToolCalls: []ChatCompletionToolCall{{
				ID:       "call_1",
				Type:     "function",
				Function: ChatCompletionToolCallFunction{Name: "read_file", Arguments: `{"path":"a.go"}`},
			}},
		},
		{Role: "tool", ToolCallID: "call_1", Content: "file body"},
	}
	history, err := ConvertToUnifiedHistory(messages)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || len(history[0].ToolCallStates) != 1 {
		t.Fatalf("history = %#v", history)
	}
	state := history[0].ToolCallStates[0]
	if state.Status != "done" || len(state.Output) != 1 || state.Output[0].Content != "file body" {
		t.Errorf("tool state = %#v", state)
	}
	back, err := ConvertFromUnifiedHistory(history)
	if err != nil {
		t.Fatal(err)
	}
	if len(back) != 2 || back[1].Role != "tool" || back[1].ToolCallID != "call_1" || back[1].Content != "file body" {
		t.Errorf("back = %#v", back)
	}
	info := ExtractToolCallInfo(history[0])
	if !info.HasToolCalls || len(info.ToolCalls) != 1 || info.ToolCalls[0].Function.Name != "read_file" {
		t.Errorf("info = %#v", info)
	}
}
