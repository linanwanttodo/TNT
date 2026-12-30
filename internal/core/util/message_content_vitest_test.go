// 消息内容渲染测试：stripImages、角色渲染、上下文拼接与分片归一化。
// 来源：core/util/messageContent.vitest.ts
package util

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestMessageContentUtilities(t *testing.T) {
	t.Run("stripImages returns strings as is", func(t *testing.T) {
		if got := StripImages("This is a test message."); got != "This is a test message." {
			t.Errorf("got %q", got)
		}
	})

	t.Run("stripImages joins text parts and drops images", func(t *testing.T) {
		content := []core.MessagePart{
			{Type: "text", Text: "This is"},
			{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "http://example.com/image1.png"}},
			{Type: "text", Text: "a test message."},
		}
		if got := StripImages(content); got != "This is\na test message." {
			t.Errorf("got %q", got)
		}
	})

	t.Run("renderChatMessage strips images for assistant", func(t *testing.T) {
		message := core.ChatMessage{
			Role: "assistant",
			Content: []core.MessagePart{
				{Type: "text", Text: "Hello,"},
				{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "http://example.com/image.png"}},
				{Type: "text", Text: "world!"},
			},
		}
		if got := RenderChatMessage(message); got != "Hello,\nworld!" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("renderChatMessage returns tool content as is", func(t *testing.T) {
		message := core.ChatMessage{Role: "tool", Content: "Command output message", ToolCallID: "1"}
		if got := RenderChatMessage(message); got != "Command output message" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("renderContextItems joins with blank line", func(t *testing.T) {
		items := []core.ContextItem{
			{Content: "Context Item 1", Name: "Item1", Description: "Description1"},
			{Content: "Context Item 2", Name: "Item2", Description: "Description2"},
		}
		if got := RenderContextItems(items); got != "Context Item 1\n\nContext Item 2" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("renderContextItemsWithStatus appends status", func(t *testing.T) {
		items := []core.ContextItem{
			{Content: "First", Status: "done"},
			{Content: "Second"},
		}
		want := "First\n[Status: done]\n\nSecond"
		if got := RenderContextItemsWithStatus(items); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("normalizeToMessageParts wraps user string", func(t *testing.T) {
		message := core.ChatMessage{Role: "user", Content: "This is a test message."}
		got := NormalizeToMessageParts(message)
		want := []core.MessagePart{{Type: "text", Text: "This is a test message."}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %#v, want %#v", got, want)
		}
	})

	t.Run("normalizeToMessageParts wraps tool content", func(t *testing.T) {
		message := core.ChatMessage{Role: "tool", Content: "Tool message content", ToolCallID: "1"}
		got := NormalizeToMessageParts(message)
		want := []core.MessagePart{{Type: "text", Text: "Tool message content"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %#v, want %#v", got, want)
		}
	})

	t.Run("stripImages labels attachments", func(t *testing.T) {
		content := []core.MessagePart{
			{Type: "attachment", Attachment: &core.AttachmentRef{Kind: "image", Path: "/tmp/a.png"}},
			{Type: "attachment", Attachment: &core.AttachmentRef{Kind: "file", Name: "notes.md"}},
		}
		if got := StripImages(content); got != "[Image: /tmp/a.png]\n[File: notes.md]" {
			t.Errorf("got %q", got)
		}
	})
}
