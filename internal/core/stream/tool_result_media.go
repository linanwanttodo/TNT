// 工具结果归一化与图片处理：把字符串或带图片的对象统一为文本 + 图片列表，
// 超限图片以显式说明丢弃而不是抛错，图片随用户消息以附件引用形式发送。
//
// 来源：core/stream/toolResultMedia.ts
package stream

import (
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/attachments"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MAX_IMAGES 是单次观察最多保留的图片数。
const MAX_IMAGES = 4

// MAX_IMAGE_BYTES 是单张图片的最大字节数。
const MAX_IMAGE_BYTES = 8 * 1024 * 1024

// NormalizedToolResult 是归一化后的结果文本与保留图片。
type NormalizedToolResult struct {
	Content string
	Images  []tools.ToolImage
}

// NormalizeToolResult 归一化工具返回值：字符串原样返回，对象校验后裁剪图片并追加说明。
func NormalizeToolResult(result any) (NormalizedToolResult, error) {
	switch value := result.(type) {
	case string:
		return NormalizedToolResult{Content: value, Images: []tools.ToolImage{}}, nil
	case tools.ToolResult:
		return normalizeToolResultObject(value.Content, value.Images)
	case *tools.ToolResult:
		if value == nil {
			return NormalizedToolResult{}, util.NewTntError(util.TntErrorReasonUnspecified, "A tool result must be a string or an object with string content.")
		}
		return normalizeToolResultObject(value.Content, value.Images)
	case map[string]any:
		content, ok := value["content"].(string)
		if !ok {
			return NormalizedToolResult{}, util.NewTntError(util.TntErrorReasonUnspecified, "A tool result must be a string or an object with string content.")
		}
		rawImages, hasImages := value["images"]
		if !hasImages || rawImages == nil {
			return NormalizedToolResult{Content: content, Images: []tools.ToolImage{}}, nil
		}
		list, ok := rawImages.([]any)
		if !ok {
			if typed, okTyped := rawImages.([]tools.ToolImage); okTyped {
				return normalizeToolResultObject(content, typed)
			}
			return NormalizedToolResult{}, util.NewTntError(util.TntErrorReasonUnspecified, "A tool result's images must be an array.")
		}
		images := make([]tools.ToolImage, 0, len(list))
		for _, raw := range list {
			switch item := raw.(type) {
			case tools.ToolImage:
				images = append(images, item)
			case map[string]any:
				mimeType, _ := item["mimeType"].(string)
				data, _ := item["data"].(string)
				images = append(images, tools.ToolImage{MimeType: mimeType, Data: data})
			default:
				images = append(images, tools.ToolImage{})
			}
		}
		return normalizeToolResultObject(content, images)
	default:
		return NormalizedToolResult{}, util.NewTntError(util.TntErrorReasonUnspecified, "A tool result must be a string or an object with string content.")
	}
}

// normalizeToolResultObject 校验并裁剪对象形态的结果。
func normalizeToolResultObject(content string, images []tools.ToolImage) (NormalizedToolResult, error) {
	if images == nil {
		images = []tools.ToolImage{}
	}
	notes := []string{}
	kept := []tools.ToolImage{}
	for _, image := range images {
		if image.MimeType == "" || !strings.HasPrefix(image.MimeType, "image/") || strings.TrimSpace(image.Data) == "" {
			return NormalizedToolResult{}, util.NewTntError(util.TntErrorReasonUnspecified, "Every tool image needs an image/* mime type and base64 data.")
		}
		bytes := float64(len(image.Data)) * 3 / 4
		if bytes > float64(MAX_IMAGE_BYTES) {
			notes = append(notes, fmt.Sprintf(
				"[A tool image (%.1f MB) exceeded the %d MB limit and was omitted; you did not see it. Ask for a smaller or cropped image if it matters.]",
				bytes/(1024*1024), MAX_IMAGE_BYTES/(1024*1024),
			))
			continue
		}
		if len(kept) >= MAX_IMAGES {
			notes = append(notes, fmt.Sprintf(
				"[Tool returned more than %d images; only the first %d are shown and the rest were omitted.]",
				MAX_IMAGES, MAX_IMAGES,
			))
			break
		}
		kept = append(kept, image)
	}
	outContent := content
	if len(notes) > 0 {
		outContent = content + "\n" + strings.Join(notes, "\n")
	}
	return NormalizedToolResult{Content: outContent, Images: kept}, nil
}

// ImageObservationContent 把工具图片包装成用户消息内容：
// 首行说明来源，图片以附件引用形式发送（base64 不内联进会话）。
func ImageObservationContent(toolName string, images []tools.ToolImage) core.MessageContent {
	if len(images) == 0 {
		return ""
	}
	noun := "images"
	if len(images) == 1 {
		noun = "image"
	}
	parts := make([]core.MessagePart, 0, len(images)+1)
	parts = append(parts, core.MessagePart{
		Type: "text",
		Text: fmt.Sprintf("%d %s from %s.", len(images), noun, toolName),
	})
	for _, image := range images {
		data, err := base64.StdEncoding.DecodeString(image.Data)
		if err != nil {
			data = []byte{}
		}
		ref, err := attachments.PutAttachment(data, attachments.PutAttachmentOptions{Mime: image.MimeType})
		if err != nil {
			ref = core.AttachmentRef{Mime: image.MimeType}
		}
		attachment := ref
		parts = append(parts, core.MessagePart{
			Type:       "attachment",
			Attachment: &attachment,
		})
	}
	return parts
}
