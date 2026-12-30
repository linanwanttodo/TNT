// 工具结果媒体测试：文本/图片归一化、图片数量与大小上限，以及附件观察消息。
//
// 来源：extensions/cli/src/stream/toolResultMedia.test.ts
package stream_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestNormalizeToolResult(t *testing.T) {
	png := tools.ToolImage{MimeType: "image/png", Data: "aGVsbG8="}

	t.Run("passes a plain string through as text", func(t *testing.T) {
		result, err := corestream.NormalizeToolResult("done")
		if err != nil {
			t.Fatalf("normalize failed: %v", err)
		}
		if result.Content != "done" || len(result.Images) != 0 {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("keeps the text and the images of an object result", func(t *testing.T) {
		result, err := corestream.NormalizeToolResult(tools.ToolResult{Content: "captured", Images: []tools.ToolImage{png}})
		if err != nil {
			t.Fatalf("normalize failed: %v", err)
		}
		if result.Content != "captured" || len(result.Images) != 1 || result.Images[0] != png {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("keeps the first images and says so when a result carries too many", func(t *testing.T) {
		images := make([]tools.ToolImage, 5)
		for i := range images {
			images[i] = png
		}
		result, err := corestream.NormalizeToolResult(tools.ToolResult{Content: "too many", Images: images})
		if err != nil {
			t.Fatalf("normalize failed: %v", err)
		}
		if len(result.Images) != 4 {
			t.Fatalf("images = %d, want 4", len(result.Images))
		}
		if !strings.Contains(result.Content, "only the first 4 are shown") {
			t.Fatalf("content = %q", result.Content)
		}
	})

	t.Run("omits an oversize image with an explicit note instead of losing the result", func(t *testing.T) {
		bigSize := (9 * 1024 * 1024 * 4) / 3
		if bigSize*3 < 9*1024*1024*4 {
			bigSize++
		}
		big := tools.ToolImage{MimeType: "image/png", Data: strings.Repeat("A", bigSize)}
		result, err := corestream.NormalizeToolResult(tools.ToolResult{Content: "screenshot taken", Images: []tools.ToolImage{big, png}})
		if err != nil {
			t.Fatalf("normalize failed: %v", err)
		}
		if len(result.Images) != 1 || result.Images[0] != png {
			t.Fatalf("images = %+v", result.Images)
		}
		for _, want := range []string{"screenshot taken", "exceeded the 8 MB limit and was omitted", "you did not see it"} {
			if !strings.Contains(result.Content, want) {
				t.Fatalf("content = %q, want %q", result.Content, want)
			}
		}
	})

	t.Run("refuses a payload that is not an image", func(t *testing.T) {
		_, err := corestream.NormalizeToolResult(tools.ToolResult{
			Content: "bad",
			Images:  []tools.ToolImage{{MimeType: "text/plain", Data: "aGVsbG8="}},
		})
		if err == nil || !strings.Contains(err.Error(), "image/*") {
			t.Fatalf("err = %v, want image/* error", err)
		}
		_, err = corestream.NormalizeToolResult(tools.ToolResult{
			Content: "bad",
			Images:  []tools.ToolImage{{MimeType: "image/png", Data: "  "}},
		})
		if err == nil || !strings.Contains(err.Error(), "image/*") {
			t.Fatalf("err = %v, want image/* error", err)
		}
	})

	t.Run("refuses a malformed object result", func(t *testing.T) {
		_, err := corestream.NormalizeToolResult(map[string]any{"images": []any{png}})
		if err == nil || !strings.Contains(err.Error(), "string content") {
			t.Fatalf("err = %v, want string content error", err)
		}
	})
}

func TestImageObservationContent(t *testing.T) {
	t.Setenv("TNT_ATTACHMENTS_DIR", t.TempDir())
	png := tools.ToolImage{MimeType: "image/png", Data: "aGVsbG8="}

	t.Run("attaches every image as an attachment reference, never base64", func(t *testing.T) {
		content := corestream.ImageObservationContent("Computer", []tools.ToolImage{png})
		parts, ok := content.([]core.MessagePart)
		if !ok {
			t.Fatalf("content = %T, want message parts", content)
		}
		if len(parts) != 2 {
			t.Fatalf("parts = %+v, want 2", parts)
		}
		if parts[0].Type != "text" || parts[0].Text != "1 image from Computer." {
			t.Fatalf("parts[0] = %+v", parts[0])
		}
		if parts[1].Type != "attachment" || parts[1].Attachment == nil {
			t.Fatalf("parts[1] = %+v", parts[1])
		}
		attachment := parts[1].Attachment
		if attachment.Kind != "image" || attachment.Mime != "image/png" || attachment.Size != 5 || attachment.Ref == "" {
			t.Fatalf("attachment = %+v", attachment)
		}
		encoded, _ := json.Marshal(content)
		if strings.Contains(string(encoded), "base64") {
			t.Fatalf("content carries base64: %s", encoded)
		}
	})

	t.Run("pluralizes the caption and keeps image order", func(t *testing.T) {
		content := corestream.ImageObservationContent("Computer", []tools.ToolImage{
			png,
			{MimeType: "image/jpeg", Data: "d29ybGQ="},
		})
		parts, ok := content.([]core.MessagePart)
		if !ok {
			t.Fatalf("content = %T, want message parts", content)
		}
		if !strings.Contains(parts[0].Text, "2 images") {
			t.Fatalf("parts[0].text = %q", parts[0].Text)
		}
		mimes := []string{}
		for _, part := range parts[1:] {
			if part.Attachment != nil {
				mimes = append(mimes, part.Attachment.Mime)
			}
		}
		if !equalStrings(mimes, []string{"image/png", "image/jpeg"}) {
			t.Fatalf("mimes = %#v", mimes)
		}
	})

	t.Run("returns empty content when there is nothing to show", func(t *testing.T) {
		content := corestream.ImageObservationContent("Computer", nil)
		if content != "" {
			t.Fatalf("content = %#v, want empty", content)
		}
	})
}
