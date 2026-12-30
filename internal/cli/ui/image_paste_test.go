// 图片粘贴测试：TextBuffer 的占位符生成、计数递增、清空与仅清图片；
// 消息格式化（formatMessageWithFiles）依赖 batch 20 的 hooks/useChat.helpers，落盘前先跳过并注明原因。
//
// 来源：extensions/cli/src/ui/ImagePaste.test.ts
package ui

import (
	"bytes"
	"strings"
	"testing"
)

func TestTNT250ImagePasteTextBuffer(t *testing.T) {
	t.Run("adds image placeholder to text buffer", func(t *testing.T) {
		buffer := NewTextBuffer()
		image := []byte("fake-image-data")
		placeholder, err := buffer.AddImage(image)
		if err != nil {
			t.Fatalf("AddImage error: %v", err)
		}
		if placeholder != "[Image #1]" {
			t.Fatalf("placeholder = %q, want [Image #1]", placeholder)
		}
		if buffer.Text() != "[Image #1]" {
			t.Fatalf("text = %q", buffer.Text())
		}
		images := buffer.GetAllImages()
		if len(images) != 1 {
			t.Fatalf("images len = %d, want 1", len(images))
		}
		if !bytes.Equal(images[placeholder], image) {
			t.Fatalf("stored image = %v", images[placeholder])
		}
	})

	t.Run("handles multiple images with incrementing counters", func(t *testing.T) {
		buffer := NewTextBuffer()
		first, err := buffer.AddImage([]byte("fake-image-data-1"))
		if err != nil {
			t.Fatal(err)
		}
		second, err := buffer.AddImage([]byte("fake-image-data-2"))
		if err != nil {
			t.Fatal(err)
		}
		if first != "[Image #1]" || second != "[Image #2]" {
			t.Fatalf("placeholders = %q, %q", first, second)
		}
		if buffer.Text() != "[Image #1][Image #2]" {
			t.Fatalf("text = %q", buffer.Text())
		}
		if len(buffer.GetAllImages()) != 2 {
			t.Fatalf("images len = %d, want 2", len(buffer.GetAllImages()))
		}
	})

	t.Run("clears images when buffer is cleared", func(t *testing.T) {
		buffer := NewTextBuffer()
		if _, err := buffer.AddImage([]byte("fake-image-data")); err != nil {
			t.Fatal(err)
		}
		buffer.Clear()
		if len(buffer.GetAllImages()) != 0 {
			t.Fatalf("images len = %d, want 0", len(buffer.GetAllImages()))
		}
		if buffer.Text() != "" {
			t.Fatalf("text = %q, want empty", buffer.Text())
		}
	})

	t.Run("clears only images with ClearImages", func(t *testing.T) {
		buffer := NewTextBuffer()
		buffer.InsertText("Some text ")
		if _, err := buffer.AddImage([]byte("fake-image-data")); err != nil {
			t.Fatal(err)
		}
		buffer.InsertText(" more text")
		buffer.ClearImages()
		if len(buffer.GetAllImages()) != 0 {
			t.Fatalf("images len = %d, want 0", len(buffer.GetAllImages()))
		}
		for _, want := range []string{"Some text", "[Image #1]", "more text"} {
			if !strings.Contains(buffer.Text(), want) {
				t.Fatalf("text %q missing %q", buffer.Text(), want)
			}
		}
	})
}

func TestTNT250ImagePasteMessageFormatting(t *testing.T) {
	t.Skip("shortcut: formatMessageWithFiles 属 batch 20 的 hooks/useChat.helpers，落盘后恢复 4 个消息格式化用例")
}
